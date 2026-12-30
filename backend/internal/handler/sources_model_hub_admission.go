package handler

import (
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	hub "sources.local/modelhub"
)

// admitHub runs once for a validated submission. Reads of existing tasks must
// remain possible after a charge consumes the remaining balance or quota.
func (h *OpenAIGatewayHandler) admitHub(c *gin.Context, k *service.APIKey, capability, model string, body []byte) (release func(), ok bool) {
	key, _ := middleware.GetAPIKeyFromContext(c)
	subject, authenticated := middleware.GetAuthSubjectFromContext(c)
	if !authenticated || k == nil || k != key || k.ID <= 0 || k.User == nil || k.UserID <= 0 ||
		subject.UserID != k.UserID || k.User.ID != k.UserID || !k.User.IsActive() || !k.IsActive() || k.IsExpired() {
		h.errorResponse(c, http.StatusUnauthorized, "authentication_error", "Invalid API key")
		return nil, false
	}
	ctx := c.Request.Context()
	if k.Group == nil || k.GroupID == nil || *k.GroupID != k.Group.ID || !k.Group.IsActive() ||
		(k.User.Role != service.RoleUser && k.User.Role != service.RoleAdmin) ||
		k.Group.SubscriptionType != service.SubscriptionTypeStandard || k.Group.Platform != service.PlatformOpenAI ||
		service.QuotaPlatform(ctx, k) != k.Group.Platform || k.IsTeamKey() || k.SmartRoutePrimaryID != 0 ||
		len(k.RouteGroupIDs) > 1 || !k.Group.ModelAllowlist.Allows(model) {
		h.errorResponse(c, http.StatusForbidden, "permission_error", "Model is unavailable for this key")
		return nil, false
	}
	// Normal key auth owns this marker through the end of the HTTP request.
	// The durable task transaction takes the only hold before dispatch.
	if service.PersonalSpendID(ctx, k.UserID) == "" || service.PersonalDispatchBlocked(ctx) ||
		h.billingCacheService == nil || h.concurrencyHelper == nil || h.concurrencyHelper.concurrencyService == nil ||
		(h.securityAuditCoordinator == nil && h.contentModerationService == nil) {
		h.errorResponse(c, http.StatusServiceUnavailable, "api_error", "Unable to verify request eligibility")
		return nil, false
	}
	visual := capability == hub.Image || capability == hub.Video
	if visual && !service.GroupAllowsImageGeneration(k.Group) {
		h.errorResponse(c, http.StatusForbidden, "permission_error", service.ImageGenerationPermissionMessage())
		return nil, false
	}
	stream := capability == hub.Text && gjson.GetBytes(body, "stream").Bool()
	if capability == hub.Text || capability == hub.Decisions {
		ctx = service.WithTextGenerationStream(ctx, stream)
		c.Request = c.Request.WithContext(ctx)
		if rejectGroupNonStreaming(c, k) {
			return nil, false
		}
	}
	protocol, auditBody := hubAuditPayload(capability, body)
	if protocol == "" {
		h.errorResponse(c, http.StatusBadRequest, "invalid_request_error", "Unsupported model capability")
		return nil, false
	}
	setOpsRequestContext(c, model, stream)
	setOpsEndpointContext(c, "", int16(service.RequestTypeFromLegacy(stream, false)))
	ctx = c.Request.Context()
	c.Request = c.Request.WithContext(service.WithMemoryOnlyModeration(ctx))
	if decision := h.checkSecurityAudit(c, nil, k, subject, protocol, model, auditBody); decision != nil && !decision.AllowNextStage {
		h.openAISecurityAuditError(c, decision)
		return nil, false
	}

	var imageDone, userDone func()
	done := sync.OnceFunc(func() {
		if userDone != nil {
			userDone()
		}
		if imageDone != nil {
			imageDone()
		}
	})
	defer func() {
		if !ok {
			done()
		}
	}()
	if visual {
		var acquired bool
		imageDone, acquired = h.acquireImageGenerationSlot(c, false)
		if !acquired {
			return nil, false
		}
	}
	// Keep the slot through handler cleanup even if the client disconnects.
	// No keepalive may commit a successful status before billing admission.
	var streamStarted bool
	var err error
	userDone, err = h.concurrencyHelper.AcquireUserSlotWithWait(c, subject.UserID, subject.Concurrency, false, &streamStarted)
	if err != nil {
		h.handleConcurrencyError(c, err, "user", false)
		return nil, false
	}
	if k.IsExpired() {
		h.errorResponse(c, http.StatusForbidden, "authentication_error", "API key expired")
		return nil, false
	}
	if ctx.Err() != nil {
		h.errorResponse(c, http.StatusRequestTimeout, "invalid_request_error", "Request expired during admission")
		return nil, false
	}
	if err := h.billingCacheService.CheckBillingEligibility(ctx, k.User, k, k.Group, nil, k.Group.Platform); err != nil {
		status, code, message, retryAfter := billingErrorDetails(err)
		if retryAfter > 0 {
			c.Header("Retry-After", strconv.Itoa(retryAfter))
		}
		h.errorResponse(c, status, code, message)
		return nil, false
	}
	return done, true
}

// Normalize non-chat inputs into the existing moderation format. A retrieval
// batch is one user input. Audio and video bytes are never prompt text.
func hubAuditPayload(capability string, body []byte) (string, []byte) {
	switch capability {
	case hub.Text:
		return service.ContentModerationProtocolOpenAIChat, body
	case hub.Decisions:
		return service.ContentModerationProtocolTypeSafeSystemOne, body
	case hub.Speech:
		return service.ContentModerationProtocolOpenAIResponses, body
	}
	var input service.OpenAIImagesRequest
	var texts []string
	addPart := func(_, part gjson.Result) bool {
		if part.Type == gjson.String {
			texts = append(texts, part.String())
			return true
		}
		if text := part.Get("text"); text.Exists() {
			texts = append(texts, text.String())
		}
		if image := part.Get("image_url.url"); image.Exists() {
			input.InputImageURLs = append(input.InputImageURLs, image.String())
		} else if image := part.Get("image"); image.Exists() {
			input.InputImageURLs = append(input.InputImageURLs, image.String())
		}
		return true
	}
	switch capability {
	case hub.Image, hub.Video, hub.Transcription:
		texts = append(texts, gjson.GetBytes(body, "prompt").String())
		if capability != hub.Transcription {
			gjson.GetBytes(body, "image_urls").ForEach(func(_, image gjson.Result) bool {
				input.InputImageURLs = append(input.InputImageURLs, image.String())
				return true
			})
			gjson.GetBytes(body, "frame_images").ForEach(addPart)
			gjson.GetBytes(body, "input_references").ForEach(addPart)
		}
	case hub.Embeddings:
		gjson.GetBytes(body, "input").ForEach(func(k, item gjson.Result) bool {
			if item.IsObject() {
				item.Get("content").ForEach(addPart)
				return true
			}
			return addPart(k, item)
		})
	case hub.Rerank:
		texts = append(texts, gjson.GetBytes(body, "query").String())
		gjson.GetBytes(body, "documents").ForEach(addPart)
	default:
		return "", nil
	}
	input.Prompt = strings.Join(texts, "\n")
	payload := input.ModerationBody()
	if len(payload) == 0 {
		payload = []byte("{}")
	}
	return service.ContentModerationProtocolOpenAIImages, payload
}
