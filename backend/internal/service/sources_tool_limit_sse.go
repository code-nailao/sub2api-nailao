package service

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync/atomic"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// A tool-limited turn may produce a partial bill even when it fails.
// Gate the raw upstream stream before any converter can turn a physical
// data line into a complete event. The downstream parser and the meter
// therefore see exactly the same committed events.
type toolLimitSSEBody struct {
	io.Closer
	source   *boundedSSELineReader
	pending  strings.Reader
	started  bool
	jsonBody bool
	// Sticky for this attempt. Only read by evidence observers, never by
	// the compatibility, usage or retry logic.
	ambiguousFrame atomic.Bool
}

func newToolLimitSSEBody(source io.ReadCloser, cfg *config.Config) *toolLimitSSEBody {
	lines := newBoundedSSELineReader(source, cfg)
	lines.maxLineSize = openAIHTTPStreamLineLimit(lines.maxLineSize)
	lines.limits.maxBytes = min(lines.limits.maxBytes, int64(openAIHTTPStreamLineMaxBytes))
	return &toolLimitSSEBody{Closer: source, source: lines}
}

func (r *toolLimitSSEBody) Read(dst []byte) (int, error) {
	if len(dst) == 0 {
		return 0, nil
	}
	if !r.started {
		// Compatible providers can send a JSON document even with an SSE
		// content type. Leave its bytes, limits and read errors untouched.
		for n := 1; n <= r.source.reader.Size(); n++ {
			p, err := r.source.reader.Peek(n)
			if err != nil {
				return 0, err
			}
			switch p[n-1] {
			case ' ', '\t', '\r', '\n':
				continue
			case '{', '[':
				r.jsonBody = true
			}
			break
		}
		r.started = true
	}
	if r.jsonBody {
		return r.source.reader.Read(dst)
	}
	for r.pending.Len() == 0 {
		event, err := r.nextEvent()
		if err != nil {
			return 0, err
		}
		r.pending.Reset(event)
	}
	return r.pending.Read(dst)
}

func (r *toolLimitSSEBody) nextEvent() (string, error) {
	var parser openAICompatSSEFrameParser
	var fields []byte
	var size int64
	for {
		line, err := r.source.ReadLineString()
		if err != nil {
			// Never call Finish on a pending event, even if its last line
			// is a syntactically valid JSON document.
			if err == io.EOF && (size > 0 || len(line) > 0) {
				return "", io.ErrUnexpectedEOF
			}
			return "", err
		}
		line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		if line == "" {
			break
		}
		size += int64(len(line)) + 1
		if size > r.source.limits.maxBytes {
			return "", r.source.limits.exceeded()
		}
		parser.AddLine(line)
		if !strings.HasPrefix(line, "data:") && !strings.HasPrefix(line, "event:") {
			fields = append(fields, line...)
			fields = append(fields, '\n')
		}
	}
	frame, ok := parser.AddLine("")
	if frame.ambiguous {
		r.ambiguousFrame.Store(true)
	}
	if !ok {
		if len(fields) == 0 {
			return "", nil
		}
		fields = append(fields, '\n')
		return string(fields), nil
	}
	data := frame.Data
	if strings.Contains(data, "\n") {
		// Preserve JSON string contents and numeric spellings, but do
		// not send a second physical line without its data prefix.
		var compact bytes.Buffer
		if err := json.Compact(&compact, streamEventBytes(data)); err != nil {
			return "", err
		}
		data = compact.String()
	}
	name := frame.EventType
	payload := streamEventBytes(data)
	if strings.TrimSpace(data) == "[DONE]" {
		// A transport sentinel cannot certify a successful completion.
		name = ""
	} else if strings.HasPrefix(strings.TrimSpace(data), "{") {
		// A blank line alone cannot make a truncated JSON object billable.
		if !gjson.ValidBytes(payload) {
			return "", errors.New("invalid upstream Responses event")
		}
		kind := effectiveOpenAISSEEventType(payload, name)
		// Retain the original diagnostics and counters. A failure must
		// agree with both the SSE subscription name and the JSON type.
		if sourcesResponsesCompletion(kind) && (name == "response.failed" || name == "error" || toolLimitFailedCompletion(payload)) {
			kind = "response.failed"
		}
		if kind == "response.failed" || kind == "error" {
			if name != "" {
				name = kind
			}
			var err error
			data, err = sjson.Set(data, "type", kind)
			if err != nil {
				return "", err
			}
			for _, path := range []string{"response.status", "status"} {
				if gjson.Get(data, path).Str == "completed" {
					data, err = sjson.Set(data, path, "failed")
					if err != nil {
						return "", err
					}
				}
			}
		}
	}
	if name != "" {
		fields = append(fields, "event: "...)
		fields = append(fields, name...)
		fields = append(fields, '\n')
	}
	fields = append(fields, "data: "...)
	fields = append(fields, data...)
	fields = append(fields, "\n\n"...)
	return string(fields), nil
}

func toolLimitFailedCompletion(data []byte) bool {
	return gjson.GetBytes(data, "response.status").Str == "failed" || gjson.GetBytes(data, "status").Str == "failed" || openAIResponsesCompletedHasError(data)
}
