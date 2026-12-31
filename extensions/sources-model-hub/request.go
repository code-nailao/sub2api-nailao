package hub

import (
	"bytes"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"io"
	"slices"
	"strings"
	"unicode/utf8"
)

// MaxRequestBytes leaves space for a base64-encoded transcription and its JSON envelope.
const MaxRequestBytes = 36 << 20

// Never include a prompt, reference URL, or a value from the decoder in an error.
var errInvalidRequest = errors.New("invalid model request")

// Capability matches only the exact paid submission endpoints. Polling,
// content downloads and discovery must never be treated as new submissions.
func Capability(path string) string {
	switch path {
	case "/chat/completions":
		return Text
	case "/decisions", "/systemone":
		return Decisions
	case "/embeddings":
		return Embeddings
	case "/rerank":
		return Rerank
	case "/audio/transcriptions":
		return Transcription
	case "/audio/speech", "/audio/speech/jobs":
		return Speech
	case "/images/generations", "/images/jobs":
		return Image
	case "/videos":
		return Video
	default:
		return ""
	}
}

// Prepare returns the only request body that may be forwarded. Selection is
// always bound to one published model and one capability. No aliases, request
// extensions or routing overrides are taken from the caller.
func Prepare(path string, body []byte, model Model) ([]byte, error) {
	capability := Capability(path)
	if capability == "" || capability != model.Capability || model.ID == "" ||
		!model.Enabled || !model.Available || !model.Verified || !ValidCeiling(model.MaxCost) ||
		!validJSON(body, MaxRequestBytes, 32768) {
		return nil, errInvalidRequest
	}

	var obj map[string]any
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	if err := decoder.Decode(&obj); err != nil || obj["model"] != model.ID {
		return nil, errInvalidRequest
	}
	var valid bool
	switch capability {
	case Image, Video:
		valid = prepareVisual(path, obj, model)
	case Speech:
		valid = prepareSpeech(path, obj, model.Params)
	case Transcription:
		valid = prepareTranscription(obj, model.Params)
	default:
		valid = prepareLanguage(path, obj, model.Params) == nil
	}
	if !valid {
		return nil, errInvalidRequest
	}
	return json.Marshal(obj)
}

// Check the structure before allocating a tree for arbitrary JSON. jsontext
// rejects duplicate names (including escaped spellings) at every depth and
// invalid Unicode. A byte limit alone allows millions of tiny nested objects.
func validJSON(body []byte, maxBytes, maxTokens int) bool {
	if len(body) == 0 || len(body) > maxBytes {
		return false
	}
	d := jsontext.NewDecoder(bytes.NewBuffer(body))
	for tokens := 0; tokens < maxTokens; tokens++ {
		t, err := d.ReadToken()
		if err != nil || d.StackDepth() > 32 {
			return false
		}
		if t.Kind() == jsontext.KindNumber {
			if _, err := t.Float(); err != nil {
				return false
			}
		}
		if d.StackDepth() == 0 {
			_, err = d.ReadToken()
			return err == io.EOF
		}
	}
	return false
}

func allowed(obj map[string]any, keys ...string) bool {
	for k, v := range obj {
		if v == nil || !slices.Contains(keys, k) {
			return false
		}
	}
	return len(obj) > 0
}

func limit(value, ceiling int) int {
	if value == 0 {
		return ceiling
	}
	return min(value, ceiling)
}

func boundedText(v any, maxChars int) bool {
	s, ok := v.(string)
	return ok && strings.TrimSpace(s) != "" && utf8.RuneCountInString(s) <= maxChars
}

func integer(v any, low, high int) (int, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	i, err := n.Int64()
	return int(i), err == nil && i >= int64(low) && i <= int64(high)
}

func numberInRange(v any, low, high float64) bool {
	n, ok := v.(json.Number)
	if !ok {
		return false
	}
	f, err := n.Float64()
	return err == nil && f >= low && f <= high
}

// When an operator restricts a list, omitting that parameter must not bypass
// the restriction via an upstream default outside the published selection.
func choose(obj map[string]any, key string, values []string) bool {
	v, present := obj[key]
	if !present {
		if len(values) > 0 {
			obj[key] = values[0]
		}
		return true
	}
	s, ok := v.(string)
	return ok && s != "" && slices.Contains(values, s)
}

func fixed(obj map[string]any, key string, expected string) bool {
	if v, present := obj[key]; present && v != expected {
		return false
	}
	obj[key] = expected
	return true
}

func accepts(p Params, kind, fallback string) bool {
	if len(p.Inputs) == 0 {
		return kind == fallback
	}
	return slices.Contains(p.Inputs, kind)
}

// Zero means the reviewed catalog specifies no count limit. The request
// byte budget and each asset's validation still apply independently.
func referenceCountAllowed(count, maximum int) bool {
	return maximum == 0 || count <= maximum
}
