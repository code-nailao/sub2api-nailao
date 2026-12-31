package hub

import (
	"encoding/json"
	"regexp"
	"strconv"
	"unicode/utf8"
)

// Budgets are per request, including every message, question and document.
// Counting code points is a local input guard, not a billing token estimate.
type languageBudget struct {
	params    Params
	remaining int
	images    int
	hasText   bool
}

func prepareLanguage(path string, obj map[string]any, p Params) error {
	b := languageBudget{params: p, remaining: limit(p.MaxInput, 1_000_000)}
	if p.MaxInput == 0 {
		b.remaining = 65_536
	}
	var valid bool
	switch path {
	case "/chat/completions":
		valid = b.chat(obj)
	case "/decisions", "/systemone":
		valid = b.decisions(obj, path == "/decisions")
	case "/embeddings":
		valid = b.embeddings(obj)
	case "/rerank":
		valid = b.rerank(obj)
	}
	if !valid || b.images < p.MinImages || p.MaxImages < 0 {
		return errInvalidRequest
	}
	for _, input := range p.RequiredInputs {
		if !(input == Text && b.hasText || input == Image && b.images > 0) {
			return errInvalidRequest
		}
	}
	return nil
}

func (b *languageBudget) text(v any) bool {
	if !accepts(b.params, Text, Text) || !boundedText(v, b.remaining) {
		return false
	}
	b.remaining -= utf8.RuneCountInString(v.(string))
	b.hasText = true
	return true
}

func (b *languageBudget) image(v any) bool {
	if !referenceCountAllowed(b.images+1, b.params.MaxImages) || !accepts(b.params, Image, Text) || !mediaURL(v, Image) {
		return false
	}
	b.images++
	return true
}

func (b *languageBudget) parts(v any, images, detail bool) bool {
	parts, ok := v.([]any)
	if !ok || len(parts) == 0 {
		return false
	}
	textParts := 0
	for _, raw := range parts {
		part, _ := raw.(map[string]any)
		switch part["type"] {
		case "text":
			textParts++
			if textParts > 64 || !allowed(part, "type", "text") || !b.text(part["text"]) {
				return false
			}
		case "image_url":
			image, _ := part["image_url"].(map[string]any)
			if !images || !allowed(part, "type", "image_url") || !allowed(image, "url", "detail") || !b.image(image["url"]) {
				return false
			}
			if value, set := image["detail"]; set {
				if !detail {
					return false
				}
				switch value {
				case "auto", "low", "high", "original":
				default:
					return false
				}
			}
		default:
			return false
		}
	}
	return true
}

func (b *languageBudget) chat(obj map[string]any) bool {
	if !allowed(obj, "model", "messages", "stream", "stream_options", "max_tokens", "max_completion_tokens",
		"temperature", "top_p", "frequency_penalty", "presence_penalty", "stop", "modalities", "response_format") {
		return false
	}
	messages, _ := obj["messages"].([]any)
	if len(messages) == 0 || len(messages) > 256 {
		return false
	}
	for _, raw := range messages {
		m, _ := raw.(map[string]any)
		if !allowed(m, "role", "content", "name") {
			return false
		}
		switch m["role"] {
		case "system", "developer", "user", "assistant":
		default:
			return false
		}
		if name, set := m["name"]; set && (!boundedText(name, 64) || !b.text(name)) {
			return false
		}
		if _, ok := m["content"].(string); ok {
			if !b.text(m["content"]) {
				return false
			}
		} else if !b.parts(m["content"], m["role"] == "user" || m["role"] == "assistant", true) {
			return false
		}
	}
	if v, set := obj["modalities"]; set {
		modes, _ := v.([]any)
		if len(modes) != 1 || modes[0] != "text" {
			return false
		}
	}
	if v, set := obj["response_format"]; set {
		format, _ := v.(map[string]any)
		if !allowed(format, "type") || (format["type"] != "text" && format["type"] != "json_object") {
			return false
		}
	}
	if v, set := obj["temperature"]; set && !numberInRange(v, 0, 2) {
		return false
	}
	if v, set := obj["top_p"]; set && !numberInRange(v, 0, 1) {
		return false
	}
	for _, key := range []string{"frequency_penalty", "presence_penalty"} {
		if v, set := obj[key]; set && !numberInRange(v, -2, 2) {
			return false
		}
	}
	if v, set := obj["stop"]; set {
		stops, ok := v.([]any)
		if !ok {
			stops = []any{v}
		}
		if len(stops) == 0 || len(stops) > 4 {
			return false
		}
		for _, raw := range stops {
			// A line break is a valid stop sequence.
			stop, _ := raw.(string)
			if len(stop) == 0 || len(stop) > 256 {
				return false
			}
		}
	}
	return normalizeChatLimits(obj, b.params)
}

func normalizeChatLimits(obj map[string]any, p Params) bool {
	maxTokens := limit(p.MaxTokens, 131_072)
	if p.MaxTokens == 0 {
		maxTokens = 4096
	}
	if maxTokens < 1 || (obj["max_tokens"] != nil && obj["max_completion_tokens"] != nil) {
		return false
	}
	key := "max_tokens"
	if obj["max_completion_tokens"] != nil {
		key = "max_completion_tokens"
	}
	if v, set := obj[key]; set {
		if _, ok := integer(v, 1, maxTokens); !ok {
			return false
		}
	} else {
		obj[key] = min(4096, maxTokens)
	}
	stream, ok := obj["stream"].(bool)
	if (!ok && obj["stream"] != nil) || (stream && !p.Stream) {
		return false
	}
	if v, set := obj["stream_options"]; set {
		options, ok := v.(map[string]any)
		if !stream || !ok || len(options) > 1 {
			return false
		}
		if _, ok := options["include_usage"].(bool); len(options) != 0 && !ok {
			return false
		}
	}
	if stream {
		obj["stream_options"] = map[string]any{"include_usage": true}
	}
	return true
}

