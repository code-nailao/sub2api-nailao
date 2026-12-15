package service

import (
	"bufio"
	"errors"
	"sync/atomic"

	"github.com/Wei-Shaw/sub2api/internal/config"
)

const OpenAIResponseTooLargeCode = "response_too_large"

// OpenAIResponseTooLargeError is a local Responses stream limit. An upstream
// submission has already been made. Never translate this into account failover.
type OpenAIResponseTooLargeError struct {
	Reason string
}

func (e *OpenAIResponseTooLargeError) Error() string {
	switch e.Reason {
	case "first_output_line":
		return "A response line exceeded the gateway size limit before the first output."
	case "first_output_stage":
		return "The response exceeded the gateway buffering limit before the first output."
	case "stream_line":
		return "A response line exceeded the gateway size limit during streaming."
	case "sse_event":
		return "A response event exceeded the gateway byte or line count limit."
	default:
		return "The response exceeded the gateway size limit."
	}
}

func IsOpenAIResponseTooLarge(err error) bool {
	var limitErr *OpenAIResponseTooLargeError
	return errors.As(err, &limitErr)
}

func openAIHTTPStreamLineLimit(maxLineSize int) int {
	if maxLineSize > 0 && maxLineSize < openAIHTTPStreamLineMaxBytes {
		return maxLineSize
	}
	return openAIHTTPStreamLineMaxBytes
}

// Keep explicit smaller event limits, including the maximum line count. A
// multi-line event must not bypass the native HTTP response memory bound.
func openAIHTTPStreamSplit(cfg *config.Config, lineLimit int, guard *atomic.Bool) bufio.SplitFunc {
	if cfg != nil && cfg.Gateway.SSEEventMaxBytes > openAIHTTPStreamLineMaxBytes {
		cfg = &config.Config{Gateway: config.GatewayConfig{
			SSEEventMaxBytes: openAIHTTPStreamLineMaxBytes,
			SSEEventMaxLines: cfg.Gateway.SSEEventMaxLines,
		}}
	}
	return newBoundedSSESplit(cfg, lineLimit, openAIFirstOutputDynamicScanLines(guard))
}

// A bufio.Writer may write through before Flush. After the initial stage has
// committed, hold references to the current event's strings until its blank
// line so a later oversized field cannot leave a partial frame on the wire.
type openAIHTTPPendingEvent struct {
	parts []string
	size  int
}

func (ev *openAIHTTPPendingEvent) writeString(part string) (int, error) {
	// A rewrite can expand the event beyond its original wire size.
	// Allow one extra byte for the blank line that dispatches it.
	if len(part) > openAIHTTPStreamLineMaxBytes+1-ev.size {
		return 0, errSSETransportLimit
	}
	ev.parts = append(ev.parts, part)
	ev.size += len(part)
	return len(part), nil
}

func (ev *openAIHTTPPendingEvent) reset() {
	clear(ev.parts)
	ev.parts = ev.parts[:0]
	ev.size = 0
}

func (ev *openAIHTTPPendingEvent) flushTo(w *bufio.Writer) error {
	defer ev.reset()
	for _, part := range ev.parts {
		if _, err := w.WriteString(part); err != nil {
			return err
		}
	}
	return nil
}
