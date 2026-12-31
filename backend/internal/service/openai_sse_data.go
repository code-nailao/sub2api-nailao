package service

import (
	"strings"

	"github.com/tidwall/gjson"
)

type openAISSEDataAccumulator struct {
	lines []string
}

func (a *openAISSEDataAccumulator) AddLine(line string, fn func([]byte)) {
	if fn == nil {
		return
	}
	trimmedLine := strings.TrimRight(line, "\r\n")
	if data, ok := extractOpenAISSEDataLine(trimmedLine); ok {
		a.lines = append(a.lines, data)
		return
	}
	if strings.TrimSpace(trimmedLine) == "" {
		a.Flush(fn)
	}
}

func (a *openAISSEDataAccumulator) Flush(fn func([]byte)) {
	if fn == nil || len(a.lines) == 0 {
		return
	}
	emitOpenAISSEDataPayloads(a.lines, fn)
	clear(a.lines)
	a.lines = a.lines[:0]
}

func forEachOpenAISSEDataPayload(body string, fn func([]byte)) {
	if fn == nil || strings.TrimSpace(body) == "" {
		return
	}
	var acc openAISSEDataAccumulator
	for _, line := range strings.Split(body, "\n") {
		acc.AddLine(line, fn)
	}
	acc.Flush(fn)
}

func forEachOpenAISSEFrame(body string, fn func(string, []byte)) {
	if fn == nil {
		return
	}
	forEachOpenAISSEFrameWithName(body, func(_, event string, data []byte, _ bool) {
		fn(event, data)
	})
}

// Keep the original SSE event name available to observers without changing
// the effective event used for conversion, metering, or retry decisions.
func forEachOpenAISSEFrameWithName(body string, fn func(string, string, []byte, bool)) bool {
	if fn == nil || strings.TrimSpace(body) == "" {
		return false
	}
	var parser openAICompatSSEFrameParser
	emit := func(frame openAICompatSSEFrame, ok, dispatched bool) {
		if !ok {
			return
		}
		valid := gjson.Valid(frame.Data)
		emitData := func(value string) {
			value = strings.TrimSpace(value)
			if value == "" || value == "[DONE]" {
				return
			}
			data := []byte(value)
			fn(frame.EventType, effectiveOpenAISSEEventType(data, frame.EventType), data, dispatched && valid && !frame.ambiguous)
		}
		if valid {
			emitData(frame.Data)
			return
		}
		for _, value := range strings.Split(frame.Data, "\n") {
			emitData(value)
		}
	}
	// The last split element has no line terminator. Keep forwarding it
	// exactly as before, but it cannot establish a blank-line boundary.
	lines := strings.Split(body, "\n")
	var evidence aliasSSEFrame
	trusted := true
	for i, line := range lines {
		// Preserve the compatibility parser's normalization below. Evidence
		// requires a real LF or CRLF and an unambiguous physical event.
		trusted = trusted && evidence.accept(strings.TrimSuffix(line, "\r"))
		frame, ok := parser.AddLine(strings.TrimRight(line, "\r"))
		emit(frame, ok, trusted && i < len(lines)-1 && (line == "" || line == "\r"))
	}
	frame, ok := parser.Finish()
	emit(frame, ok, false)
	// The final frame may have been empty and never reached fn.
	return trusted && !evidence.terminal
}

func emitOpenAISSEDataPayloads(lines []string, fn func([]byte)) {
	if fn == nil || len(lines) == 0 {
		return
	}
	if len(lines) == 1 {
		emitOpenAISSEDataPayload(lines[0], fn)
		return
	}
	joined := strings.Join(lines, "\n")
	if gjson.Valid(joined) {
		emitOpenAISSEDataPayload(joined, fn)
		return
	}
	for _, line := range lines {
		emitOpenAISSEDataPayload(line, fn)
	}
}

func emitOpenAISSEDataPayload(data string, fn func([]byte)) {
	data = strings.TrimSpace(data)
	if data == "" || data == "[DONE]" {
		return
	}
	fn([]byte(data))
}
