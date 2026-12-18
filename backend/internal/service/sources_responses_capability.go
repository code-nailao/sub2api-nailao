package service

import (
	"bytes"
	"context"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const OpenAIResponsesCapabilityUnsupported GatewayFailureReason = "openai_responses_capability_unsupported"
const responsesRetryMaskKey = "sources_responses_retry_capabilities"

// Only a structured audio declaration on the native HTTP attempt qualifies.
// The byte probes avoid parsing normal text requests and tool schemas.
func nativeResponsesAudioAttempt(c *gin.Context, account *Account, wire []byte) bool {
	if !bytes.Contains(wire, []byte(`"input_audio"`)) && !bytes.Contains(wire, []byte(`\u`)) {
		return false
	}
	if account == nil || !account.IsOpenAI() || c == nil || c.Request == nil ||
		GetOpenAIClientTransport(c) != OpenAIClientTransportHTTP || openAIResponsesRequestPathSuffix(c) != "" ||
		isOpenAICompatMessagesBridgeContext(c) {
		return false
	}
	_, managed := openAIForwardModelFromContext(c.Request.Context())
	return managed && declaredResponsesCapabilities(wire)&capAudioInput != 0
}

// This code can veto replay. It never identifies the unsupported feature or
// establishes that execution has not started.
func responsesCodexCapabilityError(payload []byte) bool {
	const code = "codex_unsupported_capability"
	return openAIStreamFailedEventErrorCode(payload) == code || gjson.GetBytes(payload, "code").Str == code
}

// Called after the strict pre-execution check. Pool retry settings and
// transient message fragments must not override an inconclusive rejection.
func stopResponsesAudioRetry(c *gin.Context, account *Account, stream bool, status int, complete bool, payload, wire []byte) bool {
	if !stream || status != http.StatusBadRequest || (complete && !responsesCodexCapabilityError(payload)) ||
		!nativeResponsesAudioAttempt(c, account, wire) {
		return false
	}
	c.Header("X-Should-Retry", "false")
	return true
}

type responsesAudioStreamKey struct{}

// Carry just the flag for this attempt, never the request or its audio.
func withResponsesAudioStream(ctx context.Context, c *gin.Context, account *Account, wire []byte) context.Context {
	audio := nativeResponsesAudioAttempt(c, account, wire)
	if current, _ := ctx.Value(responsesAudioStreamKey{}).(bool); current == audio {
		return ctx
	}
	return context.WithValue(ctx, responsesAudioStreamKey{}, audio)
}

// An in-band failure can follow execution even before visible output.
// Missing error.type must not turn it into a retryable server error.
func responsesAudioStreamRejection(ctx context.Context, payload []byte) bool {
	return ctx.Value(responsesAudioStreamKey{}) == true && responsesCodexCapabilityError(payload)
}

func responsesRetryCapabilities(c *gin.Context) responsesCapability {
	if c == nil {
		return 0
	}
	v, _ := c.Get(responsesRetryMaskKey)
	required, _ := v.(responsesCapability)
	return required
}

func (capability responsesCapability) name() string {
	switch capability & -capability {
	case capVideoRead:
		return "video_read"
	case capVideoReference:
		return "input_video_reference"
	case capAudioInput:
		return "input_audio"
	case capClock:
		return "clock"
	case capCacheOptions:
		return "prompt_cache_options"
	case capCacheBreakpoint:
		return "prompt_cache_breakpoint"
	}
	return "the requested capability"
}

func (capability responsesCapability) failure(action NextAccountAction) *UpstreamFailoverError {
	return &UpstreamFailoverError{
		Stage: GatewayFailureStageRequestCompatibility, Scope: GatewayFailureScopeRequest,
		Reason: OpenAIResponsesCapabilityUnsupported, NextAccountAction: action,
		StatusCode: http.StatusBadRequest, ClientStatusCode: http.StatusBadRequest,
		ClientMessage: "This route does not support " + capability.name() + ".",
	}
}

// Persistent mode can add its own clock. Its compatibility handling owns
// these rejections, including clocks supplied by the client.
func responsesPersistentClock(body []byte, model string) bool {
	req := parseRawJSONView(body)
	if openAIResponsesPersistentReasoningRequiresNative(req, model) {
		return true
	}
	var persistent bool
	req.Get("input").ForEach(func(_, item gjson.Result) bool {
		persistent = item.Get("type").Str == responsesConfigurationUpdate && openAIResponsesPersistentReasoningRequiresNative(item, model)
		return !persistent
	})
	return persistent
}

// A nil response is a local lookup. A real response must have been read in
// full before entering here. Never infer support from a timeout or SSE data.
func (s *OpenAIGatewayService) responsesCapabilityFailure(c *gin.Context, account *Account, model string,
	original, wire []byte, resp *http.Response, payload []byte,
) *UpstreamFailoverError {
	memory := &s.responsesCapabilities
	if resp != nil && resp.StatusCode != http.StatusBadRequest {
		return nil
	}
	required := responsesRetryCapabilities(c)
	if resp == nil && required == 0 && !memory.active() {
		return nil
	}
	var declared responsesCapability
	if resp == nil && required != 0 {
		// A fallback may map to an older model that strips cache settings.
		// Check before dispatch even if the route cannot teach us anything.
		declared = declaredResponsesCapabilities(wire)
		if missing := required &^ declared; missing != 0 {
			return missing.failure(NextAccountRetry)
		}
	}
	if s.accountRepo == nil || account == nil || !account.IsOpenAI() || account.IsOpenAIAgentIdentity() ||
		account.GetUpstreamRejectionProfile() != "" || c == nil || c.Request == nil || c.Writer == nil ||
		GetOpenAIClientTransport(c) != OpenAIClientTransportHTTP || openAIResponsesRequestPathSuffix(c) != "" ||
		isOpenAICompatMessagesBridgeContext(c) {
		return nil
	}
	// Only the native Responses handler owns this account-switch loop. A
	// delegated generic gateway and a bound WebSocket have different contracts.
	ctx := c.Request.Context()
	if _, managed := openAIForwardModelFromContext(ctx); !managed {
		return nil
	}
	protocol := APIProtocolResponses
	if isOpenAIResponsesLiteHeader(c.GetHeader(responsesLiteHeader)) {
		protocol = "responses-lite"
	}
	if account.IsShadow() {
		source := codexAccountIdentitySource(c, account)
		if source == account || source.IsOpenAIAgentIdentity() {
			return nil
		}
		parentRoute := responsesCapabilityRoute(source, model, protocol)
		protocol += "/" + strconv.FormatUint(parentRoute.route, 16)
	}
	// Most accounts have no rejection for this model. Don't inspect their
	// prompts just because a different account reported a limitation.
	var blocked responsesCapability
	if resp == nil {
		blocked = memory.lookup(account, model, protocol, allResponsesCapabilities)
		if blocked == 0 {
			return nil
		}
	}
	if declared == 0 {
		declared = declaredResponsesCapabilities(wire)
	}
	rejected := blocked & declared
	if resp != nil {
		rejected = rejectedResponsesCapability(resp.StatusCode, payload, declared, wire)
	}
	if rejected == 0 {
		return nil
	}
	requested := declaredResponsesCapabilities(original)
	rejected &= requested
	if rejected == 0 || rejected&capClock != 0 && (responsesPersistentClock(original, model) || responsesPersistentClock(wire, model)) {
		return nil
	}

	// A bound request should still reach its owner, even if that route
	// previously rejected an unrelated, stateless invocation.
	_, parent := openAIGuardianParentAffinityFromContext(ctx)
	safe := !parent && c.GetHeader(openAICodexTurnStateHeader) == "" && c.GetHeader(codexParentThreadIDHeader) == "" &&
		c.GetHeader("OpenAI-Project") == "" && c.GetHeader("OpenAI-Organization") == "" &&
		ctx.Err() == nil && !IsResponseCommitted(c) && OpenAICompactKeepaliveAdjustedWrittenSize(c) <= 0 &&
		responsesCapabilityStateless(original) && responsesCapabilityStateless(wire)
	if !safe && resp == nil {
		return nil
	}
	action := NextAccountStop
	if safe {
		action = NextAccountRetry
		c.Set(responsesRetryMaskKey, required|requested)
		if resp != nil {
			memory.remember(account, model, protocol, rejected)
		}
	}
	return rejected.failure(action)
}
