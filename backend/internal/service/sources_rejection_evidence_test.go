//go:build unit

package service

import (
	"context"
	"github.com/stretchr/testify/require"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestRejectionEvidenceRequiresCompleteEnvelope(t *testing.T) {
	for _, status := range []int{400, 429} {
		for _, tc := range []struct {
			body string
			safe bool
		}{
			{`{"error":{"message":"fixture","code":"rate_limit_exceeded"}}`, true},
			{`{"type":"error","error":{"message":"fixture","type":"rate_limit_error"}}`, true},
			{`{"object":"response","error":{"message":"fixture"}}`, false},
			{`{"error":{"message":"fixture"},"usage":{"input_tokens":1}}`, false},
			{`{"error":{"message":"fixture"},"output":[{"text":"fixture"}]}`, false},
			{`{"error":{"message":"fixture"},"choices":[{}]}`, false},
			{`{"error":{"message":"fixture"},"usage":`, false},
			{`{"error":{"message":"fixture","usage":{"input_tokens":1}}}`, false},
			{`{"error":{"message":"fixture"},"error":{"message":"second"}}`, false},
			{`{"error":{"message":"fixture","status":200}}`, false},
			{`{"error":{"message":"fixture"},"usage":{"input_tokens":0,"output_tokens":0}}`, false},
			{`{"error":{"message":"fixture"},"response":{"status":"completed"}}`, false},
			{`{"error":{"message":"fixture","status":429.5}}`, false},
			{`{"error":{"message":"fixture"},"request_id":{"usage":1}}`, false},
			{`{"error":{"message":"` + strings.Repeat("x", (1<<20)+1) + `"}}`, false},
		} {
			r := &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(tc.body))}
			got := VerifiedRejectionStatus(r)
			if tc.safe {
				require.Equal(t, status, got)
			} else {
				require.Zero(t, got)
			}
			body, err := io.ReadAll(r.Body)
			require.NoError(t, err)
			require.Equal(t, tc.body, string(body))
		}
	}
}

func TestRejectionCallbackGenerationAndOnce(t *testing.T) {
	ctx, store := testDispatch(t)
	require.NoError(t, BeginPersonalDispatch(ctx))
	req, err := http.NewRequestWithContext(ctx, "POST", "/fixture", nil)
	require.NoError(t, err)
	_, old := TracePersonalDispatch(req)
	old(&http.Response{StatusCode: 429, Body: io.NopCloser(strings.NewReader(`{"error":{"message":"fixture"}}`))}, nil)
	require.NoError(t, BeginPersonalDispatch(ctx))
	_, next := TracePersonalDispatch(req)
	old(&http.Response{StatusCode: 429}, nil)
	next(&http.Response{StatusCode: 504}, nil)
	next(&http.Response{StatusCode: 200}, nil)
	require.ErrorIs(t, BeginPersonalDispatch(ctx), ErrPersonalDispatchBlocked)
	require.Equal(t, []string{"rejected", "unknown"}, store.outcomes)
}

type rejectionTeamRecorder struct {
	teamKeyStore
	phases []string
}

func (r *rejectionTeamRecorder) ObserveTeam(_ context.Context, _ TeamHold, phase, _, _ string) error {
	r.phases = append(r.phases, phase)
	return nil
}
func TestTeamRejectionCallbackGenerationAndOnce(t *testing.T) {
	store := &rejectionTeamRecorder{}
	state := &teamRequest{store: store, reserved: true, sent: true, dispatchSequence: 1}
	ctx := context.WithValue(t.Context(), teamContextKey{}, state)
	old := TraceTeamResponse(ctx)
	old(429, "")
	state.mu.Lock()
	state.dispatchSequence = 2
	state.sent = true
	state.pendingRejection = ""
	state.mu.Unlock()
	next := TraceTeamResponse(ctx)
	old(429, "")
	next(0, "")
	next(429, "")
	require.Equal(t, []string{"sent", "unknown"}, store.phases)
	require.Error(t, BeginTeamUpstream(ctx))
}
