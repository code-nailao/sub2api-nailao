package service

import (
	"bytes"
	"io"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics/timing"
	"github.com/tidwall/gjson"
)

// Compare inside the gateway while the selected account is in scope. Never
// retain credentials or a callback over the account in diagnostic state.
func checkedResultDigest(account *Account, id string) string {
	if account == nil || account.ID <= 0 || id == "" || len(id) > 128 {
		return ""
	}
	for _, key := range [...]string{"api_key", "access_token", "refresh_token", "id_token", "client_secret"} {
		if secret := strings.TrimSpace(account.GetCredential(key)); secret != "" && strings.Contains(id, secret) {
			return ""
		}
	}
	return timing.ResultIDDigest(id)
}

func observedAliasValue(value gjson.Result) bool {
	return value.Type != gjson.Null && (value.Type != gjson.String || value.Str != "")
}

// Only message-bearing events use item_id as assistant message evidence.
// Tool calls, reasoning and other output items have independent identifiers.
func messageAliasEvent(event string, root gjson.Result) bool {
	switch event {
	case "response.output_text.delta", "response.output_text.done", "response.output_text.annotation.added",
		"response.refusal.delta", "response.refusal.done", "response.audio.delta", "response.audio.done",
		"response.audio_transcript.delta", "response.audio_transcript.done",
		"response.output_audio.delta", "response.output_audio.done",
		"response.output_audio_transcript.delta", "response.output_audio_transcript.done":
		return true
	case "response.content_part.added", "response.content_part.done":
		switch root.Get("part.type").Str {
		case "", "output_text", "refusal", "output_audio", "audio":
			return true
		}
	case "response.output_item.added", "response.output_item.done":
		return root.Get("item.type").Str == "message" && root.Get("item.role").Str == "assistant"
	}
	return false
}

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
func observeAliasEvent(a *timing.ResultAliases, account *Account, event, header string, data []byte) {
	if a == nil || !a.BeginData() {
		return
	}
	if header != "" && header != "message" && header != event {
		a.Reject()
		return
	}
	switch event {
	case "response.completed", "response.done":
		return // checked on the original terminal view
	case "response.failed", "response.incomplete", "response.cancelled", "response.canceled", "error":
		a.Reject()
		return
	case "response.created", "response.queued", "response.in_progress", "response.output_item.added", "response.output_item.done":
		// These frames also carry nested response or item identities.
	default:
		if !strings.HasPrefix(event, "response.") {
			return
		}
		// Avoid parsing ordinary deltas without identifiers. Escaped JSON
		// member names still need the structural check below.
		if len(data) <= maxTimingFrameBytes && !bytes.Contains(data, []byte(`"response_id"`)) &&
			!bytes.Contains(data, []byte(`"item_id"`)) && !bytes.Contains(data, []byte(`\u`)) {
			return
		}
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
	if id := root.Get("response_id"); observedAliasValue(id) {
		a.ObserveResponse(checkedResultDigest(account, id.Str))
	}
	if id := root.Get("item_id"); observedAliasValue(id) && messageAliasEvent(event, root) {
		a.ObserveMessage(checkedResultDigest(account, id.Str))
	}
	if response := root.Get("response"); response.Exists() {
		if !response.IsObject() || hasDuplicateJSONObjectKeys(response) {
			a.Reject()
			return
		}
		if id := response.Get("id"); observedAliasValue(id) {
			a.ObserveResponse(checkedResultDigest(account, id.Str))
		}
	}
	if event == "response.output_item.added" || event == "response.output_item.done" {
		observeAssistantID(a, account, root.Get("item"), false)
	}
}

func observeAssistantID(a *timing.ResultAliases, account *Account, item gjson.Result, final bool) bool {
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
	if final || observedAliasValue(id) {
		a.ObserveMessage(checkedResultDigest(account, id.Str))
	}
	return id.Str != ""
}

// Use the timing parser's original validated JSON view. Never look inside
// input, metadata, tool results, free text or previously supplied messages.
func observeTerminalAliases(a *timing.ResultAliases, account *Account, event string, root, reply gjson.Result) {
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
		if id := root.Get("response_id"); observedAliasValue(id) {
			a.ObserveResponse(checkedResultDigest(account, id.Str))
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
			if observeAssistantID(a, account, item, true) {
				hasMessage = true
			}
			return true
		})
	}
	a.Terminal(checkedResultDigest(account, reply.Get("id").Str), hasMessage, stream)
}
