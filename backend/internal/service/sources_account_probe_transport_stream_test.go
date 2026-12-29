//go:build unit

package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
)

func probeSSE(data string) string { return "data: " + data + "\n\n" }

func TestObserveOpenAIAccountCompletedText(t *testing.T) {
	final := probeSSE(`{"type":"response.completed","response":{"status":"completed","output":[{"type":"reasoning","summary":[{"text":"hidden"}]},{"type":"message","role":"assistant","content":[{"type":"output_text","text":"OK"}]}]}}`)
	keepalive := probeSSE(`{"type":"codex.client.keepalive"}`)
	comment := probeSSE(`{"type":"response.output_item.added","item":{"type":"message","role":"assistant","phase":"commentary"}}`) +
		probeSSE(`{"type":"response.output_text.delta","delta":"not the answer"}`) +
		probeSSE(`{"type":"response.output_item.added","item":{"type":"message","role":"assistant","phase":"final_answer"}}`)
	for _, tc := range []struct{ name, format, wire, answer string }{
		{"snapshot only", "responses", final, "OK"},
		{"client keepalive before response", "responses", keepalive + probeTextDelta + final, "OK"},
		{"client keepalive around output", "codex", keepalive + probeTextDelta + keepalive + final, "OK"},
		{"lifecycle metadata between delta and final", "responses",
			probeSSE(`{"type":"response.created","response":{"id":"r","status":"in_progress"}}`) +
				probeSSE(`{"type":"keepalive"}`) + probeTextDelta +
				probeSSE(`{"type":"response.metadata","response_id":"r","metadata":{"text":"not output"}}`) +
				probeSSE(`{"type":"codex.response.metadata","response_id":"r"}`) +
				probeSSE(`{"type":"response.output_text.done","text":"OK"}`) + final, "OK"},
		{"empty terminal after full text done", "responses", probeTextDelta +
			probeSSE(`{"type":"response.output_text.done","text":"OK"}`) +
			probeSSE(`{"type":"response.completed","response":{"status":"completed","output":[]}}`), "OK"},
		{"empty terminal after full assistant item", "codex",
			probeSSE(`{"type":"response.output_item.done","item":{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"OK"}]}}`) +
				probeSSE(`{"type":"response.completed","response":{"status":"completed","output":[],"output_text":"OK"}}`), "OK"},
		{"reasoning item then delta", "codex", probeSSE(`{"type":"response.output_item.done","item":{"type":"reasoning","summary":[{"text":"hidden"}]}}`) + probeTextDelta + probeResponseEnd, "OK"},
		{"event type only", "responses", "event: response.output_text.delta\ndata:{\"delta\":\"OK\"}\n\n" + probeResponseEnd, "OK"},
		{"codex commentary", "codex", comment + probeTextDelta + final, "OK"},
		{"repeated snapshots", "responses", probeTextDelta +
			probeSSE(`{"type":"response.output_text.done","text":"OK"}`) +
			probeSSE(`{"type":"response.content_part.done","part":{"type":"output_text","text":"OK"}}`) +
			probeSSE(`{"type":"response.output_item.done","item":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"OK"}]}}`) + final, "OK"},
		{"done alias", "codex", probeTextDelta + probeSSE(`{"type":"response.done"}`), "OK"},
		{"multiline", "responses", "\ufeff: pulse\r\n\r\nevent: response.output_text.delta\r\ndata:{\"type\":\"response.output_text.delta\",\r\ndata: \"delta\":\"\\n答\\t案 \"}\r\n\r\n" + probeResponseEnd, "\n答\t案 "},
		{"chat usage", "chat", probeChatDelta + probeChatStop + probeSSE(`{"choices":[],"usage":{"total_tokens":1}}`) + probeChatEnd, "OK"},
		{"chat typed reasoning", "chat", probeSSE(`{"choices":[{"delta":{"type":"reasoning","content":"hidden"}}]}`) + probeChatDelta + probeChatStop + probeChatEnd, "OK"},
		{"chat snapshot", "chat", probeSSE(`{"choices":[{"message":{"role":"assistant","content":"OK","reasoning_content":"hidden"},"finish_reason":"stop"}]}`) + probeChatEnd, "OK"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, a, up := newProbeScript(tc.format, tc.wire)
			obs := s.ObserveOpenAIAccount(t.Context(), a, "text", "question")
			require.Empty(t, obs.ErrorCode)
			require.Equal(t, tc.answer, obs.Output)
			require.NotNil(t, obs.FirstTokenMS)
			require.Equal(t, 1, up.count)
		})
	}
}

