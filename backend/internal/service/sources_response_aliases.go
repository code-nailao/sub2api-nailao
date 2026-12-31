package service

import (
	"bufio"
	"bytes"
	"io"
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics/timing"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// This scope lives only in the original HTTP parser. A refreshed bearer
// can differ from the credential on the scheduler's account snapshot.
type responseAliasScope struct {
	account           *Account
	clientKey, bearer string
	attempt           *timing.ResultAliases
	response, message verifiedStreamID
}

// Two positive results at most, owned only by this HTTP parser. Clone the
// bounded identifier so no frame or scanner buffer is retained. Neither
// these comparisons nor any raw value are handed to the timing recorder.
type verifiedStreamID struct{ value, digest string }

func newResponseAliasScope(aliases *timing.ResultAliases, c *gin.Context, account *Account, resp *http.Response) *responseAliasScope {
	if account == nil || !aliases.ForAccount(account.ID) {
		return nil
	}
	scope := &responseAliasScope{account: account, attempt: aliases}
	if c != nil {
		if key := getAPIKeyFromContext(c); key != nil {
			scope.clientKey = strings.TrimSpace(key.Key)
		}
	}
	if resp != nil && resp.Request != nil {
		scheme, token, ok := strings.Cut(resp.Request.Header.Get("Authorization"), " ")
		if ok && strings.EqualFold(scheme, "Bearer") {
			scope.bearer = strings.TrimSpace(token)
		}
	}
	return scope
}

func (scope *responseAliasScope) digest(id string) string {
	if !scope.allows(id) {
		return ""
	}
	return checkedResultDigest(scope.account, id)
}

func (scope *responseAliasScope) allows(id string) bool {
	return scope != nil && len(id) <= 128 &&
		(scope.clientKey == "" || !strings.Contains(id, scope.clientKey)) &&
		(scope.bearer == "" || !strings.Contains(id, scope.bearer))
}

// Reuse only the pure validation and typed digest of a byte-identical ID.
// Check current credentials on every occurrence, including hits. A new
// value always takes the full path and reaches the original conflict logic.
func (scope *responseAliasScope) streamDigest(a *timing.ResultAliases, id string, message bool) string {
	if !scope.allows(id) || !resultIDAllowed(scope.account, id) {
		return ""
	}
	if scope.attempt == nil {
		return timing.ResultIDDigest(id)
	}
	if scope.attempt != a || !a.ForAccount(scope.account.ID) {
		return ""
	}
	slot := &scope.response
	if message {
		slot = &scope.message
	}
	if slot.value == id {
		return slot.digest
	}
	digest := timing.ResultIDDigest(id)
	if digest != "" && slot.value == "" {
		*slot = verifiedStreamID{value: strings.Clone(id), digest: digest}
	}
	return digest
}

// Compare inside the gateway while the selected account is in scope. Never
// retain credentials or a callback over the account in diagnostic state.
func checkedResultDigest(account *Account, id string) string {
	if !resultIDAllowed(account, id) {
		return ""
	}
	return timing.ResultIDDigest(id)
}

func resultIDAllowed(account *Account, id string) bool {
	if account == nil || account.ID <= 0 || id == "" || len(id) > 128 {
		return false
	}
	for _, key := range [...]string{"api_key", "access_token", "refresh_token", "id_token", "client_secret"} {
		if secret := strings.TrimSpace(account.GetCredential(key)); secret != "" && strings.Contains(id, secret) {
			return false
		}
	}
	return true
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

// Check physical fields before the compatibility parser overwrites the event
// name. Only evidence is rejected, never the gateway's line or payload.
type aliasSSEFrame struct {
	name, data        bool
	terminal, content bool
}

func (f *aliasSSEFrame) accept(line string) bool {
	if line == "" {
		// Compatibility parsers can skip named terminals without data.
		// Treat one as contradictory even if it never emits a callback.
		valid := !f.terminal || f.content
		*f = aliasSSEFrame{}
		return valid
	}
	if len(line) > maxTimingFrameBytes || strings.IndexByte(line, '\r') >= 0 {
		return false
	}
	if line[0] == ':' {
		return true
	}
	field, value, colon := strings.Cut(line, ":")
	switch field {
	case "event":
		if !colon || f.name || f.data || strings.TrimSpace(value) == "" {
			return false
		}
		f.name = true
		f.terminal = openAIStreamEventTypeIsTerminal(value)
	case "data":
		if !colon {
			return false
		}
		f.data = true
		if f.terminal {
			data := strings.TrimSpace(value)
			if data == "[DONE]" {
				return false
			}
			f.content = f.content || data != ""
		}
	default:
		// A misspelled event field must not hide a contradictory name.
		return !strings.EqualFold(strings.TrimSpace(field), "event")
	}
	return true
}

// bufio.ScanLines removes the trailing CR even at EOF. Inspect the consumed
// bytes as well as the token so a lone CR cannot certify a blank line. Only
// the scanner goroutine owns frame. The consumer reads the atomic verdict.
func newAliasAwareSSEScanner(scanner *bufio.Scanner, next bufio.SplitFunc, enabled bool) *openAISSEJSONDocumentScanner {
	documents := newOpenAISSEJSONDocumentScanner(scanner)
	if !enabled {
		scanner.Split(next)
		return documents
	}
	var frame aliasSSEFrame
	scanner.Split(func(data []byte, atEOF bool) (int, []byte, error) {
		n, token, err := next(data, atEOF)
		if token != nil && (n == 0 || data[n-1] != '\n' || !frame.accept(openAIWSPayloadStringView(token))) {
			documents.unsafeAliasBoundary.Store(true)
		}
		return n, token, err
	})
	return documents
}

func dispatchAliasEvent(a *timing.ResultAliases, scanner *openAISSEJSONDocumentScanner, body io.Reader) {
	if a == nil {
		return
	}
	// Adapters can insert blank lines or collapse multiple event fields.
	// This applies equally to streaming and to SSE buffered for JSON output.
	switch body.(type) {
	case *responsesClientToolStreamBody, *toolLimitSSEBody:
		a.Reject()
		return
	}
	if scanner != nil && scanner.unsafeAliasBoundary.Load() {
		a.Reject()
		return
	}
	a.Dispatch()
}

// A plain delta has passed the stream parser's UTF-8, JSON, type,
// unique-key and field checks. Preserve the SSE and evidence boundaries.
func observeStreamAliases(a *timing.ResultAliases, scope *responseAliasScope, event, header string, data []byte, plain bool, ids streamDeltaIDs) {
	if !plain || (event != "response.output_text.delta" && event != "response.reasoning_summary_text.delta") {
		observeAliasEvent(a, scope, event, header, data)
		return
	}
	if a == nil || !a.BeginData() {
		return
	}
	if len(data) > maxTimingFrameBytes || (header != "" && header != "message" && header != event) {
		a.Reject()
		return
	}
	if ids.response != "" {
		a.ObserveResponse(scope.streamDigest(a, ids.response, false))
	}
	if ids.item != "" && messageAliasEvent(event, gjson.Result{}) {
		a.ObserveMessage(scope.streamDigest(a, ids.item, true))
	}
}

// Only the upstream event, before normalization or output reconstruction,
// may corroborate or contradict the IDs in the completed response.
func observeAliasEvent(a *timing.ResultAliases, scope *responseAliasScope, event, header string, data []byte) {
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
		a.ObserveResponse(scope.streamDigest(a, id.Str, false))
	}
	if id := root.Get("item_id"); observedAliasValue(id) && messageAliasEvent(event, root) {
		a.ObserveMessage(scope.streamDigest(a, id.Str, true))
	}
	if response := root.Get("response"); response.Exists() {
		if !response.IsObject() || hasDuplicateJSONObjectKeys(response) {
			a.Reject()
			return
		}
		if id := response.Get("id"); observedAliasValue(id) {
			a.ObserveResponse(scope.streamDigest(a, id.Str, false))
		}
	}
	if event == "response.output_item.added" || event == "response.output_item.done" {
		observeAssistantID(a, scope, root.Get("item"), false)
	}
}

func observeAssistantID(a *timing.ResultAliases, scope *responseAliasScope, item gjson.Result, final bool) bool {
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
		a.ObserveMessage(scope.digest(id.Str))
	}
	return id.Str != ""
}

// Use the timing parser's original validated JSON view. Never look inside
// input, metadata, tool results, free text or previously supplied messages.
func observeTerminalAliases(a *timing.ResultAliases, scope *responseAliasScope, event string, root, reply gjson.Result) {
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
			a.ObserveResponse(scope.digest(id.Str))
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
			if observeAssistantID(a, scope, item, true) {
				if hasMessage {
					// A repeated item is not proof of a unique terminal message.
					a.ObserveMessage("")
				}
				hasMessage = true
			}
			return true
		})
	}
	a.Terminal(scope.digest(reply.Get("id").Str), hasMessage, stream)
}
