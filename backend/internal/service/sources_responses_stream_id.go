package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

const sourcesInvalidResponseIDCode = "invalid_upstream_response_id"

var errSourcesResponseID = errors.New("upstream response failed: missing or inconsistent response.id")

type sourcesResponseModeKey struct{}
type sourcesResponseMode uint32

const (
	sourcesRequireResponseID sourcesResponseMode = iota
	sourcesConfirmStatelessSDK
	sourcesStatelessSDK
	sourcesStatelessCodex
	sourcesSkipResponseID
)

// Evaluate the final upstream request after model mapping, policy and retry
// rewrites. Codex pins the initial effort and appends changes to input, so the
// last recognized update wins. Tools, prompt text and storage are not signals.
func sourcesVerifyAstraStreamID(model string, body []byte) bool {
	if openai.GPT63ModelID(model) == "" {
		return false
	}
	req := parseRawJSONView(body)
	// The public API's explicit 24h deadline is distinct from a clock
	// tool or a historical reasoning_deadline item. Fixed effort wins.
	persistent := false
	apply := func(reasoning gjson.Result) {
		effort := reasoning.Get("effort")
		switch {
		case isGPT63PersistentEffort(model, effort.Str):
			persistent = true
		case normalizeReasoningEffortMappingSource(effort.Str) != "":
			persistent = false
		case effort.Type == gjson.Null && reasoning.Get("experimental.persistent.deadline").Str == "24h":
			persistent = true
		}
	}
	apply(req.Get("reasoning"))
	if !bytes.Contains(body, []byte(responsesConfigurationUpdate)) && !JSONMayEscapePlainASCII(body) {
		return persistent
	}
	input := req.Get("input")
	if input.IsArray() {
		input.ForEach(func(_, item gjson.Result) bool {
			if item.Get("type").Str == responsesConfigurationUpdate {
				apply(item.Get("reasoning"))
			}
			return true
		})
	}
	return persistent
}

type sourcesAstraHTTPStreamKey struct{}

// Scope one attempt only. Never retain the request body in a stream context.
func withSourcesAstraStreamScope(ctx context.Context, model string, body []byte) context.Context {
	verify := sourcesVerifyAstraStreamID(model, body)
	if current, _ := ctx.Value(sourcesAstraHTTPStreamKey{}).(bool); current == verify {
		return ctx
	}
	return context.WithValue(ctx, sourcesAstraHTTPStreamKey{}, verify)
}

func sourcesHTTPStreamChecksID(ctx context.Context, account *Account) bool {
	verify, _ := ctx.Value(sourcesAstraHTTPStreamKey{}).(bool)
	return verify && account != nil && account.IsOpenAI()
}

// Check the original request before account policies can override storage.
// A previous_response_id on a Codex request can refer to an input prewarm.
func sourcesResponseRequestMode(c *gin.Context, body []byte) sourcesResponseMode {
	req := parseRawJSONView(body)
	stored := req.Get("store")
	if (stored.Exists() && stored.Type != gjson.False) || req.Get("background").Bool() ||
		req.Get("conversation").Exists() || req.Get("generate").Type == gjson.False ||
		req.Get("prompt_cache_options.prewarm").Bool() {
		return sourcesRequireResponseID
	}
	if isSourcesCodexClient(c) {
		if stored.Type == gjson.False {
			return sourcesStatelessCodex
		}
		return sourcesRequireResponseID
	}
	if req.Get("previous_response_id").Exists() {
		return sourcesRequireResponseID
	}
	// SDKs often omit store. Require explicit upstream confirmation in that case.
	if !stored.Exists() {
		return sourcesConfirmStatelessSDK
	}
	return sourcesStatelessSDK
}

func isSourcesCodexClient(c *gin.Context) bool {
	return c != nil && c.Request != nil && openai.IsCodexOfficialClientRequestStrict(c.GetHeader("User-Agent"))
}

func withSourcesResponseMode(ctx context.Context, c *gin.Context, body []byte) context.Context {
	return context.WithValue(ctx, sourcesResponseModeKey{}, sourcesResponseRequestMode(c, body))
}

func newSourcesResponsesStreamID(ctx context.Context) sourcesResponsesStreamID {
	mode, _ := ctx.Value(sourcesResponseModeKey{}).(sourcesResponseMode)
	if mode != sourcesSkipResponseID && openAICachePrewarm(ctx) {
		mode = sourcesRequireResponseID
	}
	return sourcesResponsesStreamID{mode: mode}
}

