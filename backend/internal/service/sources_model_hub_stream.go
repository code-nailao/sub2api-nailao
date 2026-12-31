package service

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/pkg/requestmodel"
	hub "sources.local/modelhub"
)

// hubChatStream keeps only evidence, never the conversation. A downstream
// disconnect disables writes but leaves the separately timed upstream read
// intact. The caller owns the HTTP request context and closes the body.
type hubChatStream struct {
	task     *HubTask
	dst      io.Writer
	receipt  HubReceipt
	snapshot string
	finished bool
	metered  bool
	total    json.Number
}

func hubStream(ctx context.Context, t *HubTask, resp *http.Response, dst io.Writer) (HubReceipt, error) {
	s := hubChatStream{task: t, dst: dst}
	if w, ok := dst.(http.ResponseWriter); ok {
		h := w.Header()
		h.Del("Content-Length")
		h.Set("Content-Type", "text/event-stream; charset=utf-8")
		h.Set("Cache-Control", "no-store")
		h.Set("X-Accel-Buffering", "no")
		h.Set("X-Should-Retry", "false")
	}
	if t != nil && t.Stream && t.ID != "" && t.Path == "/chat/completions" && t.Capability == hub.Text &&
		resp != nil && resp.StatusCode == http.StatusOK && resp.Body != nil && s.read(ctx, resp) {
		s.write("data: [DONE]\n\n")
		s.receipt.Model, s.receipt.Status = t.Model, "completed"
		return s.receipt, nil
	}
	s.write("data: {\"error\":{\"type\":\"upstream_error\",\"message\":\"Incomplete model stream\"}}\n\n")
	// Never settle a truncated stream, even if a prior event contained cost.
	return HubReceipt{ID: s.receipt.ID}, errHubReceipt
}

func (s *hubChatStream) write(frame string) {
	if s.dst == nil {
		return
	}
	n, err := io.WriteString(s.dst, frame)
	if err != nil || n != len(frame) {
		s.dst = nil
		return
	}
	switch f := s.dst.(type) {
	case interface{ FlushError() error }:
		if f.FlushError() != nil {
			s.dst = nil
		}
	case http.Flusher:
		f.Flush()
	}
}

func (s *hubChatStream) read(ctx context.Context, resp *http.Response) bool {
	media, params, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil || len(resp.Header.Values("Content-Type")) != 1 || media != "text/event-stream" ||
		(params["charset"] != "" && !strings.EqualFold(params["charset"], "utf-8")) {
		return false
	}
	if r, err := hub.ParseUsage(resp.Header, nil); err == nil && (s.task.UpstreamID == "" || s.task.UpstreamID == r.ID) {
		s.receipt.ID = r.ID
	}

	// Text only. Bound both an individual line and the aggregate multiline
	// event. EOF is never an implicit empty line, including after [DONE].
	const maxEvent = 1 << 20
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 4096), maxEvent)
	scanner.Split(newBoundedSSESplit(nil, maxEvent, scanSSELinesPreservingEndings))
	var parser openAICompatSSEFrameParser
	var comment bool
	for ctx.Err() == nil && scanner.Scan() {
		raw := trimSSELineEnding(scanner.Bytes())
		if ctx.Err() != nil || !utf8.Valid(raw) {
			return false
		}
		line := string(raw)
		switch {
		case strings.HasPrefix(line, ":"):
			comment = true
		case strings.HasPrefix(line, "event:"):
			if parser.eventType != "" || strings.TrimSpace(line[len("event:"):]) != "message" {
				return false
			}
		case line == "":
			if parser.eventType != "" && len(parser.dataLines) == 0 {
				return false
			}
		case strings.HasPrefix(line, "data:"), strings.HasPrefix(line, "id:"), strings.HasPrefix(line, "retry:"):
		default:
			return false
		}
		frame, ok := parser.AddLine(line)
		if line != "" {
			continue
		}
		if comment && !ok {
			s.write(": keep-alive\n\n")
		}
		comment = false
		if !ok {
			continue
		}
		if strings.TrimSpace(frame.Data) == "[DONE]" {
			return s.finished && s.snapshot != "" && hub.ValidID(s.receipt.ID)
		}
		if !s.chunk(resp.Header, frame.Data) {
			return false
		}
	}
	return false
}

