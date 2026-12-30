package service

import (
	"io"

	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics/timing"
	"github.com/tidwall/gjson"
)

func dispatchAliasEvent(a *timing.ResultAliases, scanner *openAISSEJSONDocumentScanner, body io.Reader) {
	if a == nil {
		return
	}
	// Both the document repairer and the client-tool adapter can insert
	// blank lines. Neither is an independent upstream terminal boundary.
	if _, rewritten := body.(*responsesClientToolStreamBody); rewritten || scanner.repaired.Load() {
		a.Reject()
		return
	}
	a.Dispatch()
}

// Only the upstream event, before normalization or output reconstruction,
// may corroborate or contradict the IDs in the completed response.
func observeAliasEvent(a *timing.ResultAliases, event, header string, data []byte) {
	if a == nil || !a.BeginData() {
		return
	}
	if header != "" && header != "message" && header != event {
		a.Reject()
		return
	}
	switch event {
	case "response.created", "response.queued", "response.in_progress",
		"response.output_item.added", "response.output_item.done":
	case "response.failed", "response.incomplete", "response.cancelled", "response.canceled", "error":
		a.Reject()
		return
	default:
		return
	}
	if len(data) > maxTimingFrameBytes || !gjson.ValidBytes(data) {
		a.Reject()
		return
	}
	root := parseRawJSONView(data)
	if !root.IsObject() || hasDuplicateJSONObjectKeys(root) {
		a.Reject()
		return
	}
	if id := root.Get("response_id"); id.Exists() {
		a.ObserveResponse(id.Str)
	}
	if response := root.Get("response"); response.Exists() {
		if !response.IsObject() || hasDuplicateJSONObjectKeys(response) {
			a.Reject()
			return
		}
		if id := response.Get("id"); id.Exists() {
			a.ObserveResponse(id.Str)
		}
	}
	if event == "response.output_item.added" || event == "response.output_item.done" {
		observeAssistantID(a, root.Get("item"), false)
	}
}

func observeAssistantID(a *timing.ResultAliases, item gjson.Result, final bool) bool {
	if !item.IsObject() || hasDuplicateJSONObjectKeys(item) {
		a.ObserveMessage("")
		return false
	}
	if item.Get("type").Str != "message" || item.Get("role").Str != "assistant" {
		return false
	}
	status := item.Get("status")
	if final && status.Exists() && status.Str != "completed" {
		a.ObserveMessage("")
		return false
	}
	id := item.Get("id")
	if final || id.Exists() {
		a.ObserveMessage(id.Str)
	}
	return id.Str != ""
}

// Use the timing parser's original validated JSON view. Never look inside
// input, metadata, tool results, free text or previously supplied messages.
func observeTerminalAliases(a *timing.ResultAliases, event string, root, reply gjson.Result) {
	if a == nil {
		return
	}
	stream := event != "json"
	if !root.IsObject() || !reply.IsObject() || hasDuplicateJSONObjectKeys(root) ||
		reply.Get("status").Str != "completed" || reply.Get("incomplete_details").Type != gjson.Null ||
		root.Get("incomplete_details").Type != gjson.Null {
		a.Reject()
		return
	}
	if stream {
		if !sourcesResponsesCompletion(event) || !root.Get("response").IsObject() || hasDuplicateJSONObjectKeys(reply) ||
			(root.Get("type").Exists() && root.Get("type").Str != event) ||
			(root.Get("status").Exists() && root.Get("status").Str != "completed") {
			a.Reject()
			return
		}
		if id := root.Get("response_id"); id.Exists() {
			a.ObserveResponse(id.Str)
		}
	} else if root.Get("response").Exists() || root.Get("type").Exists() {
		a.Reject()
		return
	}
	if object := reply.Get("object"); object.Exists() && object.Str != "response" {
		a.Reject()
		return
	}
	hasMessage := false
	output := reply.Get("output")
	if output.IsArray() {
		output.ForEach(func(_, item gjson.Result) bool {
			if observeAssistantID(a, item, true) {
				hasMessage = true
			}
			return true
		})
	}
	a.Terminal(reply.Get("id").Str, hasMessage, stream)
}
