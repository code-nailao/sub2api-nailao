package handler

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	pkghttputil "github.com/Wei-Shaw/sub2api/internal/pkg/httputil"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ip"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"go.uber.org/zap"
)

const (
	geminiInteractionOwnerUnavailable  = "The account that owns the previous interaction is temporarily unavailable"
	geminiInteractionOwnerNonStreaming = "该交互所属账号不支持非流式请求"
)

// GeminiV1BetaInteractions proxies Gemini Interactions API requests:
// POST /v1beta/interactions
func (h *GatewayHandler) GeminiV1BetaInteractions(c *gin.Context) {
	apiKey, ok := middleware.GetAPIKeyFromContext(c)
	if !ok || apiKey == nil {
		googleError(c, http.StatusUnauthorized, "Invalid API key")
		return
	}
	authSubject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		googleError(c, http.StatusInternalServerError, "User context not found")
		return
	}
	reqLog := requestLogger(
		c,
		"handler.gemini_v1beta.interactions",
		zap.Int64("user_id", authSubject.UserID),
		zap.Int64("api_key_id", apiKey.ID),
		zap.Any("group_id", apiKey.GroupID),
	)

	if middleware.HasForcePlatform(c) {
		forcePlatform, _ := middleware.GetForcePlatformFromContext(c)
		if forcePlatform != service.PlatformGemini {
			googleError(c, http.StatusBadRequest, "Interactions API is only supported for gemini platform")
			return
		}
	} else if effectiveAPIKeyPlatform(c, apiKey) != service.PlatformGemini {
		googleError(c, http.StatusBadRequest, "API key group platform is not gemini")
		return
	}

	body, err := pkghttputil.ReadRequestBodyWithPrealloc(c.Request)
	if err != nil {
		if handleRequestBodyReadError(c, reqLog, err) {
			return
		}
		status, message := requestBodyReadFailure(reqLog, c.Request, err)
		googleErrorWithType(c, status, "invalid_request_error", "", message)
		return
	}
	if len(body) == 0 {
		googleError(c, http.StatusBadRequest, "Request body is empty")
		return
	}
	if !gjson.ValidBytes(body) {
		googleError(c, http.StatusBadRequest, "Invalid JSON request body")
		return
	}

	modelName := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(gjson.GetBytes(body, "model").String()), "models/"))
	if modelName == "" {
		googleError(c, http.StatusBadRequest, "Missing model in request body")
		return
	}
	if !service.IsSafeGeminiModelPathSegment(modelName) {
		googleError(c, http.StatusBadRequest, "Invalid model in request body")
		return
	}
	urlModel := modelName
	if resolvedModel, ok := service.ResolvedUpstreamModelFromContext(c.Request.Context()); ok && strings.TrimSpace(resolvedModel) != "" {
		modelName = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(resolvedModel), "models/"))
	}

	var stream bool
	var previousID string
	var invalidField string
	seenPreviousID := false
	gjson.ParseBytes(body).ForEach(func(key, value gjson.Result) bool {
		name := key.String()
		switch {
		case strings.EqualFold(name, "stream"):
			if name != "stream" || (value.Type != gjson.True && value.Type != gjson.False && value.Type != gjson.Null) {
				invalidField = "stream"
			}
			stream = value.Type == gjson.True
		case strings.EqualFold(name, "previous_interaction_id"), strings.EqualFold(name, "previousInteractionId"):
			if seenPreviousID || (value.Type != gjson.String && value.Type != gjson.Null) {
				invalidField = "previous_interaction_id"
			}
			seenPreviousID = true
			previousID = strings.TrimSpace(value.String())
		case strings.EqualFold(name, "background"):
			// The POST is the only opportunity to collect usage for this interaction.
			if value.Type != gjson.False && value.Type != gjson.Null {
				invalidField = "background"
			}
		}
		return invalidField == ""
	})
	if invalidField != "" {
		googleError(c, http.StatusBadRequest, "Invalid or unsupported Interactions field: "+invalidField)
		return
	}

	reqLog = reqLog.With(zap.String("model", modelName), zap.Bool("stream", stream))

	setOpsRequestContext(c, modelName, stream)
	setOpsEndpointContext(c, "", int16(service.RequestTypeFromLegacy(stream, false)))
	pricingCtx, pricingAt := service.WithGatewayTokenRequestPricing(service.WithTextGenerationStream(c.Request.Context(), stream))
	c.Request = c.Request.WithContext(pricingCtx)
	if err := service.CheckTextGenerationStreamGroup(pricingCtx, apiKey.Group); err != nil {
		writeGeminiInteractionsNonStreamingError(c, nonStreamingGroupUnsupportedMessage)
		return
	}

	channelMapping, _ := h.gatewayService.ResolveChannelMappingAndRestrict(c.Request.Context(), apiKey.GroupID, modelName)
	reqModel := modelName
	if geminiImageGenerationRejected(c, apiKey, body, urlModel, reqModel, channelMapping.MappedModel) {
		googleError(c, http.StatusBadRequest, service.ImageGenerationPermissionMessage())
		return
	}

	if decision := h.checkSecurityAudit(c, reqLog, apiKey, authSubject, service.ContentModerationProtocolGemini, reqModel, body); decision != nil && !decision.AllowNextStage {
		googleSecurityAuditError(c, decision)
		return
	}

	if channelMapping.Mapped {
		modelName = channelMapping.MappedModel
	}

	subscription, _ := middleware.GetSubscriptionFromContext(c)
	geminiConcurrency := NewConcurrencyHelper(h.concurrencyHelper.concurrencyService, SSEPingFormatNone, 0)
	streamStarted := false
	if h.errorPassthroughService != nil {
		service.BindErrorPassthroughService(c, h.errorPassthroughService)
	}
	userReleaseFunc, err := geminiConcurrency.AcquireUserSlotWithWait(c, authSubject.UserID, authSubject.Concurrency, stream, &streamStarted)
	if err != nil {
		reqLog.Warn("gemini.interactions.user_slot_acquire_failed", zap.Error(err))
		googleConcurrencyError(c, err, "user")
		return
	}
	userReleaseFunc = wrapReleaseOnDone(c.Request.Context(), userReleaseFunc)
	if userReleaseFunc != nil {
		defer userReleaseFunc()
	}

	if err := h.billingCacheService.CheckBillingEligibility(c.Request.Context(), apiKey.User, apiKey, apiKey.Group, subscription, service.QuotaPlatform(c.Request.Context(), apiKey)); err != nil {
		reqLog.Info("gemini.interactions.billing_eligibility_check_failed", zap.Error(err))
		status, code, message, retryAfter := billingErrorDetails(err)
		if retryAfter > 0 {
			c.Header("Retry-After", strconv.Itoa(retryAfter))
		}
		googleErrorWithType(c, status, code, "", message)
		return
	}

	inflightRelease, err := reserveInflightBalance(c, h.billingCacheService, h.gatewayService, apiKey, subscription, tokenInflightEstimate(modelName, body))
	if err != nil {
		reqLog.Info("gemini.interactions.inflight_reservation_rejected", zap.Error(err))
		status, code, message, retryAfter := billingErrorDetails(err)
		if retryAfter > 0 {
			c.Header("Retry-After", strconv.Itoa(retryAfter))
		}
		googleErrorWithType(c, status, code, "", message)
		return
	}
	defer inflightRelease()

	continuation := previousID != ""
	sessionKey := buildGeminiInteractionSessionKey(apiKey.ID, reqModel, body)
	if continuation {
		sessionKey = geminiInteractionStickyKey(apiKey.ID, previousID)
	}
	selectionSessionKey := sessionKey
	var continuationExclusions map[int64]struct{}
	var sessionBoundAccountID int64
	var ownerID int64
	if sessionKey != "" {
		var lookupErr error
		sessionBoundAccountID, lookupErr = h.gatewayService.GetCachedSessionAccountID(c.Request.Context(), apiKey.GroupID, sessionKey)
		if continuation {
			if failoverClientGone(c) {
				return
			}
			if lookupErr != nil && !errors.Is(lookupErr, service.ErrStickySessionNotFound) {
				googleError(c, http.StatusServiceUnavailable, geminiInteractionOwnerUnavailable)
				return
			}
			if sessionBoundAccountID <= 0 {
				googleError(c, http.StatusNotFound, "Previous interaction is not available to this API key and group")
				return
			}
			// A provider-owned ID is not a normal sticky session. Reuse the
			// bound-account exclusions and keep its owner key out of the
			// scheduler's ordinary clear/rebind paths.
			ownerID = sessionBoundAccountID
			selectionSessionKey = ""
			continuationExclusions, err = h.gatewayService.GeminiExplicitCacheExclusions(c.Request.Context(), apiKey.GroupID, sessionBoundAccountID)
			if err != nil {
				if !failoverClientGone(c) {
					googleError(c, http.StatusServiceUnavailable, geminiInteractionOwnerUnavailable)
				}
				return
			}
		}
		if sessionBoundAccountID > 0 {
			prefetchedGroupID := int64(0)
			if apiKey.GroupID != nil {
				prefetchedGroupID = *apiKey.GroupID
			}
			ctx := service.WithPrefetchedStickySession(c.Request.Context(), sessionBoundAccountID, prefetchedGroupID, h.metadataBridgeEnabled())
			c.Request = c.Request.WithContext(ctx)
		}
	}

	hasBoundSession := sessionKey != "" && sessionBoundAccountID > 0
	maxAccountSwitches := h.maxAccountSwitchesGemini
	fs := NewFailoverState(maxAccountSwitches, hasBoundSession)
	fs.SetBoundAccountID(sessionBoundAccountID)
	stickyGuard := newStickySessionRollbackGuard(h.gatewayService, selectionSessionKey)
	defer func() {
		stickyGuard.RollbackIfUnserved(c.Request.Context(), reqLog)
	}()
	skippedIncompatible := make(map[int64]struct{})
	var streamVetoes genericStreamVetoes

	respondGroupBlock := func(err error) bool {
		if !errors.Is(err, service.ErrNonStreamingGroupUnsupported) {
			return false
		}
		if fs.LastFailoverErr != nil {
			h.handleGeminiFailoverExhausted(c, fs.LastFailoverErr)
		} else {
			writeGeminiInteractionsNonStreamingError(c, nonStreamingGroupUnsupportedMessage)
		}
		return true
	}

	for {
		if failoverClientGone(c) {
			return
		}
		excluded := streamVetoes.withExcluded(fs.FailedAccountIDs)
		if continuation {
			excluded = mergeAccountIDSets(continuationExclusions, excluded)
		}
		if len(skippedIncompatible) != 0 {
			excluded = mergeAccountIDSets(skippedIncompatible, excluded)
		}
		selection, err := h.gatewayService.SelectAccountWithLoadAwareness(c.Request.Context(), apiKey.GroupID, selectionSessionKey, modelName, excluded, "", int64(0))
		if err != nil {
			if failoverClientGone(c) {
				reqLog.Info("gemini.interactions.account_select_aborted_client_disconnected", zap.Error(err))
				return
			}
			if respondGroupBlock(err) {
				return
			}
			if fs.LastFailoverErr != nil {
				h.handleGeminiFailoverExhausted(c, fs.LastFailoverErr)
				return
			}
			if errors.Is(err, service.ErrNoAvailableAccounts) &&
				(service.IsNonStreamingTextGeneration(c.Request.Context()) || len(skippedIncompatible) != 0) {
				compatible, nonStreamingUnsupported := h.gatewayService.DiagnoseGeminiInteractionsAvailability(c.Request.Context(), apiKey.GroupID, modelName, ownerID)
				if nonStreamingUnsupported {
					message := nonStreamingUnsupportedMessage
					if continuation {
						message = geminiInteractionOwnerNonStreaming
					}
					writeGeminiInteractionsNonStreamingError(c, message)
					return
				}
				if !continuation && !compatible && len(skippedIncompatible) != 0 {
					googleError(c, http.StatusBadRequest, "No compatible Gemini accounts available for Interactions API")
					return
				}
			}
			if continuation {
				googleError(c, http.StatusServiceUnavailable, geminiInteractionOwnerUnavailable)
				return
			}
			cls := classifyNoAccountErrorFromGin(c, h.gatewayService, apiKey, modelName, modelName, service.PlatformGemini)
			message := cls.Message
			if !cls.ModelNotFound {
				markOpsRoutingCapacityLimitedIfNoAvailable(c, err)
				message = "No available Gemini accounts: " + err.Error()
			}
			googleError(c, cls.Status, message)
			return
		}

		account := selection.Account
		effectiveGroupID := selectionGroupID(selection, apiKey.GroupID)
		stickyGuard.RecordSelection(apiKey.GroupID, selection)
		if continuation && (account.ID != sessionBoundAccountID || derefGroupID(effectiveGroupID) != derefGroupID(apiKey.GroupID)) {
			if release := selectionReleaseFunc(selection); release != nil {
				release()
			}
			googleError(c, http.StatusServiceUnavailable, geminiInteractionOwnerUnavailable)
			return
		}
		if !service.IsGeminiInteractionsSupportedAccount(account) {
			if selection.Acquired && selection.ReleaseFunc != nil {
				selection.ReleaseFunc()
			}
			if continuation {
				googleError(c, http.StatusServiceUnavailable, geminiInteractionOwnerUnavailable)
				return
			}
			stickyGuard.MarkAccountCleared(effectiveGroupID, account.ID)
			skippedIncompatible[account.ID] = struct{}{}
			continue
		}
		if rejectSelectedAccountIfModerated(c, account.ID, selectionReleaseFunc(selection), googleSecurityAuditError) {
			return
		}
		setOpsSelectedAccount(c, account.ID, account.Platform)

		accountReleaseFunc := selection.ReleaseFunc
		if !selection.Acquired {
			if selection.WaitPlan == nil {
				markOpsRoutingCapacityLimited(c)
				googleError(c, http.StatusServiceUnavailable, "No available Gemini accounts")
				return
			}
			accountWaitCounted := false
			canWait, err := geminiConcurrency.IncrementAccountWaitCount(c.Request.Context(), account.ID, selection.WaitPlan.MaxWaiting)
			if err != nil {
				reqLog.Warn("gemini.interactions.account_wait_counter_increment_failed", zap.Int64("account_id", account.ID), zap.Error(err))
			} else if !canWait {
				googleQueueFullError(c)
				return
			}
			if err == nil && canWait {
				accountWaitCounted = true
			}
			defer func() {
				if accountWaitCounted {
					geminiConcurrency.DecrementAccountWaitCount(c.Request.Context(), account.ID)
				}
			}()

			accountReleaseFunc, err = geminiConcurrency.AcquireAccountSlotWithWaitTimeout(
				c,
				account.ID,
				selection.WaitPlan.MaxConcurrency,
				selection.WaitPlan.Timeout,
				stream,
				&streamStarted,
			)
			if err != nil {
				reqLog.Warn("gemini.interactions.account_slot_acquire_failed", zap.Int64("account_id", account.ID), zap.Error(err))
				googleConcurrencyError(c, err, "account")
				return
			}
			if accountWaitCounted {
				geminiConcurrency.DecrementAccountWaitCount(c.Request.Context(), account.ID)
				accountWaitCounted = false
			}
		}

		if failoverClientGone(c) {
			if accountReleaseFunc != nil {
				accountReleaseFunc()
			}
			return
		}
		admissionCtx := service.ContextWithSelectionProfitGate(c.Request.Context(), selection)
		latest, vetoed, reason := h.gatewayService.GatewayProfitControlVetoLatest(admissionCtx, account)
		if vetoed {
			if accountReleaseFunc != nil {
				accountReleaseFunc()
			}
			reqLog.Debug("gemini.interactions.account_slot_profit_vetoed", zap.Int64("account_id", account.ID), zap.String("reason", reason))
			if continuation {
				googleError(c, http.StatusServiceUnavailable, geminiInteractionOwnerUnavailable)
				return
			}
			if fs.RecordProfitVeto(account.ID) == FailoverExhausted {
				markOpsRoutingCapacityLimited(c)
				googleError(c, http.StatusServiceUnavailable, profitVetoExhaustedMessage)
				return
			}
			continue
		}
		account = latest
		if reselect, checkErr := streamVetoes.recheck(admissionCtx, h.gatewayService, account, apiKey.GroupID, effectiveGroupID, selectionSessionKey, accountReleaseFunc); checkErr != nil {
			if failoverClientGone(c) || respondGroupBlock(checkErr) {
				return
			}
			if continuation {
				if errors.Is(checkErr, service.ErrNonStreamingAccountUnsupported) {
					writeGeminiInteractionsNonStreamingError(c, geminiInteractionOwnerNonStreaming)
				} else {
					googleError(c, http.StatusServiceUnavailable, geminiInteractionOwnerUnavailable)
				}
				return
			}
			if reselect {
				continue
			}
			googleError(c, http.StatusServiceUnavailable, "Service temporarily unavailable")
			return
		}
		if !service.IsGeminiInteractionsSupportedAccount(account) {
			if accountReleaseFunc != nil {
				accountReleaseFunc()
			}
			if continuation {
				googleError(c, http.StatusServiceUnavailable, geminiInteractionOwnerUnavailable)
				return
			}
			skippedIncompatible[account.ID] = struct{}{}
			continue
		}
		if !continuation && (selection.ProfitGateActive() || !selection.Acquired) {
			bound, err := h.gatewayService.BindStickySessionAfterProfitAdmissionStatus(admissionCtx, effectiveGroupID, sessionKey, account.ID)
			if err != nil {
				reqLog.Warn("gemini.interactions.bind_sticky_session_failed", zap.Int64("account_id", account.ID), zap.Error(err))
			} else {
				stickyGuard.RecordPostAdmissionBind(effectiveGroupID, bound, account.ID)
			}
		}
		accountReleaseFunc = wrapReleaseOnDone(c.Request.Context(), accountReleaseFunc)

		requestCtx := c.Request.Context()
		if fs.SwitchCount > 0 {
			requestCtx = service.WithAccountSwitchCount(requestCtx, fs.SwitchCount, h.metadataBridgeEnabled())
		}
		result, interactionID, err := h.geminiCompatService.ForwardInteractions(requestCtx, c, account, modelName, stream, body)
		if accountReleaseFunc != nil {
			accountReleaseFunc()
		}
		if err != nil {
			var failoverErr *service.UpstreamFailoverError
			if errors.As(err, &failoverErr) {
				if failoverClientGone(c) {
					return
				}
				if continuation || failoverErr.NextAccountAction != service.NextAccountRetry {
					h.handleGeminiFailoverExhausted(c, failoverErr)
					return
				}
				failoverAction := fs.HandleFailoverError(c.Request.Context(), h.gatewayService, account.ID, account.Platform, account.GetPoolModeRetryCount(), failoverErr)
				switch failoverAction {
				case FailoverContinue:
					if h.gatewayService.ShouldClearStickyAccount(account, modelName) {
						stickyGuard.MarkAccountCleared(effectiveGroupID, account.ID)
					}
					continue
				case FailoverExhausted:
					h.handleGeminiFailoverExhausted(c, fs.LastFailoverErr)
					return
				case FailoverCanceled:
					failoverClientGone(c)
					return
				}
			}
			if failoverClientGone(c) {
				return
			}
			reqLog.Error("gemini.interactions.forward_failed", zap.Int64("account_id", account.ID), zap.Error(err))
			return
		}

		userAgent := c.GetHeader("User-Agent")
		clientIP := ip.GetClientIP(c)
		requestPayloadHash := service.HashUsageRequestPayload(body)
		inboundEndpoint := GetInboundEndpoint(c)
		upstreamEndpoint := GetUpstreamEndpoint(c, account.Platform)
		forceCacheBilling := fs.ForceCacheBillingFor(account.ID)
		quotaPlatform := service.QuotaPlatform(c.Request.Context(), apiKey)
		sessionID := service.ExtractClientSessionID(c)
		channelUsageFields := clientRequestedUsageFields(c, channelMapping, reqModel, result.UpstreamModel)
		h.submitUsageRecordTask(c.Request.Context(), func(ctx context.Context) {
			if err := h.gatewayService.RecordUsage(ctx, &service.RecordUsageInput{
				Result:             result,
				QuotaPlatform:      quotaPlatform,
				APIKey:             apiKey,
				User:               apiKey.User,
				Account:            account,
				Subscription:       subscription,
				PricingAt:          pricingAt,
				InboundEndpoint:    inboundEndpoint,
				UpstreamEndpoint:   upstreamEndpoint,
				UserAgent:          userAgent,
				IPAddress:          clientIP,
				RequestPayloadHash: requestPayloadHash,
				ForceCacheBilling:  forceCacheBilling,
				APIKeyService:      h.apiKeyService,
				SessionID:          sessionID,
				ChannelUsageFields: channelUsageFields,
			}); err != nil {
				logger.L().With(
					zap.String("component", "handler.gemini_v1beta.interactions"),
					zap.Int64("user_id", authSubject.UserID),
					zap.Int64("api_key_id", apiKey.ID),
					zap.Any("group_id", apiKey.GroupID),
					zap.String("model", modelName),
					zap.Int64("account_id", account.ID),
				).Error("gemini.interactions.record_usage_failed", zap.Error(err))
			}
		})
		stickyGuard.MarkServed()
		if selectionSessionKey != "" && (stickyGuard.ShouldRefreshOnSuccess(effectiveGroupID, account.ID) || len(skippedIncompatible) != 0) {
			bindCtx, cancelBind := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 5*time.Second)
			replaceable := stickyGuard.ReplaceableAccountIDs(effectiveGroupID, account.ID, nil)
			if sessionBoundAccountID > 0 && len(skippedIncompatible) != 0 && sessionBoundAccountID != account.ID {
				replaceable = append(replaceable, sessionBoundAccountID)
			}
			_ = h.gatewayService.BindStickySessionUnlessRebound(bindCtx, effectiveGroupID, selectionSessionKey, account.ID, replaceable)
			cancelBind()
		}
		if interactionID != "" && derefGroupID(effectiveGroupID) == derefGroupID(apiKey.GroupID) {
			nextKey := geminiInteractionStickyKey(apiKey.ID, interactionID)
			bindCtx, cancelBind := context.WithTimeout(context.WithoutCancel(c.Request.Context()), 5*time.Second)
			if err := h.gatewayService.BindStickySessionUnlessRebound(bindCtx, apiKey.GroupID, nextKey, account.ID, nil); err != nil {
				reqLog.Warn("gemini.interactions.bind_owner_failed", zap.Error(err))
			}
			cancelBind()
		}
		return
	}
}

