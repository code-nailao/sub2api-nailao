//go:build unit

package service

import (
	"context"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
)

func TestProbeRelayControlsAndAnswerBoundaries(t *testing.T) {
	created := func(id string) string {
		return probeSSE(`{"type":"response.created","response":{"id":"` + id + `","status":"in_progress","output":[]}}`)
	}
	delta := func(text string) string {
		return probeSSE(`{"type":"response.output_text.delta","delta":"` + text + `"}`)
	}
	final := probeSSE(`{"type":"response.completed","response":{"id":"b","status":"completed","output_text":"42"}}`)
	prelude := created("a") + probeSSE(`{"type":"response.in_progress","response":{"id":"a","status":"in_progress","output":[]}}`) +
		probeSSE(`{"type":"response.output_item.added","item":{"type":"message","status":"in_progress","role":"assistant","content":[]}}`) +
		probeSSE(`{"type":"response.content_part.added","part":{"type":"output_text","text":""}}`) + delta(" ")
	next := created("b") + delta("42") + final
	timing := probeSSE(`{"type":"responsesapi.websocket_timing","duration_ms":9}`)
	heartbeat := probeSSE(`{"type":"codex.client.keepalive"}`)
	failed := "event: response.failed\ndata: {\"response\":{\"status\":\"failed\",\"error\":{\"message\":\"not for disclosure\"}}}\n\n"
	for _, c := range []struct{ name, wire, status, err string }{
		{"client heartbeat before response", heartbeat + next, "passed", ""},
		{"client heartbeat between deltas", created("b") + delta("4") + "event: codex.client.keepalive\n" + heartbeat + delta("2") + final, "passed", ""},
		{"client heartbeat is not completion", delta("42") + heartbeat, "unknown", "incomplete"},
		{"client heartbeat preserves identity", created("a") + heartbeat + next, "error", "response_id_conflict"},
		{"client heartbeat cannot carry text", probeSSE(`{"type":"codex.client.keepalive","delta":"42"}`) + next, "error", "unexpected_payload"},
		{"client heartbeat cannot carry identity", probeSSE(`{"type":"codex.client.keepalive","response_id":"a"}`) + next, "error", "unexpected_payload"},
		{"client heartbeat cannot hide error", probeSSE(`{"type":"codex.client.keepalive","error":{}}`) + next, "error", "upstream_error"},
		{"client heartbeat requires explicit type", "event: codex.client.keepalive\n" + probeSSE(`{}`) + next, "error", "unexpected_payload"},
		{"client heartbeat type mismatch", "event: response.created\n" + heartbeat + next, "error", "event_type_conflict"},
		{"unknown client event", probeSSE(`{"type":"codex.client.other"}`) + next, "error", "unsupported_event"},
		{"empty marker before output", probeSSE(`{"type":"response.audio.done","sequence_number":3}`) + next, "passed", ""},
		{"timing after answer", created("b") + delta("42") + timing + final, "passed", ""},
		{"preface with blank then distinct real stream", delta("") + prelude + next, "passed", ""},
		{"BOM frame and leading zero width padding", "\ufeff" + created("b") + "\u200bdata: \ufeff{\"type\":\"response.output_text.delta\",\"delta\":\"\\u200b42\\ufeff\"}\n\n" + final, "passed", ""},
		{"padding fails without answer", delta(" ") + failed, "error", "response_failed"},
		{"summary padding allowed", delta(" 42 ") + probeSSE(`{"type":"response.output_text.done","text":"42"}`) + final, "passed", ""},
		{"internal characters are not stripped", delta(`4\u200B2`) + probeResponseEnd, "incorrect", ""},
		{"no unit stripping", delta("42 units") + probeResponseEnd, "incorrect", ""},
		{"actual audio rejected", probeSSE(`{"type":"response.audio.done","audio":"not a marker"}`) + next, "error", "unexpected_payload"},
		{"timing cannot carry answer", probeSSE(`{"type":"responsesapi.websocket_timing","delta":"42"}`) + next, "error", "unexpected_payload"},
		{"timing cannot hide failure", probeSSE(`{"type":"responsesapi.websocket_timing","error":{}}`) + next, "error", "upstream_error"},
		{"wrong ID after output", created("a") + delta("42") + next, "error", "response_id_conflict"},
		{"wrong ID without padding", created("a") + next, "error", "response_id_conflict"},
		{"multiple resets", prelude + created("c") + delta(" ") + next, "error", "response_id_conflict"},
		{"physical blank required", strings.TrimSuffix(final, "\n") + "\u200b\n" + failed, "error", "invalid_sse"},
		{"pre-creation padding is not a prelude", delta(" ") + created("a") + next, "error", "response_id_conflict"},
		{"padding followed by pure transport signals", prelude + timing + probeSSE(`{"type":"ping"}`) + next, "passed", ""},
		{"final whitespace cannot be replaced", probeSSE(`{"type":"response.output_text.done","text":" "}`) + delta("42") + final, "error", "output_conflict"},
		{"empty done cannot be replaced", probeSSE(`{"type":"response.output_text.done","text":""}`) + final, "error", "output_conflict"},
		{"explicit item truncation", delta("42") + probeSSE(`{"type":"response.output_item.done","item":{"type":"message","status":"incomplete"}}`) + final, "error", "upstream_incomplete"},
		{"cancelled response", delta("42") + probeSSE(`{"type":"response.done","status":"cancelled"}`), "error", "response_failed"},
		{"ambiguous terminal status", delta("42") + probeSSE(`{"type":"response.done","status":"in_progress"}`), "error", "terminal_status_conflict"},
		{"wrong ID on terminal", prelude + final, "error", "response_id_conflict"},
		{"wrong ID on metadata", created("b") + delta("42") + probeSSE(`{"type":"responsesapi.websocket_timing","response_id":"a"}`) + final, "error", "response_id_conflict"},
		{"wrong ID following non-blank prelude", prelude + delta("4") + next, "error", "response_id_conflict"},
		{"reasoning is not placeholder", created("a") + probeSSE(`{"type":"response.output_item.added","item":{"type":"reasoning"}}`) + delta(" ") + next, "error", "response_id_conflict"},
		{"empty placeholder never terminal", prelude + timing, "unknown", "incomplete"},
		{"wrong snapshot", delta("41") + final, "error", "output_conflict"},
		{"unknown control names never persisted", probeSSE(`{"type":"do_not_persist"}`) + final, "error", "unsupported_event"},
		{"rejected invalid event JSON", probeSSE("not-json") + final, "error", "invalid_event_json"},
		{"partial stream not graded", delta("42"), "unknown", "incomplete"},
		{"explicit incomplete", delta("42") + probeSSE(`{"type":"response.incomplete"}`), "error", "upstream_incomplete"},
		{"whitespace only is not a wrong answer", delta(`\u200b \ufeff`) + probeResponseEnd, "error", "empty_output"},
		{"explicit failure not graded", delta("42") + failed, "error", "response_failed"},
		{"ambiguous stream remains pending", delta("42") + strings.TrimSuffix(final, "\n"), "unknown", "incomplete"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, a, up := newProbeScript("responses", c.wire)
			obs := s.ObserveOpenAIAccount(t.Context(), a, "text", "synthetic prompt")
			r := &ProbeRun{Question: ProbeQuestion{Answer: "42"}}
			gradeProbe(r, obs)
			require.Equal(t, c.status, r.Status)
			require.Equal(t, c.err, r.ErrorCode)
			require.Equal(t, 1, up.count)
			if r.Status == "passed" {
				require.Equal(t, "42", r.Output)
				require.NotNil(t, r.FirstTokenMS)
			}
			if c.err != "" {
				require.Empty(t, r.Output)
				hold := &ProbePlan{Isolated: true, Enabled: true, GuardEnabled: true, CorrectStreak: 2, streakModel: obs.Model}
				updateProbeGuard(hold, r)
				require.True(t, hold.Isolated)
				require.Empty(t, r.GuardAction)
				require.Zero(t, hold.CorrectStreak)
			}
		})
	}
}

