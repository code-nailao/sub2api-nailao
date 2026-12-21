package timing

import (
	"context"
	"net/http"
	"net/http/httptrace"
	"sync/atomic"
	"time"
)

// Trace callbacks may race with Do returning and with a later retry. Each Do
// owns independent counters. Event offsets use zero as the unset sentinel.
type transportTimes struct {
	start                        time.Time
	dispatch, getConn, firstByte atomic.Int64
	connect                      atomic.Pointer[connectionTiming]
}

type transportContextKey struct{}

type connectionTiming struct {
	startOffset int64
	elapsed     time.Duration
}

func (r *Recorder) BeginHTTP(req *http.Request, start time.Time) *http.Request {
	a := r.last()
	if a == nil {
		return req
	}
	if r.sent {
		// A transport loop retried within the same scheduled forward.
		a.Outcome = Failed
		a.ForwardMs = new(start.Sub(r.attemptStart).Milliseconds())
		r.newAttempt(a.AccountID, start)
	}
	r.sent = true
	times := &transportTimes{start: start}
	r.transport = times
	trace := &httptrace.ClientTrace{
		GetConn: func(string) {
			times.getConn.Store(time.Since(start).Nanoseconds() + 1)
		},
		GotConn: func(httptrace.GotConnInfo) {
			if get := times.getConn.Load(); get != 0 && times.connect.Load() == nil {
				elapsed := time.Since(start) - time.Duration(get-1)
				times.connect.CompareAndSwap(nil, &connectionTiming{startOffset: get, elapsed: elapsed})
			}
		},
		GotFirstResponseByte: func() {
			times.firstByte.CompareAndSwap(0, time.Since(start).Nanoseconds()+1)
		},
	}
	// WithClientTrace composes with the gateway's existing delivery trace.
	ctx := context.WithValue(req.Context(), transportContextKey{}, times)
	return req.WithContext(httptrace.WithClientTrace(ctx, trace))
}

// MarkHTTPDispatch marks entry to the HTTP transport for the observed request.
// A wrapper failure or a delegated transport can leave this offset unobserved.
func MarkHTTPDispatch(ctx context.Context) {
	if times, _ := ctx.Value(transportContextKey{}).(*transportTimes); times != nil {
		times.dispatch.CompareAndSwap(0, time.Since(times.start).Nanoseconds()+1)
	}
}

func observedMs(n int64) *int64 {
	if n <= 0 {
		return nil
	}
	return new(time.Duration(n - 1).Milliseconds())
}

func observedAtMs(origin, start time.Time, n int64) *int64 {
	if n <= 0 {
		return nil
	}
	return new((start.Sub(origin) + time.Duration(n-1)).Milliseconds())
}

func (r *Recorder) EndHTTP(status int, upstreamID string, elapsed int64) {
	if a := r.last(); a != nil && r.transport != nil {
		times := r.transport
		a.DispatchMs = observedAtMs(r.data.StartedAt, times.start, times.dispatch.Load())
		connectStart := times.getConn.Load()
		if connection := times.connect.Load(); connection != nil {
			connectStart = connection.startOffset
			a.ConnectMs = new(connection.elapsed.Milliseconds())
		}
		a.ConnectStartMs = observedAtMs(r.data.StartedAt, times.start, connectStart)
		firstByte := times.firstByte.Load()
		a.FirstByteMs = observedMs(firstByte)
		a.FirstByteAtMs = observedAtMs(r.data.StartedAt, times.start, firstByte)
		a.UpstreamRequestID = identifier(upstreamID)
		a.StatusCode = status
		a.UpstreamMs = &elapsed
		r.transport = nil
	}
}
