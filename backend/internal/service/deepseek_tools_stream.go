package service

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

// Keep the external SSE connection alive during tool execution. Incremental
// content and this heartbeat serialize all public writes through mu.
// Stop joins the writer before any terminal events or errors are emitted.
type deepSeekHeartbeat struct {
	mu   sync.Mutex
	once sync.Once
	stop chan struct{}
	done chan struct{}
}

func startDeepSeekHeartbeat(c *gin.Context, stream bool) *deepSeekHeartbeat {
	h := &deepSeekHeartbeat{}
	if !stream {
		return h
	}
	h.stop, h.done = make(chan struct{}), make(chan struct{})
	go func() {
		defer close(h.done)
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-h.stop:
				return
			case <-c.Request.Context().Done():
				return
			case <-ticker.C:
				h.mu.Lock()
				c.Writer.Header().Set("Content-Type", "text/event-stream")
				c.Writer.Header().Set("Cache-Control", "no-cache")
				c.Writer.Header().Set("X-Accel-Buffering", "no")
				if _, err := fmt.Fprint(c.Writer, ": keepalive\n\n"); err != nil {
					h.mu.Unlock()
					return
				}
				c.Writer.Flush()
				h.mu.Unlock()
			}
		}
	}()
	return h
}
func (h *deepSeekHeartbeat) Stop() {
	if h == nil || h.stop == nil {
		return
	}
	h.once.Do(func() { close(h.stop); <-h.done })
}

// DeepSeekClientError contains only the public fields of an adapter rejection.
type DeepSeekClientError struct {
	Status  int    `json:"-"`
	Type    string `json:"type"`
	Code    string `json:"code,omitempty"`
	Message string `json:"message"`
	Param   string `json:"param,omitempty"`
}

// DeepSeekStreamFailure transfers a committed stream to the protocol handler.
// A failed model turn may carry an upstream rejection for native error mapping.
// Do not unwrap it as a retry signal: this stream cannot switch accounts.
type DeepSeekStreamFailure struct {
	detail        string
	Protocol      string
	Sequence      int
	Upstream      *UpstreamFailoverError
	Client        *DeepSeekClientError
	EventTooLarge bool
}

func (f *DeepSeekStreamFailure) Error() string { return f.detail }

func (s *deepSeekIncremental) failure(cause, turnErr error, capture *deepSeekCapture) *DeepSeekStreamFailure {
	f := &DeepSeekStreamFailure{detail: cause.Error(), Protocol: s.protocol, Sequence: s.sequence}
	if capture == nil {
		return f
	}
	// A scanner error from the provider and an oversized local event can
	// share the same sentinel. Only a failed local Write identifies the latter.
	if capture.incremental != nil && errors.Is(capture.incremental.err, errSSETransportLimit) {
		f.EventTooLarge = true
		return f
	}
	var rejected *UpstreamFailoverError
	switch {
	case errors.As(turnErr, &rejected):
		// Keep the status and retry metadata for native mapping, but never
		// expose a generated tool transcript via a raw-body passthrough rule.
		public := *rejected
		if len(s.result.DeepSeekModelTurns) > 0 || strings.Contains(ExtractUpstreamErrorMessage(public.ResponseBody), "sources_web_") ||
			(public.StreamFailedFrame != nil && strings.Contains(public.StreamFailedFrame.Message, "sources_web_")) {
			public.ResponseBody, public.StreamFailedFrame, public.ClientMessage = nil, nil, ""
		}
		public.NextAccountAction, public.RetryableOnSameAccount = NextAccountStop, false
		f.Upstream = &public
	case capture.clientError != nil && !s.created && len(s.result.DeepSeekModelTurns) == 0:
		f.Client = capture.clientError
	case capture.status >= 400 && capture.status <= 599:
		// Never expose private continuation diagnostics or a prior attempt's status.
		f.Upstream = &UpstreamFailoverError{StatusCode: capture.status}
	}
	return f
}