func TestProbeGatewayStatusPrelude(t *testing.T) {
	const kind = "gateway.status.delta"
	const payload = `{"type":"gateway.status.delta","delta":"waiting","metadata":{"gateway_status":"waiting"}}`
	status := "event: " + kind + "\n" + probeSSE(payload)
	start := probeSSE(`{"type":"response.created","response":{"id":"r","status":"in_progress","output":[]}}`)
	answer := probeSSE(`{"type":"response.output_text.delta","delta":"42"}`)
	end := probeSSE(`{"type":"response.completed","response":{"id":"r","status":"completed","output_text":"42"}}`)
	for _, format := range []string{"responses", "codex"} {
		t.Run(format, func(t *testing.T) {
			s, a, up := newProbeScript(format, status+probeSSE(`{"type":"codex.rate_limits"}`)+start+answer+end)
			obs := s.ObserveOpenAIAccount(t.Context(), a, "text", "question")
			require.Empty(t, obs.ErrorCode)
			require.Equal(t, "42", obs.Output)
			require.NotNil(t, obs.FirstTokenMS)
			require.Equal(t, 1, up.count)
		})
	}
	for _, tc := range []struct{ name, wire, code string }{
		{"no completion", status, "incomplete"},
		{"failed", status + probeSSE(`{"type":"response.failed"}`), "response_failed"},
		{"conflicting identity", status + start + strings.Replace(end, `"r"`, `"other"`, 1), "response_id_conflict"},
		{"late status", start + status + answer + end, "unexpected_payload"},
		{"missing type", "event: " + kind + "\n" + probeSSE(`{"delta":"wait","metadata":{"gateway_status":"wait"}}`), "unexpected_payload"},
		{"missing metadata", probeSSE(`{"type":"gateway.status.delta","delta":"42"}`), "unexpected_payload"},
		{"non-text delta", strings.Replace(status, `"waiting"`, "42", 1), "unexpected_payload"},
		{"empty status", strings.Replace(status, `"gateway_status":"waiting"`, `"gateway_status":" "`, 1), "unexpected_payload"},
		{"extra output", strings.Replace(status, `"delta"`, `"output_text":"42","delta"`, 1), "unexpected_payload"},
		{"extra metadata", strings.Replace(status, `"gateway_status"`, `"item":{},"gateway_status"`, 1), "unexpected_payload"},
		{"explicit error", strings.Replace(status, `"delta"`, `"error":{},"delta"`, 1), "upstream_error"},
		{"conflicting type", "event: response.created\n" + probeSSE(payload), "event_type_conflict"},
		{"other status", strings.ReplaceAll(status, kind, "gateway.status.other"), "unsupported_event"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, a, up := newProbeScript("responses", tc.wire)
			obs := s.ObserveOpenAIAccount(t.Context(), a, "text", "question")
			r := &ProbeRun{Question: ProbeQuestion{Answer: "42"}}
			gradeProbe(r, obs)
			require.Equal(t, tc.code, r.ErrorCode)
			require.Empty(t, r.Output)
			require.Nil(t, obs.FirstTokenMS)
			require.Equal(t, 1, up.count)
			if tc.code == "incomplete" {
				require.Equal(t, "unknown", r.Status)
			} else {
				require.Equal(t, "error", r.Status)
			}
		})
	}
}

