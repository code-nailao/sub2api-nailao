package handler

import (
	"context"
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	"github.com/Wei-Shaw/sub2api/internal/pkg/requestmodel"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

type smartKeyGroupSource interface {
	SmartRouteGroups(context.Context, *service.APIKey) ([]*service.Group, error)
	SmartToolPrimary(context.Context, *service.APIKey) (*service.APIKey, error)
}

type smartKeyDecision interface {
	Select(context.Context, *service.APIKey, []*service.Group, service.SmartRouteRequest) (*service.APIKey, error)
	Observe(context.Context, *service.APIKey, service.SmartRouteRequest, bool)
}

type smartKeyPicker struct {
	keys   smartKeyGroupSource
	routes smartKeyDecision
}

func NewSmartKeyPicker(handlers *Handlers, keys *service.APIKeyService, composite *service.CompositeRouteResolver) middleware.SmartKeyPicker {
	if handlers == nil || handlers.Gateway == nil || keys == nil {
		return nil
	}
	var monitor *service.ChannelMonitorV2Service
	if handlers.ChannelMonitorV2 != nil {
		monitor = handlers.ChannelMonitorV2.service
	}
	var oa *service.OpenAIGatewayService
	if handlers.OpenAIGateway != nil {
		oa = handlers.OpenAIGateway.gatewayService
	}
	picker := &smartKeyPicker{keys: keys, routes: service.NewSmartKeyRouter(handlers.Gateway.gatewayService, oa, composite, monitor)}
	return picker.pick
}

// Closed list: tasks, uploads, forced-platform clients and auxiliary endpoints
// retain their existing group. Their follow-up calls may carry opaque handles.
func smartKeyEndpoint(c *gin.Context) string {
	path := c.FullPath()
	if c.Request.Method == http.MethodGet {
		switch path {
		case "/responses", "/v1/responses", "/backend-api/codex/responses":
			return service.CompositeRouteEndpointResponses
		case "/models", "/models/:model", "/v1/models", "/v1/models/:model":
			if c.Query("format") != "codex" && c.Query("client_version") == "" {
				return "models"
			}
		}
		return ""
	}
	if c.Request.Method != http.MethodPost {
		return ""
	}
	switch path {
	case "/v1/messages":
		return service.CompositeRouteEndpointMessages
	case "/v1/messages/count_tokens", "/messages/count_tokens":
		return service.CompositeRouteEndpointCountTokens
	case "/v1/responses", "/responses", "/backend-api/codex/responses":
		return service.CompositeRouteEndpointResponses
	case "/v1/responses/*subpath", "/responses/*subpath", "/backend-api/codex/responses/*subpath":
		switch strings.Trim(c.Param("subpath"), "/") {
		case "compact", "input_tokens":
			return service.CompositeRouteEndpointResponses
		}
	case "/v1/chat/completions", "/chat/completions":
		return service.CompositeRouteEndpointChatCompletions
	case "/v1/embeddings", "/embeddings":
		return service.CompositeRouteEndpointEmbeddings
	case "/v1/images/generations", "/images/generations", "/v1/images/edits", "/images/edits":
		return service.CompositeRouteEndpointImages
	case "/v1beta/models/*modelAction":
		return service.CompositeRouteEndpointGemini
	}
	return ""
}

func (p *smartKeyPicker) pick(c *gin.Context, key *service.APIKey, frame []byte) (*service.APIKey, func(), error) {
	// Check the live binding before reading an upload. A cached primary may
	// still be an authorized candidate after it has become a backup.
	if op, ok := strings.CutPrefix(c.FullPath(), "/v1/tools/"); ok && c.Request.Method == http.MethodPost &&
		service.IsDeepSeekToolOperation(op) && key.IsSmartRouting() {
		routed, err := p.keys.SmartToolPrimary(c.Request.Context(), key)
		return routed, nil, err
	}
	endpoint := smartKeyEndpoint(c)
	if endpoint == "" {
		return key, nil, nil
	}
	ctx := c.Request.Context()
	groups, err := p.keys.SmartRouteGroups(ctx, key)
	if err != nil {
		return nil, nil, err
	}
	if len(groups) == 0 {
		return nil, nil, service.ErrGroupNotAllowed
	}
	if endpoint == "models" {
		name := strings.TrimSpace(c.Param("model"))
		setSmartModelGroups(c, groups)
		for _, g := range groups {
			if name == "" || g.ModelAllowlist.Allows(name) {
				routed, err := key.ForSmartRoute(g)
				return routed, nil, err
			}
		}
		return nil, nil, service.ErrSmartRouteModel
	}
	ws := c.Request.Method == http.MethodGet
	if ws && len(frame) == 0 {
		// The handshake bears no model. Only admit a compatible standard key,
		// never a subscription or an HTTP-only group. No provider resources
		// are acquired until the first frame has selected the actual route.
		for _, g := range groups {
			if (domain.UsesOpenAIGateway(g.Platform) || g.Platform == service.PlatformComposite) && !g.UpstreamRejectionBillingEnabled {
				routed, err := key.ForSmartRoute(g)
				return routed, nil, err
			}
		}
		return nil, nil, service.ErrSmartRouteModel
	}
	contentType := c.GetHeader("Content-Type")
	body := frame
	if !ws {
		body, err = httputil.ReadRequestBodyWithPrealloc(c.Request)
		if err != nil {
			if !middleware.RejectRequestBodyReadError(c, "middleware.key_route", err) {
				middleware.AbortWithRequestBodyReadFailure(c, "middleware.key_route", err)
			}
			return nil, nil, err
		}
		requestmodel.ResetRequestBody(c.Request, body)
	} else {
		contentType = "application/json"
	}
	query := smartKeyRequest(c, endpoint, contentType, body, ws)
	// Let existing validators handle probes, missing models and duplicate
	// fields. No model-less request may select a backup from a price score.
	if query.Model == "" {
		return key, nil, nil
	}
	if _, duplicate := requestmodel.ConflictingField(contentType, body); duplicate {
		if ws {
			return nil, nil, service.ErrSmartRouteModel
		}
		return key, nil, nil
	}
	if claudeCodeValidator.ValidateUserAgent(c.GetHeader("User-Agent")) {
		SetClaudeCodeClientContext(c, body, nil)
		query.ClaudeCode = service.IsClaudeCodeClient(c.Request.Context())
	}
	selected, err := p.routes.Select(c.Request.Context(), key, groups, query)
	if err != nil {
		return nil, nil, err
	}
	c.Request = c.Request.WithContext(service.WithSmartModelSelection(c.Request.Context(), selected))
	if ws {
		// The socket can outlive its first frame by hours. Never retain a
		// request body through a model or prompt_cache_key substring.
		query.Model = strings.Clone(query.Model)
		query.Session = strings.Clone(query.Session)
		query.PreviousResponseID = ""
		c.Set(smartWSResultKey, smartSocketResult{p.routes, query})
		return selected, nil, nil
	}
	if endpoint == service.CompositeRouteEndpointCountTokens || strings.Trim(c.Param("subpath"), "/") == "input_tokens" {
		return selected, nil, nil
	}
	return selected, func() {
		if success, observed := smartHTTPOutcome(c); observed {
			p.routes.Observe(c.Request.Context(), selected, query, success)
		}
	}, nil
}

func smartKeyRequest(c *gin.Context, endpoint, contentType string, body []byte, ws bool) service.SmartRouteRequest {
	req := service.SmartRouteRequest{Endpoint: endpoint, WebSocket: ws}
	if endpoint == service.CompositeRouteEndpointGemini {
		req.Model = strings.TrimPrefix(strings.SplitN(c.Param("modelAction"), ":", 2)[0], "/")
	} else {
		req.Model = requestmodel.FromBodyForRoute(c.FullPath(), contentType, body)
	}
	req.Model = strings.TrimSpace(req.Model)
	if endpoint == service.CompositeRouteEndpointImages {
		req.Image = true
		if req.Model == "" {
			req.Model = service.DefaultOpenAIImagesModel()
		}
	}
	if req.Model == "" {
		return req
	}
	req.Session = service.ExtractClientSessionID(c)
	if strings.HasPrefix(strings.ToLower(contentType), "multipart/") {
		return req
	}
	root := gjson.ParseBytes(body)
	if req.Session == "" {
		if meta := service.ParseMetadataUserID(root.Get("metadata.user_id").Str); meta != nil && len(meta.SessionID) <= 512 {
			req.Session = meta.SessionID
		}
		if seed := root.Get("prompt_cache_key").Str; req.Session == "" && len(seed) <= 512 {
			req.Session = strings.TrimSpace(seed)
		}
	}
	switch endpoint {
	case service.CompositeRouteEndpointGemini:
		req.Text = true
		req.Stream = strings.HasSuffix(c.Param("modelAction"), ":streamGenerateContent")
		req.Pinned = root.Get("cachedContent").Str != "" || root.Get("cached_content").Str != ""
	case service.CompositeRouteEndpointMessages, service.CompositeRouteEndpointChatCompletions:
		req.Text = true
		req.Stream = root.Get("stream").Bool()
	case service.CompositeRouteEndpointResponses:
		sub := strings.Trim(c.Param("subpath"), "/")
		req.PreviousResponseID = strings.TrimSpace(root.Get("previous_response_id").Str)
		req.Pinned = hasSmartRouteStoredReference(root)
		req.Compact = sub == "compact"
		req.NativeCompact = sub == "" && isOpenAIRemoteCompactionV2Request(body)
		req.Image = service.IsExplicitImageGenerationIntent("/v1/responses", req.Model, body)
		req.RequiresResponses = req.Compact || req.NativeCompact || sub == "input_tokens" || req.Image
		req.Text = sub != "input_tokens"
		req.Stream = ws || root.Get("stream").Bool()
	}
	return req
}

func hasSmartRouteStoredReference(root gjson.Result) bool {
	if value := root.Get("conversation"); value.Type == gjson.JSON || strings.TrimSpace(value.Str) != "" {
		return true
	}
	found := false
	root.Get("input").ForEach(func(_, item gjson.Result) bool {
		found = item.Get("type").Str == "item_reference" || item.Get("file_id").Str != "" || item.Get("encrypted_content").Str != ""
		if !found && item.Get("content").IsArray() {
			item.Get("content").ForEach(func(_, part gjson.Result) bool {
				found = part.Get("file_id").Str != "" || part.Get("image_file.file_id").Str != ""
				return !found
			})
		}
		return !found
	})
	return found
}

func smartHTTPOutcome(c *gin.Context) (success, observed bool) {
	if !c.Writer.Written() || c.Request.Context().Err() != nil || service.HasOpsClientBusinessLimited(c) || service.IsOpsRequestScopedError(c) {
		return false, false
	}
	status := c.Writer.Status()
	upstream := c.GetInt(service.OpsUpstreamStatusCodeKey)
	_, forwarded := c.Get(service.OpsUpstreamLatencyMsKey)
	if stream, ok := service.GetOpsStreamError(c); ok {
		if stream.RequestScoped || stream.SkipMonitoring {
			return false, false
		}
		status = stream.IntendedStatus
		if stream.UpstreamStatus > 0 {
			upstream = stream.UpstreamStatus
		}
	}
	if status >= 200 && status < 300 && forwarded {
		return true, true
	}
	if (status >= 500 || status == http.StatusTooManyRequests) && (upstream >= 500 || upstream == http.StatusTooManyRequests || forwarded && status >= 500) {
		return false, true
	}
	return false, false
}

const smartWSResultKey = "sources.smart_ws_outcome"

type smartSocketResult struct {
	routes  smartKeyDecision
	request service.SmartRouteRequest
}

// Only a completed turn binds its session. A canceled or ambiguous socket
// close is never interpreted as a request to resend the previous frame.
func observeSmartSocketTurn(c *gin.Context, key *service.APIKey, model string, result *service.OpenAIForwardResult, turnErr error) {
	v, ok := c.Get(smartWSResultKey)
	route, okType := v.(smartSocketResult)
	if !ok || !okType || turnErr != nil || result == nil || model == "" {
		return
	}
	route.request.Model = model
	route.routes.Observe(c.Request.Context(), key, route.request, true)
}
