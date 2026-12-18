package service

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics/timing"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// ObserveResponsesForward reads only the already resolved result. Never generate
// a fallback billing ID: the actual asynchronous writer would generate another.
func ObserveResponsesForward(ctx context.Context, r *timing.Recorder, result *OpenAIForwardResult, err error) {
	if result == nil {
		r.EndForward("", false, err != nil, false)
		return
	}
	var usageID string
	client, _ := ctx.Value(ctxkey.ClientRequestID).(string)
	local, _ := ctx.Value(ctxkey.RequestID).(string)
	if result.OpenAIWSMode {
		usageID = firstNonEmpty(result.RequestID, result.wsFallbackBillingID)
	} else if strings.TrimSpace(client) != "" || strings.TrimSpace(local) != "" || strings.TrimSpace(result.RequestID) != "" {
		usageID = resolveUsageBillingRequestID(ctx, result.RequestID)
	}
	output := result.Usage.OutputTokens > 0 || result.Usage.ImageOutputTokens > 0 || result.ImageCount > 0 || result.SearchCount > 0
	r.EndForward(usageID, output, err != nil || result.UpstreamRejection != nil, result.ClientDisconnect)
}

// Keep the original Do call and the delivery/replay decision independent. The
// trace sees connection timing only. No header map is passed to diagnostics.
func (s *OpenAIGatewayService) doTimedResponsesUpstream(c *gin.Context, req *http.Request, proxy string, account *Account, start time.Time) (*http.Response, error) {
	r := timing.From(req.Context())
	req = r.BeginHTTP(req, start)
	resp, err := s.doOpenAIUpstream(req, proxy, account)
	ms := time.Since(start).Milliseconds()
	SetOpsLatencyMs(c, OpsUpstreamLatencyMsKey, ms)
	if r != nil {
		status, id := 0, ""
		if resp != nil {
			status = resp.StatusCode
			// Do not let a misconfigured header override select a credential.
			name := strings.ToLower(UpstreamRequestIDHeaderName(account))
			if strings.HasSuffix(name, "request-id") || strings.HasSuffix(name, "requestid") || strings.HasSuffix(name, "trace-id") || name == "cf-ray" {
				id = UpstreamRequestIDFromHeaders(account, resp.Header)
			}
			if id == "" {
				id = strings.TrimSpace(resp.Header.Get("X-Request-ID"))
			}
		}
		r.EndHTTP(status, id, ms)
	}
	return resp, err
}

// Only additional diagnostic work is bounded here. Larger frames follow the
// gateway's existing limits, and their already computed signals are still used.
const maxTimingFrameBytes = 256 << 10

// Read the original terminal shape before the gateway normalizes missing output
// into an empty array. Only boolean evidence and fixed outcome codes survive.
func observeResponsesTerminal(r *timing.Recorder, event string, payload []byte, prewarm bool) {
	if r == nil {
		return
	}
	switch event {
	case "response.failed", "error":
		r.Terminal(timing.Failed, false)
		return
	case "response.incomplete":
		r.Terminal(timing.Incomplete, false)
		return
	case "response.cancelled", "response.canceled":
		r.Terminal(timing.Canceled, false)
		return
	case "response.completed", "response.done", "json":
	default:
		return
	}
	if len(payload) > maxTimingFrameBytes || !gjson.ValidBytes(payload) {
		r.MissingOutputEvidence()
		return
	}
	root := parseRawJSONView(payload)
	reply := root.Get("response")
	if !reply.IsObject() {
		reply = root
	}
	status := reply.Get("status").String()
	switch status {
	case "failed":
		r.Terminal(timing.Failed, false)
		return
	case "incomplete":
		r.Terminal(timing.Incomplete, false)
		return
	case "canceled", "cancelled":
		r.Terminal(timing.Canceled, false)
		return
	}
	output := reply.Get("output")
	if r.NeedsVisible() && reply.Get("output_text").Str != "" {
		r.Visible()
	}
	if r.NeedsVisible() && output.IsArray() {
		output.ForEach(func(_, item gjson.Result) bool {
			if timingItemVisible(item) {
				r.Visible()
				return false
			}
			return true
		})
	}
	if reply.Get("error").Type != gjson.Null || root.Get("error").Type != gjson.Null {
		r.Terminal(timing.Failed, false)
		return
	}
	if status != "completed" && (event == "json" || status != "") {
		return
	}
	if !r.NeedsVisible() || prewarm {
		r.Terminal(timing.Completed, false)
		return
	}
	tokens := reply.Get("usage.output_tokens")
	if !tokens.Exists() {
		tokens = reply.Get("usage.completion_tokens")
	}
	empty := output.IsArray() && output.Get("#").Int() == 0 &&
		tokens.Type == gjson.Number && tokens.Raw == "0" &&
		!reply.Get("output_text").Exists() && !reply.Get("tool_calls").Exists() && !reply.Get("tool_usage").Exists()
	r.Terminal(timing.Completed, empty)
}

func timingItemVisible(item gjson.Result) bool {
	kind := item.Get("type").String()
	if kind == "message" {
		return openAIResponsesMessageItemHasVisibleText(item)
	}
	return strings.HasSuffix(kind, "_call") || openAIStreamItemHasVisibleOutput(item)
}

func observeResponsesEvent(r *timing.Recorder, event string, data []byte, visible bool, prewarm bool) {
	if r == nil {
		return
	}
	if visible && r.NeedsVisible() {
		r.Visible()
	}
	if openAIStreamEventTypeIsTerminal(event) {
		observeResponsesTerminal(r, event, data, prewarm)
		return
	}
	if !r.NeedsVisible() || openAIStreamEventIsMetadata(event) {
		return
	}
	if len(data) > maxTimingFrameBytes {
		r.MissingOutputEvidence()
		return
	}
	switch event {
	case "response.output_item.added", "response.output_item.done":
		if timingItemVisible(parseRawJSONView(data).Get("item")) {
			r.Visible()
		}
	case "response.refusal.done":
		if parseRawJSONView(data).Get("refusal").Str != "" {
			r.Visible()
		}
	}
}

// Passthrough and buffered responses have no precomputed visible-output flag.
func observeUnclassifiedResponsesEvent(r *timing.Recorder, event string, data []byte, prewarm bool) {
	if r == nil {
		return
	}
	visible := r.NeedsVisible() && len(data) <= maxTimingFrameBytes && !openAIStreamEventTypeIsTerminal(event) &&
		!openAIStreamEventIsMetadata(event) && openAIStreamDataStartsVisibleOutput(openAIWSPayloadStringView(data), event)
	observeResponsesEvent(r, event, data, visible, prewarm)
}

// Buffered Responses can also be SSE. Share the model observer's existing
// frame walk, and record visibility at the time the buffered body is available.
func observeBufferedResponses(ctx context.Context, observer *upstreamResponseModelObserver, body []byte) {
	r := timing.From(ctx)
	if bodyHasSSEFraming(body) {
		if r == nil {
			observeOpenAISSEBody(observer, string(body))
			return
		}
		prewarm := openAICachePrewarm(ctx)
		forEachOpenAISSEFrame(string(body), func(event string, data []byte) {
			observer.ObserveOpenAI(data, event)
			observeUnclassifiedResponsesEvent(r, event, data, prewarm)
		})
	} else {
		observer.ObserveOpenAI(body, strings.TrimSpace(gjson.GetBytes(body, "type").String()))
		if r != nil {
			observeResponsesTerminal(r, "json", body, openAICachePrewarm(ctx))
		}
	}
}
