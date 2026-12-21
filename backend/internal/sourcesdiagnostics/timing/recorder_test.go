package timing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/stretchr/testify/require"
)

func TestRecorderDisabledAndReplaced(t *testing.T) {
	parent := context.Background()
	ctx, r := Start(parent)
	require.Nil(t, r)
	require.Equal(t, parent, ctx)
	req := httptest.NewRequest(http.MethodPost, "/", nil)
	require.Same(t, req, r.BeginHTTP(req, time.Now()))
	stop := Register(func(Snapshot) { t.Error("retired callback ran") })
	ctx, old := Start(parent)
	calls := 0
	defer Register(func(Snapshot) { calls++; panic("broken diagnostic callback") })()
	stop()
	old.Finish(ctx, Final{})
	ctx, r = Start(parent)
	require.Same(t, r, From(ctx))
	r.Finish(ctx, Final{})
	r.Finish(ctx, Final{})
	require.Equal(t, 1, calls)
}

func TestRecorderBoundedAttemptsAndDetachedSnapshot(t *testing.T) {
	var snap Snapshot
	defer Register(func(s Snapshot) { snap = s })()
	parent := context.WithValue(context.Background(), ctxkey.RequestID, "request-local")
	parent = context.WithValue(parent, ctxkey.ClientRequestID, "client-private value")
	ctx, r := Start(parent)
	r.AuthDone()
	r.BodyRead(time.Now().Add(-time.Second))
	r.BodyRead(time.Now())
	routing := int64(0)
	var traces []*httptrace.ClientTrace
	r.BeginForward(7, time.Now(), &routing)
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/", nil)
	for i := 0; i < MaxAttempts+3; i++ {
		attempt := r.BeginHTTP(req, time.Now())
		tr := httptrace.ContextClientTrace(attempt.Context())
		traces = append(traces, tr)
		MarkHTTPDispatch(attempt.Context())
		if i < MaxAttempts+2 {
			tr.GetConn("")
			tr.GotConn(httptrace.GotConnInfo{})
			tr.GotFirstResponseByte()
			r.EndHTTP(503, "prior", 1)
			r.SemanticAt(time.Now())
			r.VisibleAt(time.Now())
		} else {
			r.EndHTTP(200, "latest", 0)
		}
	}
	r.Terminal(Completed, true)
	r.EndForward("client:sample", false, false, false)
	zero := int64(0)
	r.Finish(ctx, Final{StatusCode: 200, ResponseMs: &zero, FirstTokenMs: &zero})
	routing, zero = 50, 50
	require.Equal(t, "request-local", snap.RequestID)
	require.Empty(t, snap.ClientRequestID)
	require.GreaterOrEqual(t, *snap.ReadBodyMs, int64(1000))
	require.Equal(t, MaxAttempts+3, snap.AttemptCount)
	require.Len(t, snap.Attempts, MaxAttempts)
	require.Equal(t, 1, snap.Attempts[0].Index)
	require.Equal(t, MaxAttempts+3, snap.Attempts[MaxAttempts-1].Index)
	require.Equal(t, "latest", snap.UpstreamRequestID)
	first, last := snap.Attempts[0], snap.Attempts[MaxAttempts-1]
	require.NotNil(t, first.SemanticMs)
	require.NotNil(t, first.FirstByteAtMs)
	require.NotNil(t, first.ForwardStartMs)
	require.Equal(t, first.ForwardStartMs, first.StartMs)
	require.Equal(t, first.ForwardStartMs, last.ForwardStartMs)
	require.GreaterOrEqual(t, *last.StartMs, *first.StartMs)
	require.GreaterOrEqual(t, *last.DispatchMs, *last.StartMs)
	require.Nil(t, last.ConnectStartMs)
	require.Nil(t, last.FirstByteAtMs)
	require.Nil(t, snap.SemanticMs)
	require.Nil(t, snap.FirstVisibleMs)
	require.Nil(t, snap.ConnectMs)
	require.Nil(t, snap.FirstByteMs)
	require.Equal(t, new(true), snap.ZeroOutput)
	for _, observed := range []*int64{snap.FirstTokenMs, snap.UpstreamMs, snap.RoutingMs, snap.ResponseMs} {
		require.Equal(t, new(int64(0)), observed)
	}
	before, err := json.Marshal(snap)
	require.NoError(t, err)
	var wg sync.WaitGroup
	for _, tr := range traces {
		wg.Go(func() { tr.GetConn(""); tr.GotConn(httptrace.GotConnInfo{}); tr.GotFirstResponseByte() })
	}
	r.SemanticAt(time.Now())
	r.VisibleAt(time.Now())
	r.Terminal(Failed, false)
	after, err := json.Marshal(snap)
	wg.Wait()
	require.NoError(t, err)
	require.Equal(t, before, after)
}