func TestProbeGradeExplicitAndUnknownErrors(t *testing.T) {
	for _, code := range []string{"upstream_403", "upstream_408", "upstream_429", "upstream_500", "upstream_502", "upstream_503", "upstream_504", "invalid_response", "upstream_error", "response_too_large", "empty_output", "unsafe_output", "invalid_configuration", "transport_error", "canceled", "timeout", "interrupted", "incomplete"} {
		r := &ProbeRun{Question: ProbeQuestion{Answer: "42"}}
		gradeProbe(r, AccountProbeObservation{Output: "42", ErrorCode: code})
		want := "error"
		switch code {
		case "canceled", "transport_error", "incomplete", "interrupted":
			want = "unknown"
		}
		require.Equal(t, want, r.Status, code)
		require.Equal(t, code, r.ErrorCode)
		require.Empty(t, r.Output)
		p := &ProbePlan{WrongStreak: 1, GuardEnabled: true, Enabled: true}
		updateProbeGuard(p, r)
		if code == "timeout" || code == "upstream_408" || code == "upstream_504" {
			require.True(t, p.Isolated)
			require.Equal(t, 2, p.WrongStreak)
			require.Equal(t, "isolated", r.GuardAction)
			continue
		}
		require.False(t, p.Isolated)
		require.Zero(t, p.WrongStreak)
		require.Empty(t, r.GuardAction)
	}
}

