//go:build unit

package service

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptrace"
	"testing"

	"github.com/stretchr/testify/require"
)

type dispatchRecorder struct {
	personalSpendStore
	seq      []int64
	outcomes []string
}

func (r *dispatchRecorder) DispatchPersonalSpend(_ context.Context, _ int64, _ string, n int64, _ int) error {
	r.seq = append(r.seq, n)
	return nil
}
func (r *dispatchRecorder) ObservePersonalSpend(_ context.Context, _ int64, _ string, _ int64, outcome string, _ int) error {
	r.outcomes = append(r.outcomes, outcome)
	return nil
}

func testDispatch(t *testing.T) (context.Context, *dispatchRecorder) {
	r := &dispatchRecorder{}
	p := &personalSpend{user: 1, id: "fixture", store: r}
	p.refs.Store(1)
	return context.WithValue(t.Context(), personalSpendKey{}, p), r
}

func TestPersonalDispatchEvidence(t *testing.T) {
	ctx, store := testDispatch(t)
	require.NoError(t, BeginPersonalDispatch(ctx))
	require.ErrorIs(t, BeginPersonalDispatch(ctx), ErrPersonalDispatchBlocked)
	ObservePersonalDispatch(ctx, 429)
	require.NoError(t, BeginPersonalDispatch(ctx))
	ObservePersonalDispatch(ctx, 200)
	require.ErrorIs(t, BeginPersonalDispatch(ctx), ErrPersonalDispatchBlocked)
	prior := CarryPersonalSpend(ctx, context.Background())
	completePersonalStep(ctx)
	require.NoError(t, BeginPersonalDispatch(ctx))
	ObservePersonalDispatch(ctx, 504)
	ObservePersonalDispatch(ctx, 200)
	completePersonalStep(ctx)
	require.ErrorIs(t, BeginPersonalDispatch(ctx), ErrPersonalDispatchBlocked)
	require.Equal(t, int64(2), PersonalDispatchSequence(prior))
	require.Equal(t, int64(3), PersonalDispatchSequence(ctx))
	require.Equal(t, []int64{1, 2, 3}, store.seq)
	require.Equal(t, []string{"rejected", "received", "next", "unknown"}, store.outcomes)
}

func TestPersonalDispatchConnectionEvidence(t *testing.T) {
	for _, sent := range []bool{false, true} {
		ctx, store := testDispatch(t)
		require.NoError(t, BeginPersonalDispatch(ctx))
		req, err := http.NewRequestWithContext(ctx, "POST", "/fixture", nil)
		require.NoError(t, err)
		traced, finish := TracePersonalDispatch(req)
		trace := httptrace.ContextClientTrace(traced.Context())
		trace.GetConn("fixture")
		if sent {
			trace.WroteRequest(httptrace.WroteRequestInfo{Err: errors.New("incomplete write")})
		}
		finish(nil, &net.OpError{Op: "dial", Err: errors.New("fixture")})
		if sent {
			require.Equal(t, []string{"unknown"}, store.outcomes)
			require.ErrorIs(t, BeginPersonalDispatch(ctx), ErrPersonalDispatchBlocked)
		} else {
			require.Equal(t, []string{"unsent"}, store.outcomes)
			require.NoError(t, BeginPersonalDispatch(ctx))
		}
	}
}

func TestPersonalDispatchExplicitStreamRejections(t *testing.T) {
	require.True(t, explicitPersonalRateRejection([]byte(`{"response":{"error":{"code":"rate_limit_exceeded"}}}`)))
	for _, v := range []string{
		`{"error":{"message":"rate_limit_exceeded"}}`,
		`{"error":{"status":429},"usage":{"input_tokens":1}}`,
		`{"response":{"error":{"status_code":429},"output":[{}]}}`,
	} {
		require.False(t, explicitPersonalRateRejection([]byte(v)))
	}
}
