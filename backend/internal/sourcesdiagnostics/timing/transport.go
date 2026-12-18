package timing

import (
	"net/http"
	"net/http/httptrace"
	"sync/atomic"
	"time"
)

// Trace callbacks may race with Do returning and with a later retry. Each Do
// owns independent counters. Values use a one-nanosecond offset for unset.
type transportTimes struct {
	getConn, connect, firstByte atomic.Int64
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
	times := &transportTimes{}
	r.transport = times
	trace := &httptrace.ClientTrace{
		GetConn: func(string) {
			times.getConn.Store(time.Since(start).Nanoseconds() + 1)
		},
		GotConn: func(httptrace.GotConnInfo) {
			if get := times.getConn.Load(); get != 0 {
				elapsed := time.Since(start).Nanoseconds() - (get - 1)
				times.connect.CompareAndSwap(0, elapsed+1)
			}
		},
		GotFirstResponseByte: func() {
			times.firstByte.CompareAndSwap(0, time.Since(start).Nanoseconds()+1)
		},
	}
	// WithClientTrace composes with the gateway's existing delivery trace.
	return req.WithContext(httptrace.WithClientTrace(req.Context(), trace))
}

func observedMs(n int64) *int64 {
	if n <= 0 {
		return nil
	}
	return new(time.Duration(n - 1).Milliseconds())
}

func (r *Recorder) EndHTTP(status int, upstreamID string, elapsed int64) {
	if a := r.last(); a != nil && r.transport != nil {
		a.ConnectMs = observedMs(r.transport.connect.Load())
		a.FirstByteMs = observedMs(r.transport.firstByte.Load())
		a.UpstreamRequestID = identifier(upstreamID)
		a.StatusCode = status
		a.UpstreamMs = &elapsed
		r.transport = nil
	}
}