func TestObserveOpenAIAccountIncompleteAndUnsafe(t *testing.T) {
	for _, tc := range []struct{ name, format, wire, code string }{
		{"no terminal", "responses", probeTextDelta, "incomplete"},
		{"delta without done vs empty terminal", "responses", probeTextDelta +
			probeSSE(`{"type":"response.completed","response":{"status":"completed","output":[]}}`), "invalid_response"},
		{"late delta after done", "responses", probeSSE(`{"type":"response.output_text.done","text":"OK"}`) +
			probeTextDelta + probeResponseEnd, "invalid_response"},
		{"terminal summary conflict after done", "responses", probeSSE(`{"type":"response.output_text.done","text":"OK"}`) +
			probeSSE(`{"type":"response.completed","response":{"status":"completed","output":[],"output_text":"NO"}}`), "invalid_response"},
		{"partial terminal", "codex", probeTextDelta + strings.TrimSuffix(probeResponseEnd, "\n"), "incomplete"},
		{"done sentinel alone", "responses", probeTextDelta + probeChatEnd, "incomplete"},
		{"failed", "codex", probeTextDelta + probeSSE(`{"type":"response.failed","response":{"error":{"message":"private details"}}}`), "upstream_error"},
		{"stream error", "chat", probeChatDelta + probeSSE(`{"error":{"message":"private details"}}`), "upstream_error"},
		{"event error", "chat", probeChatDelta + "event: error\ndata: {}\n\n" + probeChatStop + probeChatEnd, "upstream_error"},
		{"truncated", "responses", probeTextDelta + probeSSE(`{"type":"response.completed","response":{"status":"incomplete"}}`), "incomplete"},
		{"length", "chat", probeChatDelta + probeSSE(`{"choices":[{"finish_reason":"length"}]}`) + probeChatEnd, "incomplete"},
		{"chat no stop", "chat", probeChatDelta + probeChatEnd, "incomplete"},
		{"chat no done", "chat", probeChatDelta + probeChatStop, "incomplete"},
		{"chat no text", "chat", probeSSE(`{"choices":[{"delta":{"reasoning_content":"hidden"}}]}`) + probeChatStop + probeChatEnd, "empty_output"},
		{"codex no text", "codex", probeSSE(`{"type":"response.reasoning_text.delta","delta":"hidden"}`) + probeResponseEnd, "empty_output"},
		{"whitespace", "responses", probeSSE(`{"type":"response.output_text.delta","delta":" \t "}`) + probeResponseEnd, "empty_output"},
		{"metadata different response", "responses", probeSSE(`{"type":"response.created","response":{"id":"a"}}`) +
			probeTextDelta + probeSSE(`{"type":"response.metadata","response_id":"b"}`) + probeResponseEnd, "invalid_response"},
		{"metadata error", "responses", probeTextDelta + probeSSE(`{"type":"response.metadata","error":{"code":"bad"}}`) +
			probeResponseEnd, "upstream_error"},
		{"metadata only", "responses", probeSSE(`{"type":"response.metadata","text":"ungraded"}`) + probeResponseEnd, "empty_output"},
		{"unrecognized output event", "responses", probeTextDelta + probeSSE(`{"type":"response.other","content":"ambiguous"}`) +
			probeResponseEnd, "invalid_response"},
		{"bad json", "responses", probeSSE("not-json") + probeTextDelta + probeResponseEnd, "invalid_response"},
		{"duplicate", "responses", probeSSE(`{"type":"response.output_text.delta","delta":"OK","delta":"NO"}`) + probeResponseEnd, "invalid_response"},
		{"id changed", "responses", probeSSE(`{"type":"response.output_text.delta","response_id":"a","delta":"OK"}`) + probeSSE(`{"type":"response.completed","response":{"id":"b"}}`), "invalid_response"},
		{"unclosed inline reasoning", "chat", probeSSE(`{"choices":[{"delta":{"content":"<think>internal"}}]}`) + probeChatStop + probeChatEnd, "unsafe_output"},
		{"hidden snapshot", "codex", probeSSE(`{"type":"response.completed","response":{"output":[{"type":"reasoning"}],"output_text":"hidden"}}`), "invalid_response"},
		{"conflict", "responses", probeTextDelta + probeSSE(`{"type":"response.completed","response":{"output_text":"NO"}}`), "invalid_response"},
		{"conflicting part", "responses", probeTextDelta + probeSSE(`{"type":"response.content_part.done","part":{"type":"output_text","text":"NO"}}`) + probeResponseEnd, "invalid_response"},
		{"role in delta", "responses", probeSSE(`{"type":"response.output_text.delta","role":"user","delta":"echo"}`) + probeResponseEnd, "invalid_response"},
		{"wrong role", "responses", probeSSE(`{"type":"response.completed","response":{"output":[{"type":"message","role":"user","content":[{"type":"output_text","text":"echo"}]}]}}`), "invalid_response"},
		{"unsupported tool", "codex", probeTextDelta + probeSSE(`{"type":"response.output_item.done","item":{"type":"function_call"}}`) + probeResponseEnd, "invalid_response"},
		{"chat tool", "chat", probeSSE(`{"choices":[{"delta":{"tool_calls":[{}],"content":"OK"}}]}`) + probeChatStop + probeChatEnd, "invalid_response"},
		{"audio", "chat", probeSSE(`{"choices":[{"delta":{"audio":{"data":"media"},"content":"OK"}}]}`) + probeChatStop + probeChatEnd, "invalid_response"},
		{"echoed credential", "responses", probeSSE(`{"type":"response.output_text.delta","delta":"fixture-key"}`) + probeResponseEnd, "unsafe_output"},
		{"control text", "codex", probeSSE(`{"type":"response.output_text.delta","delta":"a\u0000b"}`) + probeResponseEnd, "unsafe_output"},
		{"wire budget", "responses", ":" + strings.Repeat("x", probeMaxStreamBytes) + "\n\n" + probeTextDelta + probeResponseEnd, "response_too_large"},
		{"text budget", "responses", probeSSE(`{"type":"response.output_text.delta","delta":"`+strings.Repeat("字", probeMaxOutputRunes+1)+`"}`) + probeResponseEnd, "response_too_large"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, a, up := newProbeScript(tc.format, tc.wire)
			obs := s.ObserveOpenAIAccount(t.Context(), a, "text", "question")
			require.Equal(t, tc.code, obs.ErrorCode)
			require.Empty(t, obs.Output)
			require.Equal(t, 1, up.count)
			if tc.code == "empty_output" {
				require.Nil(t, obs.FirstTokenMS)
			}
		})
	}
}

