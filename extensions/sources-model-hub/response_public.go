package hub

import (
	"encoding/base64"
	"encoding/json"
)

// An in-band error can still have a billable receipt. Return its terminal
// status without exposing provider diagnostics to a client.
func responseFailed(body map[string]any) bool {
	if body["error"] != nil || body["status"] == "failed" {
		return true
	}
	choices, _ := body["choices"].([]any)
	for _, item := range choices {
		choice, _ := item.(map[string]any)
		message, _ := choice["message"].(map[string]any)
		if choice["error"] != nil || message["error"] != nil || choice["finish_reason"] == "error" || choice["finish_reason"] == "content_filter" {
			return true
		}
	}
	return false
}

// Select scalar fields only. Never implicitly copy an object full of private
// metadata just because its parent has a recognized name.
func responseFields(src map[string]any, names ...string) map[string]any {
	out := make(map[string]any)
	for _, name := range names {
		if value, set := src[name]; set {
			switch value.(type) {
			case nil, string, json.Number, bool:
				out[name] = value
			}
		}
	}
	return out
}

func responseChat(fields map[string]any) map[string]any {
	choices, _ := fields["choices"].([]any)
	if len(choices) == 0 {
		return nil
	}
	for i, raw := range choices {
		choice, _ := raw.(map[string]any)
		msg, _ := choice["message"].(map[string]any)
		if msg == nil || msg["role"] != nil && msg["role"] != "assistant" {
			return nil
		}
		if reason, set := choice["finish_reason"]; set && reason != "stop" && reason != "length" {
			return nil
		}
		message := responseFields(msg, "role", "content", "refusal", "reasoning", "reasoning_content", "name")
		switch content := msg["content"].(type) {
		case string:
		case nil:
			if message["refusal"] == nil && message["reasoning"] == nil && message["reasoning_content"] == nil {
				return nil
			}
		case []any:
			if len(content) == 0 {
				return nil
			}
			for j, part := range content {
				block, _ := part.(map[string]any)
				if _, ok := block["text"].(string); !ok || block["type"] != "text" {
					return nil
				}
				content[j] = responseFields(block, "type", "text")
			}
			message["content"] = content
		default:
			return nil
		}
		entry := responseFields(choice, "index", "finish_reason")
		entry["message"] = message
		choices[i] = entry
	}
	out := responseFields(fields, "created")
	out["choices"], out["object"] = choices, "chat.completion"
	return out
}

func responseArray(v []any) bool {
	for _, item := range v {
		switch x := item.(type) {
		case []any:
			if !responseArray(x) {
				return false
			}
		case map[string]any:
			return false
		}
	}
	return true
}

func responseDecisions(fields map[string]any) map[string]any {
	answers, _ := fields["answers"].(map[string]any)
	if len(answers) == 0 {
		return nil
	}
	for key, raw := range answers {
		answer, _ := raw.(map[string]any)
		out := responseFields(answer, "type", "choice", "confidence", "noul", "predicate", "score", "value", "guess", "p_null", "source", "spell_confidence", "unit")
		if len(out) == 0 {
			return nil
		}
		for _, field := range []string{"choices", "value", "confidences", "guess", "span", "spans"} {
			if values, ok := answer[field].([]any); ok && responseArray(values) {
				out[field] = values
			}
		}
		for _, field := range []string{"box", "probabilities", "legend"} {
			if values, ok := answer[field].(map[string]any); ok {
				for label, raw := range values {
					_, number := raw.(json.Number)
					_, text := raw.(string)
					if !number && !(field == "legend" && text) {
						delete(values, label)
					}
				}
				out[field] = values
			}
		}
		if evidence, ok := answer["evidence"].([]any); ok {
			for i, raw := range evidence {
				entry, _ := raw.(map[string]any)
				evidence[i] = responseFields(entry, "text", "start", "end", "score")
			}
			out["evidence"] = evidence
		}
		answers[key] = out
	}
	out := responseFields(fields, "truncated", "state_text")
	out["answers"] = answers
	return out
}

func responseEmbeddings(fields map[string]any) map[string]any {
	data, _ := fields["data"].([]any)
	if len(data) == 0 {
		return nil
	}
	for i, raw := range data {
		entry, _ := raw.(map[string]any)
		switch vector := entry["embedding"].(type) {
		case []any:
			if len(vector) == 0 {
				return nil
			}
			for _, value := range vector {
				if _, ok := value.(json.Number); !ok {
					return nil
				}
			}
		case string:
			if decoded, err := base64.StdEncoding.Strict().DecodeString(vector); err != nil || len(decoded) == 0 {
				return nil
			}
		default:
			return nil
		}
		out := responseFields(entry, "index")
		out["object"], out["embedding"] = "embedding", entry["embedding"]
		data[i] = out
	}
	return map[string]any{"object": "list", "data": data}
}

func responseRerank(fields map[string]any) map[string]any {
	results, ok := fields["results"].([]any)
	if !ok {
		return nil
	}
	for i, raw := range results {
		entry, _ := raw.(map[string]any)
		if _, ok := entry["relevance_score"].(json.Number); !ok {
			return nil
		}
		public := responseFields(entry, "index", "relevance_score")
		if doc, ok := entry["document"].(map[string]any); ok {
			public["document"] = responseFields(doc, "text")
		}
		results[i] = public
	}
	return map[string]any{"results": results}
}

func responseTranscription(fields map[string]any) map[string]any {
	if _, ok := fields["text"].(string); !ok {
		return nil
	}
	out := responseFields(fields, "text", "task", "language", "language_confidence", "duration", "confidence")
	for _, key := range []string{"segments", "words", "entities"} {
		if entries, ok := fields[key].([]any); ok {
			for i, raw := range entries {
				entry, _ := raw.(map[string]any)
				safe := responseFields(entry, "text", "word", "start", "end", "confidence", "type", "speaker", "speaker_label", "channel",
					"avg_logprob", "compression_ratio", "no_speech_prob", "seek", "temperature", "start_char", "end_char")
				if n, ok := entry["id"].(json.Number); ok {
					safe["id"] = n
				}
				if tokens, ok := entry["tokens"].([]any); ok && responseArray(tokens) {
					safe["tokens"] = tokens
				}
				entries[i] = safe
			}
			out[key] = entries
		}
	}
	return out
}

// Request IDs, provider metadata, polling URLs and the cost breakdown are
// private. Preserve the result under the model name the caller requested.
func publicResponse(path, model string, fields map[string]any) map[string]any {
	var out map[string]any
	switch path {
	case "/chat/completions":
		out = responseChat(fields)
	case "/decisions", "/systemone":
		out = responseDecisions(fields)
	case "/embeddings":
		out = responseEmbeddings(fields)
	case "/rerank":
		out = responseRerank(fields)
	case "/audio/transcriptions":
		out = responseTranscription(fields)
	}
	if out == nil {
		return nil
	}
	if fields["model"] != nil {
		out["model"] = model
	}
	if usage, ok := fields["usage"].(map[string]any); ok {
		out["usage"] = responseFields(usage, "input_tokens", "output_tokens", "prompt_tokens", "completion_tokens",
			"total_tokens", "image_tokens", "schema_tokens", "state_tokens", "passes", "seconds", "search_units")
	}
	return out
}
