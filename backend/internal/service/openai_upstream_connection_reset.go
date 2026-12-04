package service

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"syscall"

	"github.com/gin-gonic/gin"
)

// A reset can happen before the gateway receives any response even when
// the upstream accepted the paid request. A transport error is a retry
// candidate only after separate evidence that the request was not sent.

// openAIUpstreamConnectionResetMarkers are transport error texts that mean the
// established connection or one of its streams was torn down, as opposed to a
// dial/proxy/timeout failure where replaying would only repeat the failure.
var openAIUpstreamConnectionResetMarkers = []string{
	"connection reset by peer",
	"connection was forcibly closed",
	"unexpected eof",
	"broken pipe",
	"http2: client connection lost",
	"server sent goaway",
	"stream error: stream id",
}

// openAIUpstreamNonResetMarkers veto a replay even when the wrapped error text
// also carries a reset signature. Dial, DNS and deadline failures need
// different handling and must keep their existing classification.
var openAIUpstreamNonResetMarkers = []string{
	"connection refused",
	"no route to host",
	"network is unreachable",
	"no such host",
	"dial tcp",
	"proxyconnect",
	"timeout",
	"deadline exceeded",
	"context canceled",
}

// isOpenAIUpstreamConnectionResetError reports whether err is a reset/EOF that
// happened on an already-established upstream connection. Timeouts, context
// cancellation and dialing failures are explicitly excluded: they are not the
// shared-connection incident this retry is meant to absorb.
func isOpenAIUpstreamConnectionResetError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return false
	}
	// A reset during the TCP/TLS handshake belongs to dialing, not to an
	// established connection: nothing was sent upstream yet, so the normal
	// reachability handling must own it.
	var opErr *net.OpError
	if errors.As(err, &opErr) && opErr.Op == "dial" {
		return false
	}
	if errors.Is(err, syscall.ECONNRESET) ||
		errors.Is(err, syscall.ECONNABORTED) ||
		errors.Is(err, syscall.EPIPE) ||
		errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, io.EOF) {
		return true
	}
	lower := strings.ToLower(strings.TrimSpace(err.Error()))
	for _, marker := range openAIUpstreamNonResetMarkers {
		if strings.Contains(lower, marker) {
			return false
		}
	}
	for _, marker := range openAIUpstreamConnectionResetMarkers {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

// Plugins do not run the net/http trace. A plugin failure is known unsent
// only if the plugin explicitly reports that it did not send the request.
func openAIUpstreamAttemptDefinitelyUnsent(delivery *httpUpstreamDelivery, err error) bool {
	var pluginErr *PluginTransportError
	if errors.As(err, &pluginErr) {
		return pluginErr != nil && !pluginErr.RequestSent
	}
	return delivery.definitelyUnsent(err)
}

// The delivery check is independent of whether a client response can still be
// written. Exclude non-semantic keepalives from the output comparison.
func openAIUpstreamResetRetryAllowed(c *gin.Context, clientCtx context.Context, outputSizeBefore int) bool {
	if c == nil || c.Writer == nil || (clientCtx != nil && clientCtx.Err() != nil) || IsResponseCommitted(c) {
		return false
	}
	return OpenAICompactKeepaliveAdjustedWrittenSize(c) == outputSizeBefore
}

// Prevent both account switching and same-account pool retries when the
// upstream might have accepted the original submission.
func stopOpenAIUnknownUpstreamSubmission(c *gin.Context, err error) {
	var failoverErr *UpstreamFailoverError
	if errors.As(err, &failoverErr) {
		failoverErr.NextAccountAction = NextAccountStop
		failoverErr.RetryableOnSameAccount = false
	}
	if c != nil && c.Writer != nil && !c.Writer.Written() {
		c.Header("x-should-retry", "false")
	}
}