func TestRecorderHTTPTraceAndCancellation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer server.Close()
	var snap Snapshot
	defer Register(func(s Snapshot) { snap = s })()
	parent, cancel := context.WithCancel(context.Background())
	defer cancel()
	ctx, r := Start(parent)
	r.BeginForward(1, time.Now(), nil)
	var called bool
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) { called = true }})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, server.URL, nil)
	require.NoError(t, err)
	start := time.Now()
	req = r.BeginHTTP(req, start)
	MarkHTTPDispatch(req.Context())
	resp, err := server.Client().Do(req)
	require.NoError(t, err)
	require.NoError(t, resp.Body.Close())
	r.EndHTTP(resp.StatusCode, "private value", time.Since(start).Milliseconds())
	r.EndForward("", false, false, false)
	cancel()
	r.Finish(ctx, Final{StatusCode: 499})
	require.True(t, called)
	attempt := snap.Attempts[0]
	require.GreaterOrEqual(t, *attempt.ConnectStartMs, *attempt.DispatchMs)
	require.GreaterOrEqual(t, *attempt.FirstByteAtMs, *attempt.ConnectStartMs)
	require.NotNil(t, snap.ConnectMs)
	require.NotNil(t, snap.FirstByteMs)
	require.GreaterOrEqual(t, *snap.UpstreamMs, *snap.FirstByteMs)
	require.Empty(t, snap.UpstreamRequestID)
	require.Nil(t, snap.ZeroOutput)
	require.Nil(t, snap.FirstTokenMs)
	require.Equal(t, Canceled, snap.Outcome)
}

func TestRecorderRetriesIgnoreLateTransportEvents(t *testing.T) {
	var snap Snapshot
	defer Register(func(s Snapshot) { snap = s })()
	ctx, r := Start(context.Background())
	r.BeginForward(1, time.Now(), nil)
	req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/", nil)
	failedReq := r.BeginHTTP(req, time.Now())
	old := httptrace.ContextClientTrace(failedReq.Context())
	MarkHTTPDispatch(failedReq.Context())
	old.GetConn("")
	r.EndHTTP(0, "", 0)

	// The second attempt fails before it enters the HTTP transport.
	r.BeginHTTP(req, time.Now())
	var wg sync.WaitGroup
	wg.Go(func() {
		old.GotConn(httptrace.GotConnInfo{})
		old.GotFirstResponseByte()
	})
	r.EndHTTP(0, "", 0)
	r.EndForward("", false, true, false)
	r.Finish(ctx, Final{StatusCode: http.StatusBadGateway})
	wg.Wait()

	require.Len(t, snap.Attempts, 2)
	failedDial, failedPreflight := snap.Attempts[0], snap.Attempts[1]
	require.NotNil(t, failedDial.DispatchMs)
	require.NotNil(t, failedDial.ConnectStartMs)
	require.Nil(t, failedDial.ConnectMs)
	require.Nil(t, failedDial.FirstByteMs)
	require.Equal(t, Failed, failedDial.Outcome)
	require.Nil(t, failedPreflight.DispatchMs)
	require.Nil(t, failedPreflight.ConnectStartMs)
	require.Nil(t, failedPreflight.FirstByteAtMs)
	require.Equal(t, Failed, failedPreflight.Outcome)
	require.Equal(t, Failed, snap.Outcome)
}

func TestSafeID(t *testing.T) {
	for _, id := range []string{strings.Repeat("a", 129), "user@example", "client:password-value", "client:sk-synthetic", "value\nvalue", "Bearer synthetic", "token:synthetic", "\"quoted\""} {
		require.Empty(t, SafeID(id))
	}
	for _, id := range []string{"client:synthetic-local_1", "local:synthetic.2", strings.Repeat("a", 128)} {
		require.Equal(t, id, SafeID(id))
	}
}
