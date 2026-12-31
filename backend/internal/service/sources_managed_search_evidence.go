package service

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"io"
	"maps"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/requestmodel"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// ManagedSearchEvidence describes native web search for one Responses turn.
// A declaration is never proof of execution. Only a complete snapshot can
// report a count, including an explicit zero.
type ManagedSearchEvidence struct {
	Declared       bool `json:"declared"`
	CompletedCalls *int `json:"completed_calls,omitempty"`
	Complete       bool `json:"complete"`
}

func (e *ManagedSearchEvidence) valid() bool {
	if e.CompletedCalls == nil {
		return !e.Complete
	}
	return e.Complete && *e.CompletedCalls >= 0 && *e.CompletedCalls <= maxManagedSearchItems
}

const (
	maxManagedSearchItems = 256
	maxManagedSearchFrame = 1 << 20
)

type searchItemState uint8

const (
	searchPending searchItemState = iota + 1
	searchCompleted
	searchFailed
)

// Digests are for matching within this attempt only. Neither the transient
// sets nor any slices of a request or an SSE frame reach the pricing record.
type searchItemSet map[[sha256.Size]byte]searchItemState

type managedSearchObserver struct {
	declared, observed, uncertain bool
	responseID                    [sha256.Size]byte
	history, events, final        searchItemSet
}

func managedSearchDeclared(tools gjson.Result) bool {
	if !tools.IsArray() {
		return false
	}
	found := false
	tools.ForEach(func(_, tool gjson.Result) bool {
		switch tool.Get("type").Str {
		case "web_search", "web_search_preview", "web_search_preview_2025_03_11", "web_search_2025_08_26":
			found = true
		}
		return !found
	})
	return found
}

func beginManagedSearch(c *gin.Context, body []byte) *managedSearchObserver {
	o := upstreamResponseModelObserverFromContext(c)
	if o == nil {
		o = beginUpstreamResponseModelObservation(c)
	}
	m := &managedSearchObserver{}
	o.managedSearch = m
	if !bytes.Contains(body, []byte("web_search")) && !bytes.Contains(body, []byte(`\u`)) {
		return m
	}
	request := parseRawJSONView(body)
	m.declared = managedSearchDeclared(request.Get("tools"))
	if input := request.Get("input"); input.IsArray() {
		input.ForEach(func(_, item gjson.Result) bool {
			switch item.Get("type").Str {
			case openAIAdditionalToolsItemType:
				m.declared = m.declared || managedSearchDeclared(item.Get("tools"))
			case openAIWebSearchCallItemType:
				if key, ok := searchIdentity(item.Get("id")); ok {
					if m.history == nil {
						m.history = make(searchItemSet)
					}
					if len(m.history) >= maxManagedSearchItems && m.history[key] == 0 {
						m.uncertain = true
						return false
					}
					m.history[key] = searchPending
				}
			}
			return true
		})
	}
	return m
}

func searchIdentity(id gjson.Result) ([sha256.Size]byte, bool) {
	if id.Type != gjson.String || id.Str == "" || len(id.Str) > 256 || strings.TrimSpace(id.Str) != id.Str {
		return [sha256.Size]byte{}, false
	}
	return sha256.Sum256(streamEventBytes(id.Str)), true
}

func (m *managedSearchObserver) matchResponse(id gjson.Result) {
	if !id.Exists() {
		return
	}
	key, ok := searchIdentity(id)
	if !ok || (m.responseID != [sha256.Size]byte{} && m.responseID != key) {
		m.uncertain = true
		return
	}
	m.responseID = key
}

// Look for both reference names together. Quotes are much more common
// than the first letter of these keys. Bound false starts for dense input
// and keep escaped spellings on the original decoding path.
func managedFrameMayReference(data []byte) bool {
	// On large frames the identity may be the first field. Do not scan
	// the entire trailing output for escapes before checking it.
	if len(data) > 1024 {
		return bytes.Contains(data, []byte(`"response_id"`)) ||
			bytes.Contains(data, []byte(`"response"`)) || bytes.Contains(data, []byte(`\u`))
	}
	if bytes.IndexByte(data, '\\') >= 0 && bytes.Contains(data, []byte(`\u`)) {
		return true
	}
	for range 8 {
		if len(data) < len(`"response"`) {
			return false
		}
		// Starting at byte one leaves room for the opening quote at i.
		i := bytes.IndexByte(data[1:], 'r')
		if i < 0 {
			return false
		}
		if data[i] == '"' && (bytes.HasPrefix(data[i:], []byte(`"response_id"`)) || bytes.HasPrefix(data[i:], []byte(`"response"`))) {
			return true
		}
		data = data[i+1:]
	}
	return bytes.Contains(data, []byte(`"response_id"`)) || bytes.Contains(data, []byte(`"response"`))
}

