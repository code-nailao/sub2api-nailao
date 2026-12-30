package service

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/tidwall/gjson"
)

// Only an explicit, unambiguous text delta can bypass the general rewrite
// pipeline. Any extension (including usage, model, status, tool or image
// fields) needs the original observers. The header alone is insufficient:
// the output accumulator consumes the JSON type, not the SSE event name.
func responsesStreamData(data, header string) (event, text string, plain bool) {
	const (
		kind = 1 << iota
		delta
		itemID
		responseID
		obfuscation
		sequence
		output
		content
		summary
		logprobs
	)
	if header == "" || header == "response.output_text.delta" || header == "response.reasoning_summary_text.delta" {
		// Keep invalid UTF-8 and escaped Unicode on the original JSON decoder
		// (in particular, its replacement rules for unpaired surrogates).
		if strings.Contains(data, `"delta"`) && !strings.Contains(data, `\u`) && utf8.ValidString(data) && gjson.Valid(data) {
			seen := 0
			gjson.Parse(data).ForEach(func(key, v gjson.Result) bool {
				var field int
				switch key.Raw {
				case `"type"`:
					field, event = kind, v.Str
				case `"delta"`:
					field, text = delta, v.Str
				case `"item_id"`:
					field = itemID
				case `"response_id"`:
					field = responseID
				case `"obfuscation"`:
					field = obfuscation
				case `"sequence_number"`:
					field = sequence
				case `"output_index"`:
					field = output
				case `"content_index"`:
					field = content
				case `"summary_index"`:
					field = summary
				case `"logprobs"`:
					field = logprobs
				}
				valid := field != 0 && seen&field == 0
				switch field {
				case sequence, output, content, summary:
					_, err := strconv.Atoi(v.Raw)
					valid = valid && v.Type == gjson.Number && err == nil
				case logprobs:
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
			if seen&(kind|delta) == kind|delta && (header == "" || event == header) &&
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
	return strings.Contains(data, `"result"`) || strings.Contains(data, `"url"`) ||
		strings.Contains(data, `"b64_json"`) || strings.Contains(data, `\u`)
}

// Team metering also consumes model-free frames. Otherwise the observer
// cannot change without a model key (including escaped spellings).
func (o *upstreamResponseModelObserver) observeResponsesStream(data, event string, plain bool) {
	if o.team != nil || (!plain && (strings.Contains(data, `"model"`) || strings.Contains(data, `\u`))) {
		o.ObserveOpenAI(streamEventBytes(data), event)
	}
}