func TestProbeDispatchClassification(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	s, a, up := newProbeScript("responses", "")
	obs := s.ObserveOpenAIAccount(ctx, a, "text", "fixture")
	var run ProbeRun
	gradeProbe(&run, obs)
	require.Equal(t, 0, up.count)
	require.Equal(t, "not_sent", run.ErrorCode)
	require.Equal(t, "error", run.Status)
	for _, httpStatus := range []int{http.StatusRequestTimeout, http.StatusServiceUnavailable} {
		ctx, cancel := context.WithCancel(t.Context())
		s, a, up := newProbeScript("responses", "")
		up.handle = func(*http.Request, string, int64, int) (*http.Response, error) {
			cancel()
			return &http.Response{StatusCode: httpStatus, Body: http.NoBody}, nil
		}
		obs := s.ObserveOpenAIAccount(ctx, a, "text", "fixture")
		cancel()
		gradeProbe(&run, obs)
		require.Equal(t, "upstream_"+strconv.Itoa(httpStatus), run.ErrorCode)
		require.Equal(t, "error", run.Status)
		require.Equal(t, 1, up.count)
	}
}

func TestProbeTimeoutBudgetAndCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, a, up := newProbeScript("responses", "")
		up.handle = func(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
			<-req.Context().Done()
			return nil, req.Context().Err()
		}
		var run ProbeRun
		gradeProbe(&run, s.ObserveOpenAIAccount(t.Context(), a, "text", "fixture"))
		require.Equal(t, "error", run.Status)
		require.Equal(t, "timeout", run.ErrorCode)
		require.EqualValues(t, 90000, *run.DurationMS)
		require.Equal(t, 1, up.count)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		require.Equal(t, "canceled", probeTransportError(ctx, context.DeadlineExceeded, "transport_error"))
	})
}

func TestProbeSlowResponseBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, a, up := newProbeScript("responses", "")
		up.handle = func(*http.Request, string, int64, int) (*http.Response, error) {
			time.Sleep(70 * time.Second)
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(probeTextDelta + probeResponseEnd))}, nil
		}
		obs := s.ObserveOpenAIAccount(t.Context(), a, "text", "fixture")
		require.Equal(t, "OK", obs.Output)
		require.Equal(t, 1, up.count)
		require.Less(t, probeTransportTimeout+10*time.Second, 2*time.Minute)
	})
}

