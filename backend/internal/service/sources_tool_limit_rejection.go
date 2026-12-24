package service

import (
	"bytes"
	"context"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// Removing a tool limit can start paid work. Only a complete, unambiguous
// validation error can establish that the original request did not run.
type toolLimitRejection uint8

const (
	toolLimitUnrelated toolLimitRejection = iota
	toolLimitRejected
	toolLimitStop
)

var toolLimitMessage = regexp.MustCompile(`^(?i:unknown|unsupported) (?i:parameter)(?:\s*[:=]\s*|\s+is\s+|\s+)(?:max_tool_calls|'max_tool_calls'|"max_tool_calls")\.?$`)

func classifyToolLimitRejection(status int, payload []byte, sent, previouslyLimited bool) toolLimitRejection {
	limited := sent || previouslyLimited
	root := parseRawJSONView(payload)
	diagnostic := root.Get("error")
	param := diagnostic.Get("param")
	message := strings.TrimSpace(diagnostic.Get("message").Str)
	detail := strings.TrimSpace(root.Get("detail").Str)
	mentions := strings.Contains(strings.ToLower(message), "max_tool_calls") || strings.Contains(strings.ToLower(param.Str), "max_tool_calls") ||
		strings.Contains(strings.ToLower(detail), "max_tool_calls") || strings.Contains(strings.ToLower(root.Get("message").Str), "max_tool_calls")
	if !limited && !mentions {
		return toolLimitUnrelated
	}
	if status != http.StatusBadRequest {
		// An upstream or proxy error is not proof that a paid request was
		// rejected at admission. Only allow a clean, explicit refusal.
		if !mentions && !previouslyLimited && toolLimitAdmissionRefused(status, payload, root, diagnostic) {
			return toolLimitUnrelated
		}
		return toolLimitStop
	}
	if !utf8.Valid(payload) || !gjson.ValidBytes(payload) {
		return toolLimitStop
	}
	// Some compatible endpoints send only a detail string. Additional keys,
	// even duplicate ones, can hide execution results or another diagnostic.
	if root.Get("detail").Exists() {
		if !root.IsObject() || len(root.Map()) != 1 || hasDuplicateJSONObjectKeys(root) || detail == "" {
			return toolLimitStop
		}
		message = detail
	} else if !responsesCapabilityEnvelope(root, diagnostic) {
		return toolLimitStop
	}
	if !mentions {
		// Do not re-enter compact, encrypted-content or pool recovery
		// on an ambiguous 400. A known admission rejection can still route.
		if diagnostic.Get("code").Str == "model_not_found" {
			return toolLimitUnrelated
		}
		return toolLimitStop
	}
	if !sent || previouslyLimited || (param.Type != gjson.Null && param.Str != "max_tool_calls") {
		return toolLimitStop
	}
	code := diagnostic.Get("code").Str
	for _, kind := range []string{diagnostic.Get("type").Str, code} {
		switch kind {
		case "", "invalid_request_error", "invalid_parameter", "unknown_parameter", "unsupported_parameter":
		default:
			return toolLimitStop
		}
	}
	if toolLimitMessage.MatchString(message) ||
		(message == "" && param.Str == "max_tool_calls" && (code == "unknown_parameter" || code == "unsupported_parameter")) {
		return toolLimitRejected
	}
	return toolLimitStop
}

func hasResponsesToolLimit(body []byte) bool {
	return (bytes.Contains(body, []byte("max_tool_calls")) || JSONMayEscapePlainASCII(body)) &&
		parseRawJSONView(body).Get("max_tool_calls").Exists()
}

func toolLimitAdmissionRefused(status int, payload []byte, root, diagnostic gjson.Result) bool {
	if !utf8.Valid(payload) || !gjson.ValidBytes(payload) || !responsesCapabilityEnvelope(root, diagnostic) {
		return false
	}
	code := diagnostic.Get("code").Str
	switch status {
	case http.StatusUnauthorized:
		return code == "invalid_api_key"
	case http.StatusForbidden:
		return code == "permission_denied"
	case http.StatusNotFound:
		return code == "model_not_found"
	case http.StatusTooManyRequests:
		return code == "rate_limit_exceeded" || code == "insufficient_quota"
	}
	return false
}

// The request budget survives account selection. A compatibility attempt
// that removed the limit must never start a new retry chain.
func (s *openAIResponsesRejectedFieldRetryState) stopToolLimitReplay(status int, wire, payload []byte, complete bool) bool {
	request := parseRawJSONView(wire)
	sent := request.Get("max_tool_calls").Exists()
	s.budget.mu.Lock()
	defer s.budget.mu.Unlock()
	if s.budget.toolLimitRemoved || ((sent || s.limited) && !complete) {
		return true
	}
	decision := classifyToolLimitRejection(status, payload, sent, s.limited && !sent)
	if decision == toolLimitRejected {
		if !complete || hasDuplicateJSONObjectKeys(request) || s.budget.attempts >= maxOpenAIResponsesRejectedFieldRetries {
			return true
		}
		s.budget.toolLimitRemoved = true
	}
	return decision == toolLimitStop
}

// Preserve the original error response. Never authorize a new submission
// after a partial read, an SSE response, cancellation or downstream output.
func (s *openAIResponsesRejectedFieldRetryState) stopToolLimitHTTPReplay(ctx context.Context, c *gin.Context, resp *http.Response, wire, payload []byte, complete bool) bool {
	complete = complete && (resp.ContentLength <= 0 || resp.ContentLength == int64(len(payload))) &&
		!isEventStreamResponse(resp.Header) &&
		(ctx == nil || ctx.Err() == nil) && (c == nil || !IsResponseCommitted(c))
	for _, directive := range resp.Header.Values("X-Should-Retry") {
		for _, value := range strings.Split(directive, ",") {
			if strings.EqualFold(strings.TrimSpace(value), "false") {
				complete = false
			}
		}
	}
	if !s.stopToolLimitReplay(resp.StatusCode, wire, payload, complete) {
		return false
	}
	stopOpenAIUnknownUpstreamSubmission(c, nil)
	return true
}

// A 2xx HTTP status is not a pre-execution rejection. In particular a
// response.failed event can arrive after paid work but before visible text.
// Collect only standard usage counters. A completed tool or a vendor cost
// field is evidence against replay, never an amount to debit.
type toolLimitObservation struct {
	usage    OpenAIUsage
	executed bool
	terminal bool
	failure  string
}

type toolLimitObservationKey struct{}

func (s *openAIResponsesRejectedFieldRetryState) observeToolLimit(ctx context.Context) (context.Context, *toolLimitObservation) {
	if !s.limited {
		return ctx, nil
	}
	observation := &toolLimitObservation{}
	return context.WithValue(ctx, toolLimitObservationKey{}, observation), observation
}

func toolLimitObservationFrom(ctx context.Context) *toolLimitObservation {
	if ctx == nil {
		return nil
	}
	o, _ := ctx.Value(toolLimitObservationKey{}).(*toolLimitObservation)
	return o
}

func (o *toolLimitObservation) observe(event string, payload []byte) {
	if o == nil {
		return
	}
	if bytes.Contains(payload, []byte(`"usage"`)) {
		if usage, ok := extractOpenAIUsageFromJSONBytes(payload); ok && openAIUsageHasTokens(&usage) {
			if openAIStreamEventTypeIsTerminal(event) {
				// A non-zero terminal snapshot is authoritative, just as
				// in parseSSEUsageBytesWithType. Never add two snapshots.
				o.usage = usage
			} else {
				mergeOpenAIUsageNonZero(&o.usage, usage)
			}
			o.executed = true
		}
	}
	if !o.executed {
		switch event {
		case "response.web_search_call.completed", "response.output_item.done", "response.output_text.delta", "response.function_call_arguments.delta":
			o.executed = true
		default:
			if bytes.Contains(payload, []byte(`"output"`)) {
				if output, ok := openAIResponsesCompletedOutput(payload); ok && len(output.Array()) != 0 {
					o.executed = true
				}
			}
		}
	}
	if openAIStreamEventTypeIsTerminal(event) {
		o.terminal = true
	}
	switch event {
	case "response.failed", "error":
		o.failure = event
	case "response.completed", "response.done":
		if o.failure == "error" {
			// Some compatible providers follow a provisional bare error
			// with an authoritative success, as in the native Codex path.
			o.failure = ""
		}
		if toolLimitFailedCompletion(payload) {
			o.failure = "response.failed"
		}
	}
}

// A transport sentinel alone is not a completed Responses turn. An
// explicit failure embedded in a completion must not be reported as success.
func (o *toolLimitObservation) streamFailure(event string, data []byte) []byte {
	if o == nil {
		return nil
	}
	o.observe(event, data)
	if (!o.terminal && bytes.Equal(bytes.TrimSpace(data), []byte("[DONE]"))) ||
		(sourcesResponsesCompletion(event) && o.failure != "") {
		o.failure = "response.failed"
		return []byte(`{"type":"response.failed","response":{"status":"failed","error":{"code":"upstream_error","message":"Upstream response did not complete"}}}`)
	}
	return nil
}

func (o *toolLimitObservation) failureKind() string {
	if o.executed {
		return "tool_limit_execution_observed"
	}
	return "tool_limit_result_unknown"
}

// Keep the original error while returning verified metering through the
// normal partial-result path. Never bind a failed response for continuation.
func (o *toolLimitObservation) stop(c *gin.Context, err error) *OpenAIUsage {
	stopOpenAIUnknownUpstreamSubmission(c, err)
	if o.failure == "" {
		o.failure = "stream_incomplete"
	}
	if !openAIUsageHasTokens(&o.usage) {
		return nil
	}
	return &o.usage
}

// Inspect all frames, including those before the failure. A complete
// application/json document may also arrive with an SSE content type.
func (s *OpenAIGatewayService) toolLimitBufferedFailure(ctx context.Context, c *gin.Context, account *Account, resp *http.Response, body []byte, passthrough bool) (*OpenAIUsage, error) {
	o := toolLimitObservationFrom(ctx)
	if o == nil {
		return nil, nil
	}
	var failed []byte
	if bodyHasSSEFraming(body) {
		forEachOpenAISSEFrame(string(body), func(event string, data []byte) {
			o.observe(event, data)
			if o.failure != "" && openAIStreamEventTypeIsTerminal(event) {
				failed = data
			}
		})
		if !o.terminal {
			o.failure = "stream_incomplete"
		}
	} else if gjson.ValidBytes(body) {
		root := parseRawJSONView(body)
		o.observe(root.Get("type").Str, body)
		if root.Get("status").Str == "failed" || root.Get("response.status").Str == "failed" || openAIResponsesCompletedHasError(body) || o.failure != "" {
			o.failure = "response.failed"
			failed = body
		}
	}
	if o.failure == "" {
		return nil, nil
	}
	stopOpenAIUnknownUpstreamSubmission(c, nil)
	if !markOpenAICyberPolicyEvent(c, failed, http.StatusOK, &o.usage) {
		MarkOpenAIUpstreamSafetyEvent(c, http.StatusOK, failed, resp.Header.Get("x-request-id"))
	}
	message := extractOpenAISSEErrorMessage(failed)
	if message == "" {
		message = "Upstream response did not complete"
	}
	s.recordOpenAIStreamUpstreamError(c, account, passthrough, resp.Header.Get("x-request-id"), o.failureKind(), failed, message)
	return &o.usage, s.writeOpenAINonStreamingProtocolError(resp, c, account, failed, message)
}

func (o *toolLimitObservation) observePartial(body []byte) {
	if o == nil {
		return
	}
	// A truncated last frame cannot be trusted, even if its prefix parses.
	end := max(bytes.LastIndex(body, []byte("\n\n")), bytes.LastIndex(body, []byte("\r\n\r\n")))
	if end > 0 {
		forEachOpenAISSEFrame(string(body[:end]), o.observe)
	}
}