func writeGeminiInteractionsNonStreamingError(c *gin.Context, message string) {
	service.MarkOpsClientBusinessLimited(c, service.OpsClientBusinessLimitedReasonLocalModelConfiguration)
	c.Header("Retry-After", "")
	c.JSON(http.StatusBadRequest, gin.H{"error": gin.H{
		"code":    http.StatusBadRequest,
		"status":  "INVALID_ARGUMENT",
		"message": message,
		"details": []gin.H{{"@type": "type.googleapis.com/google.rpc.ErrorInfo", "reason": nonStreamingUnsupportedCode}},
	}})
}

func buildGeminiInteractionSessionKey(apiKeyID int64, model string, body []byte) string {
	inputRaw := strings.TrimSpace(gjson.GetBytes(body, "input").Raw)
	if inputRaw == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(strconv.FormatInt(apiKeyID, 10) + ":" + model + ":" + inputRaw))
	return "gemini:interaction-input:" + hex.EncodeToString(sum[:16])
}

func geminiInteractionStickyKey(apiKeyID int64, interactionID string) string {
	sum := sha256.Sum256([]byte(strconv.FormatInt(apiKeyID, 10) + ":" + strings.TrimSpace(interactionID)))
	return "gemini:interaction:" + hex.EncodeToString(sum[:16])
}