// Most token deltas have no response identity. Inspect only the envelope
// when a reference may be present, without decoding text or tool arguments.
// ForEach exposes repeated keys, including escaped spellings, unlike Get.
func (m *managedSearchObserver) observeReference(data []byte) {
	if m.uncertain || !managedFrameMayReference(data) {
		return
	}
	if len(data) > maxManagedSearchFrame {
		m.uncertain = true
		return
	}
	var seenID, seenResponse bool
	parseRawJSONView(data).ForEach(func(key, value gjson.Result) bool {
		switch key.Str {
		case "response_id":
			if seenID {
				m.uncertain = true
				return false
			}
			seenID = true
			m.matchResponse(value)
		case "response":
			if seenResponse || !value.IsObject() || hasDuplicateJSONObjectKeys(value) {
				m.uncertain = true
				return false
			}
			seenResponse = true
			m.matchResponse(value.Get("id"))
		}
		return !m.uncertain
	})
}

func (m *managedSearchObserver) record(set *searchItemSet, id gjson.Result, state searchItemState) {
	m.observed = true
	key, ok := searchIdentity(id)
	if !ok || state == 0 || m.history[key] != 0 {
		m.uncertain = true
		return
	}
	if *set == nil {
		*set = make(searchItemSet)
	}
	if prior := (*set)[key]; prior != 0 && prior != searchPending {
		if state != searchPending && prior != state {
			m.uncertain = true
		}
		return
	}
	if len(*set) >= maxManagedSearchItems && (*set)[key] == 0 {
		m.uncertain = true
		return
	}
	(*set)[key] = state
}

func (m *managedSearchObserver) item(set *searchItemSet, item gjson.Result, added bool) {
	if item.Get("type").Str != openAIWebSearchCallItemType {
		return
	}
	state := searchItemState(0)
	if added {
		state = searchPending
	} else {
		switch item.Get("status").Str {
		case "completed":
			if item.Get("error").Type == gjson.Null {
				state = searchCompleted
			}
		case "failed", "canceled", "cancelled":
			state = searchFailed
		}
	}
	m.record(set, item.Get("id"), state)
}

func (m *managedSearchObserver) output(items gjson.Result) searchItemSet {
	if !items.IsArray() {
		m.uncertain = true
		return nil
	}
	set := make(searchItemSet)
	items.ForEach(func(_, item gjson.Result) bool {
		if !item.IsObject() || item.Get("type").Str == "" {
			m.uncertain = true
			return false
		}
		m.item(&set, item, false)
		return !m.uncertain
	})
	return set
}

// Buffering an adapted body cannot recover its original framing.
func (m *managedSearchObserver) checkBufferedSource(source io.Reader) {
	if m != nil && untrustedResponsesFraming(source) {
		m.uncertain = true
	}
}

// Buffered SSE is delivered as JSON and has no stream_usage record. Apply
// the same terminal validation before accepting its upstream search facts.
func (o *upstreamResponseModelObserver) observeBufferedResponsesFrame(name, event string, data []byte, trusted bool) {
	if m := o.managedSearch; m != nil && !m.uncertain {
		var verdict StreamUsageEvidence
		if trusted {
			verdict.responsesFrame(event, name, openAIWSPayloadStringView(data))
		}
		if !trusted || (verdict.EndReason != "" && verdict.EndReason != "completed") ||
			(sourcesResponsesCompletion(event) && !sourcesResponsesCompletion(verdict.TerminalEvent)) {
			m.uncertain = true
		}
	}
	o.observeResponsesFrame(name, event, data)
}

// The wire parser prefers the payload type. A conflicting protocol event
// name must not turn a failed or partial response into confirmed searches.
func (o *upstreamResponseModelObserver) observeResponsesFrame(name, event string, data []byte) {
	o.observeManagedFrame(name, event, data)
	o.ObserveOpenAI(data, event)
}

func (o *upstreamResponseModelObserver) observeManagedFrame(name, event string, data []byte) {
	if m := o.managedSearch; m != nil {
		name = strings.TrimSpace(name)
		if name != event && (name == "error" || strings.HasPrefix(name, "response.")) {
			m.uncertain = true
		}
		if event != "" && event != "response" {
			m.observe(data, event)
		} else {
			m.observeReference(data)
		}
		// A conflicting response can still reveal that an undeclared search
		// was present. Report unknown without merging any of its items.
		if m.uncertain && !m.declared && !m.observed && sourcesResponsesCompletion(event) && len(data) <= maxManagedSearchFrame &&
			(bytes.Contains(data, []byte(openAIWebSearchCallItemType)) || bytes.Contains(data, []byte(`\u`))) {
			root := parseRawJSONView(data)
			m.observed = root.Get(`response.output.#(type=="web_search_call")`).Exists() || root.Get(`output.#(type=="web_search_call")`).Exists()
		}
	}
}