func (s *hubChatStream) chunk(header http.Header, data string) bool {
	raw := []byte(data)
	var fields map[string]any
	dec := json.NewDecoder(strings.NewReader(data))
	dec.UseNumber()
	if _, duplicate := requestmodel.ConflictingField("", raw); duplicate || !json.Valid(raw) || dec.Decode(&fields) != nil || fields == nil {
		s.receipt.ID = ""
		return false
	}
	// A usage-only event may omit its ID. An explicit ID must agree with
	// all prior frames, the header and any existing task binding.
	if _, present := fields["id"]; !present && s.receipt.ID != "" {
		fields["id"] = s.receipt.ID
	}
	r, err := hub.ParseUsage(header, fields)
	if err != nil || s.receipt.ID != "" && s.receipt.ID != r.ID || s.task.UpstreamID != "" && s.task.UpstreamID != r.ID {
		s.receipt.ID = ""
		return false
	}
	s.receipt.ID = r.ID
	if value, present := fields["model"]; present {
		actual, _ := value.(string)
		if !hub.MatchModel(s.task.Model, actual) || s.snapshot != "" && s.snapshot != actual {
			s.receipt.ID = ""
			return false
		}
		s.snapshot = actual
	}
	if fields["error"] != nil || fields["type"] != nil && fields["type"] != "chat.completion.chunk" ||
		fields["status"] != nil && fields["status"] != "completed" ||
		fields["object"] != nil && fields["object"] != "chat.completion.chunk" {
		return false
	}
	choices, ok := fields["choices"].([]any)
	if !ok && fields["choices"] != nil || len(choices) > 1 {
		return false
	}
	if len(choices) == 1 {
		choice, _ := choices[0].(map[string]any)
		if s.finished || choice == nil || !s.choice(choice) {
			return false
		}
	} else if !s.finished || fields["usage"] == nil {
		return false
	} else {
		choices = []any{}
	}
	// Only publish normalized text fields and token counts. No raw
	// generation IDs, provider metadata, signed reasoning or component costs.
	out := map[string]any{"id": s.task.ID, "model": s.task.Model, "object": "chat.completion.chunk", "choices": choices}
	if v, ok := fields["created"].(json.Number); ok {
		if n, err := v.Int64(); err == nil && n >= 0 {
			out["created"] = n
		}
	}
	if usage, ok := fields["usage"].(map[string]any); ok {
		total, _ := usage["total_tokens"].(json.Number)
		if !s.finished || s.metered && (s.receipt.Cost != r.Cost || s.receipt.InputTokens != r.InputTokens ||
			s.receipt.OutputTokens != r.OutputTokens || s.total != total) {
			s.receipt.ID = ""
			return false
		}
		s.metered, s.total = true, total
		s.receipt.Cost, s.receipt.InputTokens, s.receipt.OutputTokens = r.Cost, r.InputTokens, r.OutputTokens
		counts := make(map[string]any)
		for _, k := range []string{"prompt_tokens", "completion_tokens", "total_tokens", "input_tokens", "output_tokens"} {
			if usage[k] != nil {
				counts[k] = usage[k]
			}
		}
		out["usage"] = counts
	}
	if s.dst == nil {
		return true
	}
	b, err := json.Marshal(out)
	if err != nil {
		return false
	}
	s.write("data: " + string(b) + "\n\n")
	return true
}

func (s *hubChatStream) choice(choice map[string]any) bool {
	delta, ok := choice["delta"].(map[string]any)
	if !ok && choice["delta"] != nil || choice["index"] != nil && choice["index"] != json.Number("0") ||
		choice["message"] != nil || delta["tool_calls"] != nil || delta["audio"] != nil || delta["images"] != nil ||
		choice["error"] != nil || delta["error"] != nil || delta["role"] != nil && delta["role"] != "assistant" {
		return false
	}
	switch choice["finish_reason"] {
	case nil:
		if delta == nil {
			return false
		}
	case "stop", "length":
		s.finished = true
	default:
		return false
	}
	public := make(map[string]any)
	for _, key := range []string{"role", "content", "refusal", "reasoning", "reasoning_content"} {
		if v, present := delta[key]; present {
			if _, ok := v.(string); !ok && v != nil {
				return false
			}
			public[key] = v
		}
	}
	finish := choice["finish_reason"]
	clear(choice)
	choice["index"], choice["delta"], choice["finish_reason"] = 0, public, finish
	return true
}
