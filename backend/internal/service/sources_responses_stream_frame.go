package service

import (
	"bufio"
	"io"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"

	"github.com/tidwall/gjson"
)

// Only the downstream consumer owns this buffer. Reader goroutines never
// retain it. Reset detaches the old client even after a short write.
var responsesWriters sync.Pool

func takeResponsesWriter(dst io.Writer) *bufio.Writer {
	w, _ := responsesWriters.Get().(*bufio.Writer)
	if w == nil {
		// NewWriterSize may return dst itself for nested buffered writers.
		// The pool must own its buffer independently of the caller.
		w = bufio.NewWriterSize(io.Discard, 4*1024)
	}
	w.Reset(dst)
	return w
}

func releaseResponsesWriter(w *bufio.Writer) {
	// Discard uncommitted bytes on early returns. Never flush to a failed
	// attempt here. AvailableBuffer spans all storage after Reset.
	w.Reset(io.Discard)
	clear(w.AvailableBuffer()[:w.Available()])
	responsesWriters.Put(w)
}

// Views of the current frame only. Consume exclusively on a plain result.
type streamDeltaIDs struct{ response, item string }

// For a valid compact object without escapes, quotes and commas delimit
// fields directly. Any whitespace, escape, other shape or unknown field
// falls back to the ordinary parser. Never use this to validate JSON.
func compactStreamText(src string, ids *streamDeltaIDs) (event, text string, ok bool) {
	if len(src) < 3 || src[0] != '{' || src[len(src)-1] != '}' || strings.IndexByte(src, '\\') >= 0 {
		return "", "", false
	}
	rest := src[1 : len(src)-1]
	var seen uint16
	for len(rest) > 0 {
		key, value, found := strings.Cut(rest, ":")
		if !found || len(value) == 0 {
			return "", "", false
		}
		field := deltaField(key)
		if field == 0 || seen&field != 0 {
			return "", "", false
		}
		seen |= field
		switch field {
		case deltaSequence, deltaOutput, deltaContent, deltaSummary:
			n := 0
			for n < len(value) && value[n] >= '0' && value[n] <= '9' {
				n++
			}
			if n == 0 || n > 9 {
				return "", "", false
			}
			rest = value[n:]
		case deltaLogprobs:
			return "", "", false
		default:
			if value[0] != '"' {
				return "", "", false
			}
			end := strings.IndexByte(value[1:], '"') + 1
			if end == 0 {
				return "", "", false
			}
			switch field {
			case deltaKind:
				event = value[1:end]
			case deltaText:
				text = value[1:end]
			case deltaItem:
				ids.item = value[1:end]
			case deltaResponse:
				ids.response = value[1:end]
			}
			rest = value[end+1:]
		}
		if rest == "" {
			break
		}
		if rest[0] != ',' || len(rest) == 1 {
			return "", "", false
		}
		rest = rest[1:]
	}
	return event, text, seen&(deltaKind|deltaText) == deltaKind|deltaText
}

const (
	deltaKind uint16 = 1 << iota
	deltaText
	deltaItem
	deltaResponse
	deltaObfuscation
	deltaSequence
	deltaOutput
	deltaContent
	deltaSummary
	deltaLogprobs
)

func deltaField(key string) uint16 {
	switch key {
	case `"type"`:
		return deltaKind
	case `"delta"`:
		return deltaText
	case `"item_id"`:
		return deltaItem
	case `"response_id"`:
		return deltaResponse
	case `"obfuscation"`:
		return deltaObfuscation
	case `"sequence_number"`:
		return deltaSequence
	case `"output_index"`:
		return deltaOutput
	case `"content_index"`:
		return deltaContent
	case `"summary_index"`:
		return deltaSummary
	case `"logprobs"`:
		return deltaLogprobs
	}
	return 0
}