func (b *languageBudget) embeddings(obj map[string]any) bool {
	if !allowed(obj, "model", "input", "encoding_format", "dimensions", "input_type") {
		return false
	}
	if v, set := obj["input_type"]; set {
		switch v {
		case "search_query", "search_document", "query", "document", "classification", "clustering":
		default:
			return false
		}
	}
	if len(b.params.Formats) != 0 && !choose(obj, "encoding_format", b.params.Formats) {
		return false
	}
	if v, present := obj["encoding_format"]; present {
		format, _ := v.(string)
		if !catalogFormat(Embeddings, format) {
			return false
		}
	}
	if v, set := obj["dimensions"]; set {
		if _, ok := integer(v, 1, 16384); !ok {
			return false
		}
	}
	items, ok := obj["input"].([]any)
	if !ok {
		return b.text(obj["input"])
	}
	if len(items) == 0 || len(items) > 128 {
		return false
	}
	_, multimodal := items[0].(map[string]any)
	for _, item := range items {
		if multimodal {
			input, _ := item.(map[string]any)
			if !allowed(input, "content") || !b.parts(input["content"], true, false) {
				return false
			}
		} else if !b.text(item) {
			return false
		}
	}
	return true
}

func (b *languageBudget) rerank(obj map[string]any) bool {
	if !allowed(obj, "model", "query", "documents", "top_n") || !b.text(obj["query"]) {
		return false
	}
	docs, _ := obj["documents"].([]any)
	if len(docs) == 0 || len(docs) > 128 {
		return false
	}
	if v, set := obj["top_n"]; set {
		if _, ok := integer(v, 1, len(docs)); !ok {
			return false
		}
	}
	for _, item := range docs {
		if doc, ok := item.(map[string]any); ok {
			if !allowed(doc, "text", "image") || (doc["text"] != nil && !b.text(doc["text"])) || (doc["image"] != nil && !b.image(doc["image"])) {
				return false
			}
		} else if !b.text(item) {
			return false
		}
	}
	return true
}

var decisionKey = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

func (b *languageBudget) decisions(obj map[string]any, v1 bool) bool {
	// The catalog only verifies judgments. Extraction questions may trigger
	// several separately charged passes and require their own capabilities.
	// Only inline images are admitted. A named asset can be expanded and
	// charged repeatedly when its reference occurs in more than one string.
	if !allowed(obj, "model", "state", "questions") || !b.decisionValue(obj["state"], 0) {
		return false
	}
	questions, _ := obj["questions"].(map[string]any)
	if len(questions) == 0 || len(questions) > 64 {
		return false
	}
	var needsImage bool
	for key, raw := range questions {
		q, _ := raw.(map[string]any)
		if !decisionKey.MatchString(key) || !b.text(key) || !allowed(q, "type", "instructions", "criteria") {
			return false
		}
		if instructions, ok := q["instructions"]; ok && !b.text(instructions) {
			return false
		}
		criteria, hasCriteria := q["criteria"]
		switch q["type"] {
		case "noul", "predicate":
			if !v1 && q["type"] == "predicate" {
				return false
			}
			if hasCriteria {
				outcomes, _ := criteria.(map[string]any)
				if !allowed(outcomes, "true", "false") {
					return false
				}
				for _, item := range outcomes {
					if !b.text(item) {
						return false
					}
				}
			}
		case "choice", "multi_choice":
			choices, _ := criteria.(map[string]any)
			if len(choices) == 0 || len(choices) > 64 {
				return false
			}
			for name, item := range choices {
				if !boundedText(name, 64) || !b.text(name) || !b.text(item) {
					return false
				}
			}
		case "score":
			levels, _ := criteria.([]any)
			if len(levels) == 0 || len(levels) > 64 {
				return false
			}
			for _, v := range levels {
				if !b.text(v) {
					return false
				}
			}
		case "box":
			if hasCriteria || q["instructions"] == nil {
				return false
			}
			needsImage = true
		default:
			return false
		}
	}
	return !needsImage || b.images > 0
}

// Structured state is caller data. An object with a part discriminator must
// pass the same modality checks as a chat part, even inside a nested array.
func (b *languageBudget) decisionValue(v any, depth int) bool {
	if depth > 16 {
		return false
	}
	switch x := v.(type) {
	case string:
		return b.text(x)
	case json.Number:
		_, err := x.Float64()
		return depth > 0 && err == nil && b.text(x.String())
	case bool:
		return depth > 0 && b.text(strconv.FormatBool(x))
	case []any:
		if len(x) == 0 {
			return false
		}
		// Direct image parts use the request-wide image budget. Other
		// values, including nested containers, keep the structural bound.
		other := 0
		for _, item := range x {
			part, _ := item.(map[string]any)
			if part["type"] != "image_url" {
				other++
			}
			if other > 256 || !b.decisionValue(item, depth+1) {
				return false
			}
		}
	case map[string]any:
		if len(x) == 0 || len(x) > 256 {
			return false
		}
		if _, typed := x["type"]; typed {
			return b.parts([]any{x}, true, false)
		}
		for key, item := range x {
			switch key {
			case "image_url", "video_url", "input_audio", "input_video", "file", "data_base64":
				return false
			}
			if !boundedText(key, 128) || !b.text(key) || !b.decisionValue(item, depth+1) {
				return false
			}
		}
	default:
		return false
	}
	return true
}
