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
	failed := "event: response.failed\ndata: {\"response\":{\"status\":\"failed\",\"error\":{\"message\":\"not for disclosure\"}}}\n\n"
	for _, c := range []struct{ name, wire, status, err string }{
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

func TestProbeGradeExplicitAndUnknownErrors(t *testing.T) {
	for _, code := range []string{"upstream_403", "upstream_408", "upstream_429", "upstream_500", "upstream_502", "upstream_503", "upstream_504", "invalid_response", "upstream_error", "response_too_large", "empty_output", "unsafe_output", "invalid_configuration", "transport_error", "canceled", "timeout", "interrupted", "incomplete"} {
		r := &ProbeRun{Question: ProbeQuestion{Answer: "42"}}
		gradeProbe(r, AccountProbeObservation{Output: "42", ErrorCode: code})
		want := "error"
		switch code {
		case "timeout", "canceled", "transport_error", "incomplete", "interrupted":
			want = "unknown"
		}
		require.Equal(t, want, r.Status, code)
		require.Equal(t, code, r.ErrorCode)
		require.Empty(t, r.Output)
		p := &ProbePlan{WrongStreak: 1, GuardEnabled: true, Enabled: true}
		updateProbeGuard(p, r)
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
