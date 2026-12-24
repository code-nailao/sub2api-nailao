//go:build unit

package service

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	pluginv1 "github.com/Wei-Shaw/sub2api/pkg/pluginapi/v1"
	"github.com/stretchr/testify/require"
)

func TestPersonalAcceptedTurnRejectsFrameRetry(t *testing.T) {
	ctx, store := testDispatch(t)
	require.NoError(t, BeginPersonalDispatch(ctx))
	ObservePersonalDispatch(ctx, 200)
	for range 3 {
		observePersonalAttempt(ctx, "stream_rejected", 429)
	}
	require.ErrorIs(t, BeginPersonalDispatch(ctx), ErrPersonalDispatchBlocked)
	require.Equal(t, []string{"received"}, store.outcomes)
	require.Equal(t, []int64{1}, store.seq)
	// A verified protocol completion remains separate from a refusal frame.
	completePersonalStep(ctx)
	require.NoError(t, BeginPersonalDispatch(ctx))
}

func TestRejectionNeedsMeaningfulFailureSignal(t *testing.T) {
	for _, body := range []string{
		`{"error":{"message":null}}`, `{"error":{"message":false}}`,
		`{"error":{"message":"  "}}`, `{"error":{"message":"success","code":200}}`,
		`{"error":{"message":"fixture","code":"204"}}`,
		`{"error":{"message":"fixture","code":"0"}}`,
		`{"error":{"message":"fixture","status":200}}`,
	} {
		response := &http.Response{StatusCode: 429, Body: io.NopCloser(strings.NewReader(body))}
		require.Zero(t, VerifiedRejectionStatus(response), body)
	}
	for _, body := range []string{`{"error":{"message":"throttled"}}`, `{"error":{"message":null,"code":"rate_limit_exceeded"}}`} {
		response := &http.Response{StatusCode: 429, Body: io.NopCloser(strings.NewReader(body))}
		require.Equal(t, 429, VerifiedRejectionStatus(response), body)
	}
}

type turnTestRPC struct {
	pluginv1.TransportPlugin_ForwardClient
	frames []*pluginv1.ForwardResponse
}

func (r *turnTestRPC) Context() context.Context { return context.Background() }
func (r *turnTestRPC) Recv() (*pluginv1.ForwardResponse, error) {
	if len(r.frames) == 0 {
		return nil, io.EOF
	}
	frame := r.frames[0]
	r.frames = r.frames[1:]
	return frame, nil
}

func TestPluginTurnRequiresEndAndExactLength(t *testing.T) {
	const payload = `{"error":{"message":"throttled"}}`
	for _, tc := range []struct {
		name    string
		length  int64
		end, ok bool
	}{
		{"complete", int64(len(payload)), true, true},
		{"unknown_length", -1, true, true},
		{"missing_end", int64(len(payload)), false, false},
		{"unknown_missing_end", -1, false, false},
		{"short", int64(len(payload) + 100), true, false},
		{"long", int64(len(payload) - 1), true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rpc := &turnTestRPC{frames: []*pluginv1.ForwardResponse{{Frame: &pluginv1.ForwardResponse_BodyChunk{BodyChunk: []byte(payload)}}}}
			if tc.end {
				rpc.frames = append(rpc.frames, &pluginv1.ForwardResponse{Frame: &pluginv1.ForwardResponse_End{End: &pluginv1.ForwardResponseEnd{}}})
			}
			sent := make(chan error, 1)
			sent <- nil
			reader, writer := io.Pipe()
			go receivePluginResponseBody(rpc, writer, sent, tc.length)
			body, err := io.ReadAll(reader)
			reader.Close()
			if tc.ok {
				require.NoError(t, err)
				require.Equal(t, payload, string(body))
			} else {
				require.Error(t, err)
			}
		})
	}
}

func TestPluginTurnRequestCompletionBounded(t *testing.T) {
	rpc := &turnTestRPC{frames: []*pluginv1.ForwardResponse{{Frame: &pluginv1.ForwardResponse_End{End: &pluginv1.ForwardResponseEnd{}}}}}
	reader, writer := io.Pipe()
	started := time.Now()
	go receivePluginResponseBody(rpc, writer, make(chan error), 0)
	_, err := io.ReadAll(reader)
	reader.Close()
	require.ErrorIs(t, err, io.ErrUnexpectedEOF)
	require.Less(t, time.Since(started), 3500*time.Millisecond)
}