func (m *managedSearchObserver) observe(data []byte, event string) {
	if m.uncertain {
		return
	}
	switch event {
	case "response.created", "response.queued", "response.in_progress":
		// Bind identity even before the first search. Never count snapshot history.
	case "response.output_item.added", "response.output_item.done",
		"response.web_search_call.completed", "response.web_search_call.failed",
		"response.web_search_call.in_progress", "response.web_search_call.searching",
		"response.completed", "response.done", "", "response":
		if !m.observed && !m.declared && !strings.HasPrefix(event, "response.web_search_call.") &&
			!bytes.Contains(data, []byte("web_search")) && !bytes.Contains(data, []byte(`\u`)) {
			// An unrelated first terminal cannot be replaced by a later turn.
			if sourcesResponsesCompletion(event) {
				m.uncertain = true
			} else {
				m.observeReference(data)
			}
			return
		}
	case "response.failed", "response.incomplete", "response.cancelled", "response.canceled", "error":
		m.uncertain = true
		return
	default:
		m.observeReference(data)
		return
	}
	if len(data) > maxManagedSearchFrame || !json.Valid(data) {
		m.uncertain = true
		return
	}
	if _, duplicate := requestmodel.ConflictingField("", data); duplicate {
		m.uncertain = true
		return
	}
	root := parseRawJSONView(data)
	m.matchResponse(root.Get("response_id"))
	if response := root.Get("response"); response.Exists() {
		if !response.IsObject() {
			m.uncertain = true
			return
		}
		m.matchResponse(response.Get("id"))
	}
	if m.uncertain {
		return
	}
	switch event {
	case "response.created", "response.queued", "response.in_progress":
		return
	case "response.output_item.added", "response.output_item.done":
		item := root.Get("item")
		if id := root.Get("item_id"); id.Exists() && item.Get("type").Str == openAIWebSearchCallItemType && id.Str != item.Get("id").Str {
			m.uncertain = true
		}
		m.item(&m.events, item, event == "response.output_item.added")
	case "response.web_search_call.completed":
		if status := root.Get("status"); (status.Exists() && status.Str != "completed") || root.Get("error").Type != gjson.Null {
			m.uncertain = true
		}
		m.record(&m.events, root.Get("item_id"), searchCompleted)
	case "response.web_search_call.failed":
		m.record(&m.events, root.Get("item_id"), searchFailed)
	case "response.web_search_call.in_progress", "response.web_search_call.searching":
		m.record(&m.events, root.Get("item_id"), searchPending)
	default:
		m.finish(root)
	}
}

func (m *managedSearchObserver) finish(root gjson.Result) {
	response := root.Get("response")
	wrapped := response.Exists()
	if !wrapped {
		response = root
		m.matchResponse(response.Get("id"))
	}
	// A prior ID cannot fill in for a missing identity on the final snapshot.
	if m.responseID != [sha256.Size]byte{} && !response.Get("id").Exists() && !root.Get("response_id").Exists() {
		m.uncertain = true
		return
	}
	if m.uncertain || response.Get("status").Str != "completed" || response.Get("error").Type != gjson.Null ||
		response.Get("incomplete_details").Type != gjson.Null || root.Get("incomplete_details").Type != gjson.Null ||
		root.Get("error").Type != gjson.Null || (root.Get("status").Exists() && root.Get("status").Str != "completed") {
		m.uncertain = true
		return
	}
	current := m.output(response.Get("output"))
	if wrapped {
		if outer := root.Get("output"); outer.Exists() && !maps.Equal(current, m.output(outer)) {
			m.uncertain = true
		}
		m.checkReportedCount(root, current)
	}
	if m.final != nil && !maps.Equal(current, m.final) {
		m.uncertain = true
	}
	m.checkReportedCount(response, current)
	m.final = current
}

// An explicit web-search total can disprove a snapshot. Never substitute
// it for the completed items or add other tool categories.
func (m *managedSearchObserver) checkReportedCount(response gjson.Result, current searchItemSet) {
	if reported := response.Get("usage.server_side_tool_usage_details.web_search_calls"); reported.Exists() {
		m.observed = true
		n, err := strconv.ParseUint(reported.Raw, 10, 16)
		if err != nil || int(n) != current.completed() {
			m.uncertain = true
		}
	}
}

func (set searchItemSet) completed() int {
	count := 0
	for _, state := range set {
		if state == searchCompleted {
			count++
		}
	}
	return count
}

// A live parser can meter the data line before it receives the separator.
// The final stream snapshot, not the presence of tokens, confirms dispatch.
func (m *managedSearchObserver) responseEvidence(stream bool, facts *StreamUsageEvidence) *ManagedSearchEvidence {
	e := m.evidence()
	if stream && e != nil && (facts == nil || facts.Protocol != "responses" ||
		facts.EndReason != "completed" || !sourcesResponsesCompletion(facts.TerminalEvent)) {
		e.Complete, e.CompletedCalls = false, nil
	}
	return e
}

func (m *managedSearchObserver) evidence() *ManagedSearchEvidence {
	if m == nil || (!m.declared && !m.observed) {
		return nil
	}
	e := &ManagedSearchEvidence{Declared: m.declared}
	if m.uncertain || m.final == nil {
		return e
	}
	for key, state := range m.events {
		if final, ok := m.final[key]; !ok || (state != searchPending && final != state) {
			return e
		}
	}
	n := m.final.completed()
	e.CompletedCalls = &n
	e.Complete = true
	return e
}
