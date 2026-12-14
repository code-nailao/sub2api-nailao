package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

const sourcesInvalidResponseIDCode = "invalid_upstream_response_id"

var errSourcesResponseID = errors.New("upstream response failed: missing or inconsistent response.id")

type sourcesStatelessCodexKey struct{}

// Decide from the client request, before account policies can force store=false.
// A previous_response_id (including a prewarm) identifies the *input* only.
func sourcesStatelessCodexRequest(c *gin.Context, body []byte) (gjson.Result, bool) {
	if c == nil || c.Request == nil || !openai.IsCodexOfficialClientRequestStrict(c.GetHeader("User-Agent")) {
		return gjson.Result{}, false
	}
	req := parseRawJSONView(body)
	return req, req.Get("store").Type == gjson.False && !req.Get("background").Bool() && !req.Get("conversation").Exists()
}

func sourcesStatelessCodex(c *gin.Context, body []byte) bool {
	req, ok := sourcesStatelessCodexRequest(c, body)
	return ok && req.Get("generate").Type != gjson.False
}

func withSourcesStatelessCodex(ctx context.Context, c *gin.Context, body []byte) context.Context {
	if sourcesStatelessCodex(c, body) {
		return context.WithValue(ctx, sourcesStatelessCodexKey{}, true)
	}
	return ctx
}

func newSourcesResponsesStreamID(ctx context.Context) sourcesResponsesStreamID {
	enabled, _ := ctx.Value(sourcesStatelessCodexKey{}).(bool)
	return sourcesResponsesStreamID{statelessCodex: enabled && !openAICachePrewarm(ctx)}
}

// One tracker per forwarding attempt or WebSocket turn. The top-level event id and the ids of output
// items are not response ids, even when their spelling happens to look right.
type sourcesResponsesStreamID struct {
	id             string
	conflict       bool
	header         string
	statelessCodex bool
	done           []sourcesCodexOutput
}

// Retain only the identity of completed items, never their text or arguments.
type sourcesCodexOutput struct {
	kind, id, callID, name, namespace string
	inputDigest                       [sha256.Size]byte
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
		return key, item.Get("role").Str == "assistant" && openAIResponsesMessageItemHasVisibleText(item)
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
		key.inputDigest = sha256.Sum256([]byte(input))
		return key, true
	}
	return key, false
}

// Codex consumes output_item.done during streaming. A terminal alone, an
// unfinished tool call or a usage-only event cannot establish delivery.
func (s *sourcesResponsesStreamID) canFinishWithoutID(data []byte) bool {
	if !s.statelessCodex || s.id != "" || len(s.done) == 0 {
		return false
	}
	r := parseRawJSONView(data).Get("response")
	usage := r.Get("usage.output_tokens")
	output := r.Get("output")
	if !output.IsArray() || r.Get("status").Str != "completed" || openAIResponsesCompletedHasError(data) ||
		r.Get("incomplete_details").Type != gjson.Null || usage.Type != gjson.Number || usage.Int() <= 0 {
		return false
	}
	n := 0
	for _, item := range output.Array() {
		if item.Get("type").Str == "reasoning" {
			continue
		}
		key, ok := sourcesCodexCompletedOutput(item)
		if !ok || n >= len(s.done) || key != s.done[n] {
			return false
		}
		n++
	}
	return n == len(s.done)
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

func (s *sourcesResponsesStreamID) observe(eventType string, data []byte) {
	switch eventType {
	case "response.output_item.done":
		if !s.statelessCodex || s.id != "" {
			return
		}
		item := parseRawJSONView(data).Get("item")
		if item.Get("type").Str != "reasoning" {
			key, ok := sourcesCodexCompletedOutput(item)
			if !ok || !gjson.ValidBytes(data) {
				key = sourcesCodexOutput{}
			}
			key.id, key.callID, key.kind = strings.Clone(key.id), strings.Clone(key.callID), strings.Clone(key.kind)
			key.name, key.namespace = strings.Clone(key.name), strings.Clone(key.namespace)
			s.done = append(s.done, key)
		}
	case "response.created", "response.queued", "response.in_progress":
		id := gjson.GetBytes(data, "response.id")
		if !gjson.ValidBytes(data) || (id.Type != gjson.String && id.Type != gjson.Null) {
			s.conflict = s.conflict || s.statelessCodex
			return
		}
		if strings.TrimSpace(id.Str) == "" {
			return
		}
		if s.id != "" && id.Str != s.id {
			s.conflict = true
		} else if s.id == "" {
			s.id = id.Str
		}
	}
}

// complete returns replacement bytes only when the wire needs repair. Preserve
// opaque upstream ids already present, but only copy canonical response ids.
func (s *sourcesResponsesStreamID) complete(data []byte) ([]byte, error) {
	if s.conflict || !gjson.ValidBytes(data) {
		return nil, errSourcesResponseID
	}
	// Read the scalar directly; response.output may contain large image payloads.
	id := gjson.GetBytes(data, "response.id")
	if id.Type == gjson.String && strings.TrimSpace(id.Str) != "" {
		if (s.id != "" && id.Str != s.id) || IsOpenAIPreviousResponseIDLikelyMessageID(id.Str) {
			return nil, errSourcesResponseID
		}
		s.id = id.Str
		return nil, nil
	}
	// Codex requires a string on ResponseCompleted. An empty string explicitly
	// disables incremental continuation (codex-rs client.rs: NoPreviousResponseId).
	// Keep the internal ID empty too, so no account or connection is bound.
	if (id.Type != gjson.String && id.Type != gjson.Null) ||
		(!openAIResponseIDPattern.MatchString(s.id) && !s.canFinishWithoutID(data)) ||
		(!id.Exists() && !gjson.GetBytes(data, "response").IsObject()) {
		return nil, errSourcesResponseID
	}
	fixed, err := sjson.SetBytes(data, "response.id", s.id)
	if err != nil {
		return nil, errSourcesResponseID
	}
	return fixed, nil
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
	if s.statelessCodex {
		return "response.incomplete", fmt.Appendf(nil, `{"type":"response.incomplete","sequence_number":%d,"response":{"object":"response","created_at":%d,"status":"incomplete","output":[],"incomplete_details":{"reason":"%s"},"error":{"code":"%s","message":"Upstream response ID missing or inconsistent."}}}`,
			openAIResponsesFailedSequenceNumber(data), createdAt, sourcesInvalidResponseIDCode, sourcesInvalidResponseIDCode)
	}
	return "response.failed", fmt.Appendf(nil, `{"type":"response.failed","sequence_number":%d,"response":{"object":"response","created_at":%d,"status":"failed","output":[],"error":{"code":"%s","message":"Upstream response ID missing or inconsistent."}}}`,
		openAIResponsesFailedSequenceNumber(data), createdAt, sourcesInvalidResponseIDCode)
}