// Only an explicit, unambiguous text delta can bypass the general rewrite
// pipeline. Any extension (including usage, model, status, tool or image
// fields) needs the original observers. The header alone is insufficient:
// the output accumulator consumes the JSON type, not the SSE event name.
func responsesStreamData(data, header string, ids *streamDeltaIDs) (event, text string, plain bool) {
	*ids = streamDeltaIDs{}
	if header == "" || header == "response.output_text.delta" || header == "response.reasoning_summary_text.delta" {
		// Keep invalid UTF-8 and escaped Unicode on the original JSON decoder
		// (in particular, its replacement rules for unpaired surrogates).
		if strings.Contains(data, `"delta"`) && !strings.Contains(data, `\u`) && utf8.ValidString(data) && gjson.Valid(data) {
			if k, t, ok := compactStreamText(data, ids); ok {
				if (header == "" || header == k) && (k == "response.output_text.delta" || k == "response.reasoning_summary_text.delta") {
					return k, t, true
				}
				return effectiveOpenAISSEEventType(streamEventBytes(data), header), "", false
			}
			// The compact parser may have read a prefix before falling back.
			*ids = streamDeltaIDs{}
			var seen uint16
			gjson.Parse(data).ForEach(func(key, v gjson.Result) bool {
				field := deltaField(key.Raw)
				switch field {
				case deltaKind:
					event = v.Str
				case deltaText:
					text = v.Str
				case deltaItem:
					ids.item = v.Str
				case deltaResponse:
					ids.response = v.Str
				}
				valid := field != 0 && seen&field == 0
				switch field {
				case deltaSequence, deltaOutput, deltaContent, deltaSummary:
					_, err := strconv.Atoi(v.Raw)
					valid = valid && v.Type == gjson.Number && err == nil
				case deltaLogprobs:
					valid = valid && (v.Raw == "[]" || v.Raw == "null")
				default:
					valid = valid && v.Type == gjson.String
				}
				if !valid {
					seen = 0
					return false
				}
				seen |= field
				return true
			})
			if seen&(deltaKind|deltaText) == deltaKind|deltaText && (header == "" || event == header) &&
				(event == "response.output_text.delta" || event == "response.reasoning_summary_text.delta") {
				return event, text, true
			}
		}
	}
	return effectiveOpenAISSEEventType(streamEventBytes(data), header), "", false
}

// The image normalizer requires a result, and the live image counter also
// accepts URLs and inline image data. Escaped field names must take the
// general path. A match only triggers inspection and is never itself evidence.
func responsesStreamMayHaveImage(data string) bool {
	return strings.Contains(data, "result") || strings.Contains(data, "url") ||
		strings.Contains(data, "b64_json") || strings.Contains(data, `\u`)
}

// Team metering also consumes model-free frames. Otherwise the observer
// cannot change without a model key (including escaped spellings).
func (o *upstreamResponseModelObserver) observeResponsesStream(data, event string, plain bool) {
	if o.team != nil || (!plain && (strings.Contains(data, "model") || strings.Contains(data, `\u`))) {
		o.ObserveOpenAI(streamEventBytes(data), event)
	}
}

// A complete terminal output or the raw done items normally win. Keep only
// a bounded text prefix for the fallback instead of growing another copy of
// the whole answer on every delta. Once full, resume the original accumulator.
const responsesTextPrefixLimit = 8 << 10

type responsesTextPrefix struct {
	data [responsesTextPrefixLimit]byte
	n    int
}

var responsesTextPrefixes = sync.Pool{New: func() any { return new(responsesTextPrefix) }}

func (r *responsesStreamOutputItems) releaseText() {
	if r.text != nil {
		clear(r.text.data[:r.text.n])
		r.text.n = 0
		responsesTextPrefixes.Put(r.text)
		r.text = nil
	}
}

func (r *responsesStreamOutputItems) flushText(acc *apicompat.BufferedResponseAccumulator) {
	if r == nil || r.text == nil {
		return
	}
	// ProcessEvent synchronously copies text into its own strings.Builder.
	acc.ProcessEvent(&apicompat.ResponsesStreamEvent{
		Type:  "response.output_text.delta",
		Delta: openAIWSPayloadStringView(r.text.data[:r.text.n]),
	})
	r.releaseText()
}

func (r *responsesStreamOutputItems) accumulate(acc *apicompat.BufferedResponseAccumulator, event *apicompat.ResponsesStreamEvent) {
	if event.Type == "response.output_text.delta" && event.Delta != "" && !r.directText {
		if r.text == nil && len(event.Delta) <= responsesTextPrefixLimit {
			r.text, _ = responsesTextPrefixes.Get().(*responsesTextPrefix)
		}
		if r.text != nil && len(event.Delta) <= len(r.text.data)-r.text.n {
			r.text.n += copy(r.text.data[r.text.n:], event.Delta)
			return
		}
		r.flushText(acc)
		r.directText = true
	}
	acc.ProcessEvent(event)
}
