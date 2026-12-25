package service

import "github.com/tidwall/gjson"

// Called only on validated usage envelopes. Neither transport completion
// nor the presence of billable usage establishes a successful text result.
func automationTextTerminal(body []byte) bool {
	root := gjson.ParseBytes(body)
	if root.Get("error").Exists() && root.Get("error").Type != gjson.Null {
		return false
	}
	switch root.Get("type").String() {
	case "response.completed", "response.done":
		root = root.Get("response")
	case "":
		if root.Get("object").String() == "chat.completion" {
			choices := root.Get("choices").Array()
			if len(choices) == 0 {
				return false
			}
			for _, choice := range choices {
				if choice.Get("finish_reason").String() != "stop" || choice.Get("message.content").Type != gjson.String || choice.Get("message.content").String() == "" {
					return false
				}
			}
			return true
		}
	default:
		return false
	}
	if root.Get("status").String() != "completed" || root.Get("error").Type != gjson.Null {
		return false
	}
	for _, item := range root.Get("output").Array() {
		if item.Get("type").String() != "message" {
			continue
		}
		for _, part := range item.Get("content").Array() {
			if part.Get("type").String() == "output_text" && part.Get("text").Type == gjson.String && part.Get("text").String() != "" {
				return true
			}
		}
	}
	return false
}
