package service

import (
	"context"
	"io"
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
	if err == nil && !result.OpenAIWSMode && result.UpstreamRejection == nil && !result.ClientDisconnect {
		aliases := r.ResultAliases()
		if digest := aliases.PendingResponseDigest(); digest != "" && digest == timing.ResultIDDigest(result.ResponseID) {
			aliases.Confirm()
		}
	}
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
		if err == nil && resp != nil && c != nil && account != nil && !IsTeamRequest(req.Context()) {
			raw, _ := c.Get(openAIHTTPResponseOwnerContextKey)
			if owner, ok := raw.(openAIHTTPResponseOwner); ok {
				if key := getAPIKeyFromContext(c); key != nil && (key.IsTeamKey() || key.ID != owner.apiKeyID || key.UserID != owner.userID ||
					key.User == nil || key.User.ID != owner.userID || key.User.Role == "team_wallet") {
					return resp, err
				}
				r.BindResponseOwner(owner.userID, owner.apiKeyID, account.ID)
			}
		}
	}
	return resp, err
}

// Only additional diagnostic work is bounded here. Larger frames follow the
// gateway's existing limits, and their already computed signals are still used.
const maxTimingFrameBytes = 256 << 10

// Read the original terminal shape before the gateway normalizes missing output
// into an empty array. Only boolean evidence and fixed outcome codes survive.
func observeResponsesTerminal(r *timing.Recorder, scope *responseAliasScope, event string, payload []byte, prewarm bool, at time.Time) {
	if r == nil {
		return
	}
	// The buffered bridge may deliver the first completion while this
	// observer continues through the remaining frames. Every terminal must
	// pass the original alias checks. An early return permanently rejects
	// this HTTP attempt, even if another frame reuses the same response ID.
	aliases := r.ResultAliases()
	checked := false
	if aliases != nil {
		defer func() {
			if !checked {
				aliases.Reject()
			}
		}()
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
		r.VisibleAt(at)
	}
	if r.NeedsVisible() && output.IsArray() {
		output.ForEach(func(_, item gjson.Result) bool {
			if timingItemVisible(item, true) {
				r.VisibleAt(at)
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
	if !prewarm {
		observeTerminalAliases(aliases, scope, event, root, reply)
		checked = true
	}
	if event != "json" && root.IsObject() {
		r.SemanticAt(at)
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

func timingItemVisible(item gjson.Result, final bool) bool {
	kind := item.Get("type").String()
	switch kind {
	case "message":
		return openAIResponsesMessageItemHasVisibleText(item)
	case "function_call", "custom_tool_call":
		// A final named no-argument call can be acted on, but an added
		// skeleton is only semantic progress, not usable output.
		status := item.Get("status").Str
		if final && item.Get("name").Str != "" && (status == "" || status == "completed") {
			return true
		}
	case "compaction", "compaction_summary":
		if item.Get("encrypted_content").Str != "" {
			return true
		}
	}
	return openAIStreamItemHasVisibleOutput(item)
}

func observeResponsesEvent(r *timing.Recorder, scope *responseAliasScope, event string, data []byte, visible bool, prewarm bool) {
	if r == nil {
		return
	}
	terminal := openAIStreamEventTypeIsTerminal(event)
	if !terminal && ((!r.NeedsSemantic() && !r.NeedsVisible()) || openAIStreamEventIsMetadata(event)) {
		return
	}
	at := time.Now()
	if visible {
		r.VisibleAt(at)
	}
	if terminal {
		observeResponsesTerminal(r, scope, event, data, prewarm, at)
		return
	}
	needsVisible := r.NeedsVisible()
	if len(data) > maxTimingFrameBytes {
		if needsVisible {
			r.MissingOutputEvidence()
		}
		return
	}

	semantic := r.NeedsSemantic() && strings.HasPrefix(event, "response.")
	itemEvent := needsVisible && (event == "response.output_item.added" || event == "response.output_item.done")
	refusalEvent := needsVisible && event == "response.refusal.done"
	if !semantic && !itemEvent && !refusalEvent {
		return
	}
	payload := strings.TrimSpace(openAIWSPayloadStringView(data))
	if payload == "" || payload == "[DONE]" {
		return
	}
	if !strings.HasPrefix(payload, "{") || !gjson.Valid(payload) {
		r.MissingOutputEvidence()
		return
	}
	if semantic {
		r.SemanticAt(at)
	}
	if itemEvent {
		item := gjson.Get(payload, "item")
		if timingItemVisible(item, event == "response.output_item.done") {
			r.VisibleAt(at)
		} else if strings.HasSuffix(item.Get("type").Str, "_call") {
			// An incomplete tool observation is not proof of an empty turn.
			r.MissingOutputEvidence()
		}
	} else if refusalEvent && gjson.Get(payload, "refusal").Str != "" {
		r.VisibleAt(at)
	}
}

// Passthrough and buffered responses have no precomputed visible-output flag.
func observeUnclassifiedResponsesEvent(r *timing.Recorder, scope *responseAliasScope, event string, data []byte, prewarm bool) {
	if r == nil {
		return
	}
	visible := r.NeedsVisible() && len(data) <= maxTimingFrameBytes && !openAIStreamEventTypeIsTerminal(event) &&
		!openAIStreamEventIsMetadata(event) && openAIStreamDataStartsVisibleOutput(openAIWSPayloadStringView(data), event)
	observeResponsesEvent(r, scope, event, data, visible, prewarm)
}

// Buffered Responses can also be SSE. Share the model observer's existing
// frame walk, and record visibility at the time the buffered body is available.
func observeBufferedResponses(ctx context.Context, scope *responseAliasScope, observer *upstreamResponseModelObserver, source io.Reader, body []byte) {
	r := timing.From(ctx)
	if bodyHasSSEFraming(body) {
		if r == nil {
			observeOpenAISSEBody(observer, string(body))
			return
		}
		prewarm := openAICachePrewarm(ctx)
		trusted := forEachOpenAISSEFrameWithName(string(body), func(header, event string, data []byte, closed bool) {
			aliases := r.ResultAliases()
			observeAliasEvent(aliases, scope, event, header, data)
			observer.observeBufferedResponsesFrame(header, event, data, closed)
			observeUnclassifiedResponsesEvent(r, scope, event, data, prewarm)
			if closed {
				dispatchAliasEvent(aliases, nil, source)
			} else if aliases != nil {
				aliases.Reject()
			}
		})
		if aliases := r.ResultAliases(); !trusted && aliases != nil {
			aliases.Reject()
		}
	} else {
		event := strings.TrimSpace(gjson.GetBytes(body, "type").String())
		if observer.managedSearch != nil {
			observer.managedSearch.observe(body, event)
		}
		observer.ObserveOpenAI(body, event)
		if r != nil {
			observeResponsesTerminal(r, scope, "json", body, openAICachePrewarm(ctx), time.Now())
		}
	}
}