// One tracker per forwarding attempt or WebSocket turn. The top-level event id and the ids of output
// items are not response ids, even when their spelling happens to look right.
type sourcesResponsesStreamID struct {
	id     string
	reason string
	header string
	mode   sourcesResponseMode
	// Delay output-only errors until the terminal: a real ID needs no fallback.
	outputIssue string
	indexed     bool
	delivered   int
	done        map[int]sourcesCodexOutput
	original    map[int]sourcesCodexOutput
}

// Retain only the identity of completed items, never their text or arguments.
type sourcesCodexOutput struct {
	kind, id, callID, name, namespace string
	contentDigest                     [sha256.Size]byte
}

func sourcesCodexCompletedOutput(item gjson.Result) (sourcesCodexOutput, bool) {
	key := sourcesCodexOutput{kind: item.Get("type").Str, id: item.Get("id").Str}
	// A custom call carries free-form input and may omit status entirely.
	status := item.Get("status")
	if key.id == "" || (status.Str != "completed" && (key.kind != "custom_tool_call" || status.Exists())) {
		return key, false
	}
	switch key.kind {
	case "message":
		if item.Get("role").Str != "assistant" || !openAIResponsesMessageItemHasVisibleText(item) {
			return key, false
		}
		// Compare the text delivered with the final message without retaining it.
		digest := sha256.New()
		for _, part := range item.Get("content").Array() {
			if part.Get("type").Str == "output_text" {
				text := part.Get("text").Str
				fmt.Fprintf(digest, "%d:", len(text))
				_, _ = digest.Write([]byte(text))
			}
		}
		copy(key.contentDigest[:], digest.Sum(nil))
		return key, true
	case "function_call", "custom_tool_call":
		key.callID = item.Get("call_id").Str
		key.name = item.Get("name").Str
		key.namespace = item.Get("namespace").Str
		if key.callID == "" || key.name == "" {
			return key, false
		}
		var input string
		if key.kind == "custom_tool_call" {
			input = item.Get("input").Str
			if strings.TrimSpace(input) == "" {
				return key, false
			}
		} else {
			input = item.Get("arguments").Str
			if !gjson.Valid(input) || !gjson.Parse(input).IsObject() {
				return key, false
			}
		}
		key.contentDigest = sha256.Sum256([]byte(input))
		return key, true
	}
	return key, false
}

// Match stream positions, not the order in which parallel tools finished.
// Older streams omit every index and use delivery order, excluding reasoning.
func (s *sourcesResponsesStreamID) matchesOutput(output gjson.Result, original bool) bool {
	if !output.IsArray() {
		return false
	}
	n := 0
	for i, item := range output.Array() {
		if item.Get("type").Str == "reasoning" {
			if key, exists := s.done[i]; s.indexed && exists && key.kind != "reasoning" {
				return false
			}
			continue
		}
		pos := i
		if !s.indexed {
			pos = n
		}
		want, exists := s.done[pos]
		if original {
			if raw, changed := s.original[pos]; changed {
				want = raw
			}
		}
		key, ok := sourcesCodexCompletedOutput(item)
		if !ok || !exists || key != want {
			return false
		}
		n++
	}
	// A short upstream prefix can be completed by the normal SSE writer.
	// All supplied items must match and the final client output must be complete.
	return original || n == s.delivered
}

// Only use the empty, non-resumable ID when storage, usage and the output
// delivered before the terminal are independently verifiable.
func (s *sourcesResponsesStreamID) missingIDReason(data, upstream []byte) string {
	if s.mode == sourcesRequireResponseID || s.id != "" {
		return "response_id_missing"
	}
	r := parseRawJSONView(data).Get("response")
	stored := r.Get("store")
	if (stored.Exists() && stored.Type != gjson.False) ||
		(s.mode == sourcesConfirmStatelessSDK && stored.Type != gjson.False) ||
		r.Get("background").Bool() || r.Get("conversation").Type != gjson.Null {
		return "stateless_unconfirmed"
	}
	if r.Get("status").Str != "completed" || openAIResponsesCompletedHasError(data) ||
		r.Get("incomplete_details").Type != gjson.Null {
		return "completion_unconfirmed"
	}
	if usage := r.Get("usage.output_tokens"); usage.Type != gjson.Number || usage.Int() <= 0 {
		return "usage_unconfirmed"
	}
	if s.outputIssue != "" {
		return s.outputIssue
	}
	if s.delivered == 0 {
		return "missing_delivered_output"
	}
	output := r.Get("output")
	// A rewrite can restore tool names or even replace a short terminal
	// with the done items. Do not let it hide conflicting upstream evidence.
	if s.original != nil || !bytes.Equal(upstream, data) {
		raw := parseRawJSONView(upstream).Get("response.output")
		if raw.Exists() && (s.original != nil || raw.Raw != output.Raw) && !s.matchesOutput(raw, true) {
			return "upstream_output_mismatch"
		}
	}
	if !s.matchesOutput(output, false) {
		return "output_mismatch"
	}
	return ""
}