type probeReadFailure func() error

func (f probeReadFailure) Read([]byte) (int, error) { return 0, f() }

func TestObserveOpenAIAccountReadFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, code := range []string{"timeout", "transport_error", "incomplete"} {
			s, a, up := newProbeScript("codex", "")
			up.handle = func(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
				fail := probeReadFailure(func() error {
					switch code {
					case "timeout":
						<-req.Context().Done()
						return req.Context().Err()
					case "incomplete":
						return io.ErrUnexpectedEOF
					default:
						return errors.New("private read failure")
					}
				})
				return &http.Response{StatusCode: 200, Body: io.NopCloser(io.MultiReader(strings.NewReader(probeTextDelta), fail))}, nil
			}
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			obs := s.ObserveOpenAIAccount(ctx, a, "text", "question")
			cancel()
			require.Equal(t, code, obs.ErrorCode)
			require.Empty(t, obs.Output)
			require.NotNil(t, obs.FirstTokenMS)
			require.Equal(t, 1, up.count)
			if code == "timeout" {
				require.Equal(t, int64(2000), obs.DurationMS)
			}
		}
	})
}

func TestProbeQueuedMarker(t *testing.T) {
	created := probeSSE(`{"type":"response.created","sequence_number":0,"response":{"id":"","object":"response","created_at":1,"model":"text","status":"queued","output":[]}}`)
	queued := strings.NewReplacer("response.created", "response.queued", "number\":0", "number\":1").Replace(created)
	marker := probeSSE(`{"type":"response.audio.delta","sequence_number":2,"delta":"AAAAAAAAAAAAAAAA"}`)
	stop := probeSSE(`{"type":"response.audio.done","sequence_number":3}`)
	start := probeSSE(`{"type":"response.created","sequence_number":0,"safety_buffering":true,"response":{"id":"r","status":"in_progress","text":{"format":{"type":"text"}},"tools":[],"output":[]}}`)
	delta := probeSSE(`{"type":"response.output_text.delta","delta":"42"}`)
	done := probeSSE(`{"type":"response.output_text.done","text":"42"}`)
	final := probeSSE(`{"type":"response.completed","response":{"id":"r","status":"completed","output":[{"type":"reasoning"},{"type":"message","status":"completed","phase":"final_answer","role":"assistant","content":[{"type":"output_text","text":"42"}]}]}}`)
	keepalive := probeSSE(`{"type":"codex.client.keepalive"}`)
	prefix := created + queued + marker
	prefixWithKeepalives := keepalive + created + keepalive + queued + keepalive + marker + keepalive
	full := prefix + start + delta + done + final
	repeat := created + queued + probeSSE(`{"type":"response.audio.done","sequence_number":2}`)
	lifecycle := prefix + start +
		probeSSE(`{"type":"response.in_progress","sequence_number":1,"response":{"id":"r","status":"in_progress","output":[]}}`) +
		probeSSE(`{"type":"response.output_item.added","sequence_number":2,"output_index":0,"item":{"type":"reasoning","id":"a"}}`) +
		probeSSE(`{"type":"response.output_item.done","sequence_number":3,"output_index":0,"item":{"type":"reasoning","id":"a"}}`) +
		probeSSE(`{"type":"response.output_item.added","sequence_number":4,"output_index":1,"item":{"type":"message","role":"assistant","phase":"final_answer","status":"in_progress","id":"b","content":[]}}`) +
		probeSSE(`{"type":"response.content_part.added","sequence_number":5,"output_index":1,"content_index":0,"item_id":"b","part":{"type":"output_text","text":""}}`) +
		probeSSE(`{"type":"response.output_text.delta","sequence_number":6,"output_index":1,"content_index":0,"item_id":"b","delta":"42"}`) +
		probeSSE(`{"type":"response.metadata","sequence_number":7,"response_id":"r","metadata":{}}`) +
		probeSSE(`{"type":"response.output_text.done","sequence_number":8,"output_index":1,"content_index":0,"item_id":"b","text":"42"}`) +
		probeSSE(`{"type":"response.content_part.done","sequence_number":9,"output_index":1,"content_index":0,"item_id":"b","part":{"type":"output_text","text":"42"}}`) +
		probeSSE(`{"type":"response.output_item.done","sequence_number":10,"output_index":1,"item":{"type":"message","id":"b","role":"assistant","phase":"final_answer","status":"completed","content":[{"type":"output_text","text":"42"}]}}`) + final

	for _, tc := range []struct{ name, wire, status string }{
		{"lifecycle", lifecycle, "passed"},
		{"client keepalive during queue", prefixWithKeepalives + start + delta + done + final, "passed"},
		{"client keepalive with terminal id conflict", prefixWithKeepalives + start + delta + done + strings.Replace(final, `"r"`, `"s"`, 1), "error"},
		{"done before second queue", repeat + lifecycle, "passed"},
		{"done without silence", repeat + start + delta + done + final, "passed"},
		{"late audio after queue", prefix + start + delta + marker + final, "error"},
		{"audio after start", prefix + start + strings.Replace(marker, "AAAA", "AQAA", 1) + final, "error"},
		{"done extra field", strings.Replace(repeat, `"sequence_number":2`, `"sequence_number":2,"x":null`, 1) + full, "error"},
		{"previous id", start + full, "error"},
		{"queued id", strings.Replace(full, `"id":""`, `"id":"x"`, 1), "error"},
		{"queued content", strings.Replace(full, `"output":[]`, `"output":[],"text":"42"`, 1), "error"},
		{"missing queued", created + marker + start + final, "error"},
		{"bad sequence", strings.Replace(full, `"sequence_number":2`, `"sequence_number":4`, 1), "error"},
		{"bad reset", prefix + strings.Replace(start, "number\":0", "number\":3", 1) + final, "error"},
		{"short silence", strings.Replace(full, "AAAAAAAA", "AAAA", 1), "error"},
		{"done payload", prefix + strings.Replace(stop, `"sequence_number"`, `"payload":null,"sequence_number"`, 1) + start + final, "error"},
		{"late stop", prefix + start + delta + stop + final, "error"},
		{"no terminal id", prefix + start + delta + strings.Replace(final, `"id":"r",`, "", 1), "error"},
		{"summary alone", prefix + start + delta + done + probeSSE(`{"type":"response.completed","response":{"id":"r","status":"completed","output_text":"42"}}`), "error"},
		{"empty snapshot", prefix + start + delta + done + probeSSE(`{"type":"response.completed","response":{"id":"r","status":"completed","output":[]}}`), "error"},
		{"metadata conflict", prefix + start + probeSSE(`{"type":"response.metadata","response_id":"x"}`) + final, "error"},
		{"unknown", prefix + probeSSE(`{"type":"other"}`) + start + final, "error"},
		{"full", full, "passed"},
		{"terminal only", prefix + start + final, "passed"},
		{"repeat", prefix + stop + full, "passed"},
		{"incorrect", strings.ReplaceAll(full, "42", "43"), "incorrect"},
		{"missing terminal", prefix + start + delta + done, "unknown"},
		{"delta only", prefix + start + delta + probeResponseEnd, "error"},
		{"missing start", prefix + final, "error"},
		{"id switch", prefix + start + strings.Replace(final, `"r"`, `"s"`, 1), "error"},
		{"wrong delta", prefix + start + strings.Replace(delta, "42", "43", 1) + final, "error"},
		{"wrong done", prefix + start + delta + strings.Replace(done, "42", "43", 1) + final, "error"},
		{"audio", strings.Replace(full, "AAAA", "AQAA", 1), "error"},
		{"extra", strings.Replace(full, `"delta":`, `"x":null,"delta":`, 1), "error"},
		{"duplicate", strings.Replace(full, `"delta":`, `"delta":"AAAAAAAAAAAAAAAA","delta":`, 1), "error"},
		{"late", start + delta + marker + final, "error"},
		{"failure", prefix + start + probeSSE(`{"type":"response.failed"}`) + final, "error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, a, up := newProbeScript("responses", tc.wire)
			obs := s.ObserveOpenAIAccount(t.Context(), a, "text", "synthetic prompt")
			r := &ProbeRun{Question: ProbeQuestion{Answer: "42"}}
			gradeProbe(r, obs)
			require.Equal(t, tc.status, r.Status, r.ErrorCode)
			require.Equal(t, 1, up.count)
		})
	}
	synctest.Test(t, func(t *testing.T) {
		s := probeTextStream{started: time.Now()}
		for _, frame := range []string{keepalive, created, keepalive, queued, keepalive, marker, keepalive, start, delta, done, final} {
			time.Sleep(time.Second)
			_, code := s.consume(openAICompatSSEFrame{Data: strings.TrimPrefix(frame, "data: ")})
			require.Empty(t, code)
		}
		require.NotNil(t, s.first)
		require.Equal(t, int64(9000), *s.first)
	})
}