func TestProbeSeparatePaddingMessage(t *testing.T) {
	start := probeSSE(`{"type":"response.created","response":{"id":"r","status":"in_progress","output":[]}}`)
	padStart := probeSSE(`{"type":"response.output_item.added","output_index":0,"item":{"type":"message","id":"pad","role":"assistant","status":"in_progress","content":[]}}`)
	padItem := `{"type":"message","id":"pad","role":"assistant","status":"completed","content":[{"type":"output_text","text":" "}]}`
	padding := padStart +
		probeSSE(`{"type":"response.content_part.added","output_index":0,"item_id":"pad","content_index":0,"part":{"type":"output_text","text":""}}`) +
		probeSSE(`{"type":"response.output_text.delta","output_index":0,"item_id":"pad","content_index":0,"delta":" "}`) +
		probeSSE(`{"type":"response.output_text.done","output_index":0,"item_id":"pad","content_index":0,"text":" "}`) +
		probeSSE(`{"type":"response.content_part.done","output_index":0,"item_id":"pad","content_index":0,"part":{"type":"output_text","text":" "}}`) +
		probeSSE(`{"type":"response.output_item.done","output_index":0,"item":`+padItem+`}`)
	reasoning := probeSSE(`{"type":"response.output_item.done","output_index":1,"item":{"type":"reasoning","id":"thought"}}`)
	answerStart := probeSSE(`{"type":"response.output_item.added","output_index":2,"item":{"type":"message","id":"answer","role":"assistant","status":"in_progress","phase":"final_answer","content":[]}}`)
	answerItem := `{"type":"message","id":"answer","role":"assistant","status":"completed","phase":"final_answer","content":[{"type":"output_text","text":"42"}]}`
	delta := probeSSE(`{"type":"response.output_text.delta","output_index":2,"item_id":"answer","content_index":0,"delta":"42"}`)
	answer := answerStart + delta +
		probeSSE(`{"type":"response.output_text.done","output_index":2,"item_id":"answer","content_index":0,"text":"42"}`) +
		probeSSE(`{"type":"response.output_item.done","output_index":2,"item":`+answerItem+`}`)
	final := probeSSE(`{"type":"response.completed","response":{"id":"r","status":"completed","output":[` + padItem + `,{"type":"reasoning","id":"thought"},` + answerItem + `]}}`)
	fragment := probeSSE(`{"type":"response.reasoning_text.delta","item_id":"thought","output_index":1,"delta":"x"}`)
	added := strings.Replace(reasoning, "output_item.done", "output_item.added", 1)
	progress := probeSSE(`{"type":"response.in_progress","response":{"id":"r","status":"in_progress","output_text":"99"}}`)
	empty := strings.Replace(progress, `"99"`, `""`, 1)
	t.Run("padding never starts the visible timer", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			s, a, up := newProbeScript("responses", "")
			up.handle = func(*http.Request, string, int64, int) (*http.Response, error) {
				r, w := io.Pipe()
				t.Cleanup(func() { _ = w.Close() })
				go func() {
					_, _ = io.WriteString(w, start+padding+reasoning)
					time.Sleep(125 * time.Millisecond)
					_, _ = io.WriteString(w, answer)
					time.Sleep(25 * time.Millisecond)
					_, _ = io.WriteString(w, final)
				}()
				return &http.Response{StatusCode: http.StatusOK, Body: r}, nil
			}
			obs := s.ObserveOpenAIAccount(t.Context(), a, "text", "synthetic prompt")
			require.Empty(t, obs.ErrorCode)
			require.Equal(t, "42", obs.Output)
			require.NotNil(t, obs.FirstTokenMS)
			require.Equal(t, int64(125), *obs.FirstTokenMS)
			require.Equal(t, int64(150), obs.DurationMS)
			require.Equal(t, 1, up.count)
		})
	})
	for _, c := range []struct{ name, wire, status string }{
		{"reasoning uses padding id in stream", padding + strings.Replace(reasoning, `"thought"`, `"pad"`, 1) + answer + final, "error"},
		{"reasoning uses answer index in stream", padding + strings.Replace(reasoning, `"output_index":1`, `"output_index":2`, 1) + answer + final, "error"},
		{"visible in progress snapshot", padding + progress + reasoning + answer + final, "error"},
		{"empty progress throughout", padding + empty + reasoning + answerStart + empty + strings.TrimPrefix(answer, answerStart) + empty + final, "passed"},
		{"progress after answer", padding + answer + progress + final, "error"},
		{"nested progress before answer", padding + probeSSE(`{"type":"response.in_progress","response":{"output":[{"type":"message","content":[{"type":"output_text","text":"99"}]}]}}`) + answer + final, "error"},
		{"conflict cannot count as wrong", strings.ReplaceAll(padding+progress+answer+final, `"42"`, `"43"`), "error"},
		{"terminal only reasoning", padding + answer + final, "passed"},
		{"added only reasoning", padding + added + answer + final, "passed"},
		{"paired reasoning", padding + added + reasoning + answer + final, "passed"},
		{"reversed reasoning", padding + reasoning + added + answer + final, "error"},
		{"duplicate added", padding + added + added + answer + final, "error"},
		{"duplicate done", padding + reasoning + reasoning + answer + final, "error"},
		{"added claims answer id", padding + strings.Replace(added, "thought", "answer", 1) + answer + final, "error"},
		{"added done mismatch", padding + strings.Replace(added, "thought", "other", 1) + reasoning + answer + final, "error"},
		{"terminal reasoning changed", padding + reasoning + answer + strings.Replace(final, "thought", "other", 1), "error"},
		{"reasoning beyond answer", padding + strings.Replace(added, ":1,", ":3,", 1) + answer + final, "error"},
		{"reasoning beyond limit", padding + strings.Replace(added, ":1,", ":64,", 1) + answer + final, "error"},
		{"reasoning claims zero", padding + strings.Replace(added, ":1,", ":0,", 1) + answer + final, "error"},
		{"reasoning fragment", padding + added + fragment + reasoning + answer + final, "passed"},
		{"reasoning fragment uses answer", padding + strings.Replace(fragment, "thought", "answer", 1) + answer + final, "error"},
		{"unscoped reasoning metadata", padding + probeSSE(`{"type":"response.reasoning_text.delta","delta":"x"}`) + answer + final, "passed"},
		{"reasoning missing position", padding + strings.Replace(added, `"output_index":1,`, "", 1) + answer + final, "error"},
		{"reasoning missing identity", padding + strings.Replace(added, `,"id":"thought"`, "", 1) + answer + final, "error"},
		{"no reasoning", padding + strings.ReplaceAll(answer, `"output_index":2`, `"output_index":1`) + strings.Replace(final, `{"type":"reasoning","id":"thought"},`, "", 1), "passed"},
		{"duplicate terminal reasoning id", padding + reasoning + strings.ReplaceAll(answer, `"output_index":2`, `"output_index":3`) + strings.Replace(final, `{"type":"reasoning","id":"thought"}`, `{"type":"reasoning","id":"thought"},{"type":"reasoning","id":"thought"}`, 1), "error"},
		{"late scoped fragment", padding + answer + fragment + final, "error"},
		{"empty queued", padding + strings.Replace(empty, "response.in_progress", "response.queued", 1) + answer + final, "passed"},
		{"independent blank item before answer", padding + reasoning + answer + final, "passed"},
		{"same answer with boundary padding", strings.ReplaceAll(padding+reasoning+answer+final, `" "`, `"\u200b"`), "passed"},
		{"actual wrong answer is graded", strings.ReplaceAll(padding+reasoning+answer+final, `"42"`, `"43"`), "incorrect"},
		{"same item text done contradicts delta", padding + reasoning + strings.Replace(answer, `"text":"42"`, `"text":"41"`, 1) + final, "error"},
		{"conflicting summary", padding + reasoning + answer + strings.Replace(final, `"output":[`, `"output_text":"24","output":[`, 1), "error"},
		{"reasoning id is not an answer id", padding + reasoning + answer + strings.Replace(final, `"thought"`, `"answer"`, 1), "error"},
		{"wrong output part", padding + reasoning + strings.Replace(answer, `"content_index":0`, `"content_index":1`, 1) + final, "error"},
		{"missing answer id", padding + reasoning + strings.ReplaceAll(answer, `"item_id":"answer",`, "") + final, "error"},
		{"visible content already in added part", padding + reasoning + answerStart + probeSSE(`{"type":"response.content_part.added","output_index":2,"item_id":"answer","content_index":0,"part":{"type":"output_text","text":"7"}}`) + strings.TrimPrefix(answer, answerStart) + final, "error"},
		{"failed response not graded", padding + reasoning + answer + probeSSE(`{"type":"response.failed"}`), "error"},
		{"no terminal cannot grade", padding + reasoning + answer, "unknown"},
		{"no final evidence", padding + reasoning + answer + probeResponseEnd, "error"},
		{"changed final answer", padding + reasoning + answer + strings.Replace(final, `"42"`, `"43"`, 1), "error"},
		{"changed placeholder in final", padding + reasoning + answer + strings.Replace(final, `" "`, `"7"`, 1), "error"},
		{"changed item id in final", padding + reasoning + answer + strings.Replace(final, `"answer"`, `"other"`, 1), "error"},
		{"same id reused", padding + reasoning + strings.ReplaceAll(answer+final, `"answer"`, `"pad"`), "error"},
		{"same index reused", padding + reasoning + strings.ReplaceAll(answer, `"output_index":2`, `"output_index":0`) + final, "error"},
		{"missing final phase", padding + reasoning + strings.ReplaceAll(answer+final, `"phase":"final_answer",`, ""), "error"},
		{"late padding delta", padding + reasoning + answerStart + strings.Replace(delta, `"answer"`, `"pad"`, 1) + final, "error"},
		{"changed identity on padding", strings.Replace(padding, `"item_id":"pad"`, `"item_id":"other"`, 1) + reasoning + answer + final, "error"},
		{"visible initial message", strings.ReplaceAll(padding, `" "`, `"4"`) + reasoning + answer + final, "error"},
		{"partial padding message", strings.Split(padding, "data: {\"type\":\"response.output_item.done\"")[0] + reasoning + answer + final, "error"},
		{"second message without opening", padding + reasoning + delta + final, "error"},
		{"second response identity", padding + reasoning + answer + strings.Replace(final, `"r"`, `"another"`, 1), "error"},
		{"third segment not appended", padding + reasoning + answer + delta + final, "error"},
		{"unrelated extra item", padding + reasoning + answer + strings.Replace(final, `{"type":"reasoning","id":"thought"}`, padItem, 1), "error"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, a, up := newProbeScript("responses", start+c.wire)
			obs := s.ObserveOpenAIAccount(t.Context(), a, "text", "synthetic prompt")
			r := &ProbeRun{Question: ProbeQuestion{Answer: "42"}}
			gradeProbe(r, obs)
			require.Equal(t, c.status, r.Status, r.ErrorCode)
			require.Equal(t, 1, up.count)
			if c.status == "passed" || c.status == "incorrect" {
				require.NotNil(t, obs.FirstTokenMS)
				require.Equal(t, trimProbeAnswer(obs.Output), r.Output)
			} else {
				require.Empty(t, r.Output)
			}
		})
	}
}