func sourcesResponsesCompletion(eventType string) bool {
	return eventType == "response.completed" || eventType == "response.done"
}

// Hold the SSE name until the data line has been checked. A failed terminal
// must not be preceded by an already committed "event: response.completed".
func (s *sourcesResponsesStreamID) writeHeader(writeString func(string) (int, error)) error {
	if s.header == "" {
		return nil
	}
	_, err := writeString(s.header + "\n")
	s.header = ""
	return err
}

// Ordinary streams are never rewritten or rejected here. Only a consistent
// terminal response.id can establish local continuation affinity. Never use
// the envelope id, a tool id or an earlier id missing from the terminal.
func (s *sourcesResponsesStreamID) observeBinding(eventType string, raw []byte) string {
	if s.reason != "" {
		return ""
	}
	switch eventType {
	case "response.created", "response.queued", "response.in_progress", "response.completed", "response.done":
		id := gjson.GetBytes(raw, "response.id")
		if (id.Type != gjson.String && id.Type != gjson.Null) || IsOpenAIPreviousResponseIDLikelyMessageID(id.Str) {
			s.reason = "response_id_invalid"
			return ""
		}
		if strings.TrimSpace(id.Str) == "" {
			return ""
		}
		if s.id != "" && id.Str != s.id {
			s.reason = "response_id_conflict"
			return ""
		}
		s.id = id.Str
		if sourcesResponsesCompletion(eventType) {
			return s.id
		}
	}
	return ""
}

// An error frame may identify the partial stream even though the ID must
// never become a continuation target without a successful terminal.
func (s *sourcesResponsesStreamID) errorFrameID(responseID string) string {
	if responseID == "" && s.reason == "" {
		return s.id
	}
	return responseID
}

func (s *sourcesResponsesStreamID) observe(eventType string, data []byte) {
	s.observeWire(eventType, data, data)
}

func (s *sourcesResponsesStreamID) observeWire(eventType string, data, upstream []byte) {
	switch eventType {
	case "response.output_item.done":
		s.observeDone(data, upstream)
	case "response.created", "response.queued", "response.in_progress":
		id := gjson.GetBytes(upstream, "response.id")
		if !gjson.ValidBytes(upstream) || (id.Type != gjson.String && id.Type != gjson.Null) {
			if s.mode != sourcesRequireResponseID {
				s.reason = "response_id_invalid"
			}
			return
		}
		if strings.TrimSpace(id.Str) == "" {
			return
		}
		if s.id != "" && id.Str != s.id {
			s.reason = "response_id_conflict"
		} else if s.id == "" {
			s.id = id.Str
		}
	}
}

func (s *sourcesResponsesStreamID) observeDone(data, upstream []byte) {
	if s.mode == sourcesRequireResponseID || s.id != "" || s.outputIssue != "" {
		return
	}
	frame := parseRawJSONView(data)
	item := frame.Get("item")
	idx := frame.Get("output_index")
	reasoning := item.Get("type").Str == "reasoning"
	if reasoning && !idx.Exists() {
		return
	}
	if len(s.done) != 0 && idx.Exists() != s.indexed {
		s.outputIssue = "invalid_output_index"
		return
	}
	pos := len(s.done)
	if idx.Exists() {
		i, err := strconv.Atoi(idx.Raw)
		if err != nil || i < 0 {
			s.outputIssue = "invalid_output_index"
			return
		}
		if _, exists := s.done[i]; exists {
			s.outputIssue = "duplicate_output_index"
			return
		}
		pos, s.indexed = i, true
	}
	if s.done == nil {
		s.done = make(map[int]sourcesCodexOutput)
	}
	if reasoning {
		// Reserve the position but never use reasoning as proof of delivery.
		s.done[pos] = sourcesCodexOutput{kind: "reasoning"}
		return
	}
	key, ok := sourcesCodexCompletedOutput(item)
	if !ok || !gjson.ValidBytes(data) {
		s.outputIssue = "invalid_delivered_output"
		return
	}
	// Keep a second fingerprint only for items whose identity changed.
	if !bytes.Equal(data, upstream) {
		raw, valid := sourcesCodexCompletedOutput(parseRawJSONView(upstream).Get("item"))
		if !valid || !gjson.ValidBytes(upstream) {
			s.outputIssue = "invalid_upstream_output"
			return
		}
		if raw != key {
			if s.original == nil {
				s.original = make(map[int]sourcesCodexOutput)
			}
			s.original[pos] = raw.clone()
		}
	}
	s.done[pos] = key.clone()
	s.delivered++
}

// The zero-copy JSON view otherwise keeps the entire SSE event alive.
func (key sourcesCodexOutput) clone() sourcesCodexOutput {
	key.id, key.callID, key.kind = strings.Clone(key.id), strings.Clone(key.callID), strings.Clone(key.kind)
	key.name, key.namespace = strings.Clone(key.name), strings.Clone(key.namespace)
	return key
}

// complete returns replacement bytes only when the wire needs repair. Preserve
// opaque upstream ids already present, but only copy canonical response ids.
func (s *sourcesResponsesStreamID) complete(data []byte) ([]byte, error) {
	return s.completeWire(data, data)
}

func (s *sourcesResponsesStreamID) completeWire(data, upstream []byte) ([]byte, error) {
	if s.reason != "" {
		return nil, errSourcesResponseID
	}
	if !gjson.ValidBytes(data) {
		s.reason = "invalid_terminal"
		return nil, errSourcesResponseID
	}
	id := gjson.GetBytes(data, "response.id")
	switch {
	case (id.Type != gjson.String && id.Type != gjson.Null) || IsOpenAIPreviousResponseIDLikelyMessageID(id.Str):
		s.reason = "response_id_invalid"
	case strings.TrimSpace(id.Str) != "":
		if s.id == "" || id.Str == s.id {
			s.id = id.Str
			return nil, nil
		}
		s.reason = "response_id_conflict"
	case !id.Exists() && !parseRawJSONView(data).Get("response").IsObject():
		s.reason = "invalid_terminal"
	case !openAIResponseIDPattern.MatchString(s.id):
		s.reason = s.missingIDReason(data, upstream)
	}
	if s.reason != "" {
		return nil, errSourcesResponseID
	}
	// An empty ID disables continuation on the client and in the gateway.
	fixed, err := sjson.SetBytes(data, "response.id", s.id)
	if err != nil {
		s.reason = "invalid_terminal"
		return nil, errSourcesResponseID
	}
	return fixed, nil
}

// Keep the gateway's 502 for existing reports. The transport status and the
// fixed reason are safe even when upstream body logging is disabled.
func (s *sourcesResponsesStreamID) recordFailure(c *gin.Context, account *Account, passthrough bool, requestID string, status int) {
	detail := fmt.Sprintf(`{"gateway_status":502,"upstream_http_status":%d,"reason":%q}`, status, s.reason)
	setOpsUpstreamError(c, http.StatusBadGateway, errSourcesResponseID.Error(), detail)
	appendOpsUpstreamError(c, OpsUpstreamErrorEvent{
		Platform: account.Platform, AccountID: account.ID, AccountName: account.Name,
		ProxyID: opsUpstreamProxyID(account), ProxyName: opsUpstreamProxyName(account),
		Passthrough: passthrough, UpstreamRequestID: requestID, UpstreamStatusCode: http.StatusBadGateway,
		Kind: sourcesInvalidResponseIDCode, Stage: "response_validation", Reason: s.reason,
		Message: errSourcesResponseID.Error(), Detail: detail,
	})
}

// The upstream has already finished. Do not generate a resumable id, forward
// the malformed success, or route this failure through account failover.
func (s *sourcesResponsesStreamID) writeFailure(c *gin.Context, data []byte, createdAt int64) {
	MarkResponseCommitted(c)
	stopOpenAIUnknownUpstreamSubmission(c, errSourcesResponseID)
	typ, wire := s.failure(data, createdAt)
	_, _ = fmt.Fprintf(c.Writer, "event: %s\ndata: %s\n\n", typ, wire)
	c.Writer.Flush()
}

func (s *sourcesResponsesStreamID) failure(data []byte, createdAt int64) (string, []byte) {
	// Codex retries response.failed even after tools may have executed.
	if s.mode == sourcesStatelessCodex {
		return "response.incomplete", fmt.Appendf(nil, `{"type":"response.incomplete","sequence_number":%d,"response":{"object":"response","created_at":%d,"status":"incomplete","output":[],"incomplete_details":{"reason":"%s"},"error":{"code":"%s","message":"Upstream response ID missing or inconsistent."}}}`,
			openAIResponsesFailedSequenceNumber(data), createdAt, sourcesInvalidResponseIDCode, sourcesInvalidResponseIDCode)
	}
	return "response.failed", fmt.Appendf(nil, `{"type":"response.failed","sequence_number":%d,"response":{"object":"response","created_at":%d,"status":"failed","output":[],"error":{"code":"%s","message":"Upstream response ID missing or inconsistent."}}}`,
		openAIResponsesFailedSequenceNumber(data), createdAt, sourcesInvalidResponseIDCode)
}
