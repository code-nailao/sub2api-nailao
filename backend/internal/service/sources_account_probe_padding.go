package service

import (
	"strconv"
	"strings"

	"github.com/tidwall/gjson"
)

// A Responses relay can finish a separate, blank assistant message before
// emitting the final answer. This exception is not permission to append to a
// completed text part. Bind both messages to the same response and require
// the final output array to independently confirm the complete pair.
type probePaddingMessage struct {
	id          string
	closed      bool
	answerID    string
	answerIndex int
	answerDone  bool
	reasoning   [64]probeReasoningSlot
}

// A reasoning item may be reported at either boundary, both, or only in
// the terminal array. Keep only its identity and lifecycle, never its text.
type probeReasoningSlot struct {
	id   string
	done bool
}

func (p *probePaddingMessage) observeReasoning(kind string, v gjson.Result) bool {
	id := v.Get("item.id").Str
	fragment := strings.HasPrefix(kind, "response.reasoning")
	if fragment {
		if !v.Get("item_id").Exists() && !v.Get("output_index").Exists() {
			return true
		}
		id = v.Get("item_id").Str
	}
	index, err := strconv.Atoi(v.Get("output_index").Raw)
	if err != nil || index <= 0 || index >= len(p.reasoning)-1 || id == "" || id == p.id {
		return false
	}
	slot := &p.reasoning[index]
	added := kind == "response.output_item.added"
	if slot.done || (slot.id != "" && slot.id != id) || (added && slot.id != "") {
		return false
	}
	slot.id = id
	slot.done = kind == "response.output_item.done"
	return true
}

// Lifecycle metadata cannot establish another visible snapshot. Empty
// messages and reasoning carry no assistant answer.
func probeEmptyLifecycle(r gjson.Result) bool {
	if text := r.Get("output_text"); text.Type != gjson.Null && (text.Type != gjson.String || trimProbeAnswer(text.Str) != "") {
		return false
	}
	output := r.Get("output")
	if output.Type == gjson.Null {
		return true
	}
	if !output.IsArray() || output.Get("#").Int() > 64 {
		return false
	}
	for _, item := range output.Array() {
		if item.Get("type").Str == "reasoning" {
			continue
		}
		content := item.Get("content")
		if item.Get("type").Str != "message" || !content.IsArray() || content.Get("#").Int() > 64 {
			return false
		}
		for _, part := range content.Array() {
			if part.Get("type").Str != "output_text" || part.Get("text").Type != gjson.String || trimProbeAnswer(part.Get("text").Str) != "" {
				return false
			}
		}
	}
	return true
}

func probeMessageStart(item gjson.Result) bool {
	return item.Get("type").Str == "message" && item.Get("role").Str == "assistant" &&
		item.Get("status").Str == "in_progress" && item.Get("content").IsArray() && item.Get("content.#").Int() == 0
}

func probeItemFragment(v gjson.Result, id string, index int) bool {
	return v.Get("item_id").Str == id && v.Get("output_index").Raw == strconv.Itoa(index) && v.Get("content_index").Raw == "0"
}

func probeCompletedMessage(item gjson.Result, id, phase string) (string, bool) {
	if item.Get("id").Str != id || item.Get("status").Str != "completed" ||
		item.Get("role").Str != "assistant" || item.Get("phase").Str != phase ||
		(phase == "" && item.Get("phase").Exists()) || item.Get("content.#").Int() != 1 {
		return "", false
	}
	text, code := probeMessageText(item)
	return text, code == ""
}

// Disqualifying an unconfirmed candidate keeps the ordinary strict snapshot
// checks in place, including the protection for unscoped empty done events.
func (s *probeTextStream) checkMessageBoundary(kind string, v gjson.Result) bool {
	p := s.paddingMessage
	if p == nil {
		if kind == "response.output_item.added" && s.placeholder && !s.textDone && s.first == nil &&
			s.text.Len() == 0 && v.Get("output_index").Raw == "0" && !v.Get("item.phase").Exists() {
			if id := v.Get("item.id").Str; id != "" && s.id != "" {
				s.paddingMessage = &probePaddingMessage{id: id}
			}
		}
		return true
	}
	if openAIStreamEventIsMetadata(kind) && (!probeEmptyLifecycle(v) || !probeEmptyLifecycle(v.Get("response"))) {
		if p.answerID != "" {
			return false
		}
		s.paddingMessage = nil
		return true
	}
	if p.answerID != "" {
		return p.checkAnswer(kind, v)
	}
	if kind == "response.created" || s.first != nil || s.commentary {
		s.paddingMessage = nil
		return true
	}
	reasoningItem := (kind == "response.output_item.added" || kind == "response.output_item.done") && v.Get("item.type").Str == "reasoning"
	if (p.closed && reasoningItem) || strings.HasPrefix(kind, "response.reasoning") {
		if !p.observeReasoning(kind, v) {
			s.paddingMessage = nil
		}
		return true
	}
	switch kind {
	case "response.output_text.delta", "response.output_text.done", "response.content_part.added", "response.content_part.done":
		if p.closed || !probeItemFragment(v, p.id, 0) || v.Get("phase").Exists() ||
			(kind == "response.content_part.added" && trimProbeAnswer(v.Get("part.text").Str) != "") {
			s.paddingMessage = nil
		}
	case "response.output_item.done":
		item := v.Get("item")
		text, ok := probeCompletedMessage(item, p.id, "")
		if p.closed || !ok || v.Get("output_index").Raw != "0" || !s.textDone || !s.paddingDelta ||
			text == "" || trimProbeAnswer(text) != "" || trimProbeAnswer(s.text.String()) != "" {
			s.paddingMessage = nil
		} else {
			p.closed = true
		}
	case "response.output_item.added":
		item := v.Get("item")
		index, err := strconv.Atoi(v.Get("output_index").Raw)
		id := item.Get("id").Str
		if !p.closed || err != nil || index <= 0 || index >= len(p.reasoning) || id == "" || id == p.id ||
			!probeMessageStart(item) || item.Get("phase").Str != "final_answer" {
			s.paddingMessage = nil
			return true
		}
		for i, slot := range p.reasoning {
			if slot.id != "" && (slot.id == id || i >= index) {
				return false
			}
		}
		p.answerID, p.answerIndex = id, index
		s.text.Reset()
		s.textDone = false // Only a distinct item can start a fresh snapshot.
	}
	return true
}

func (p *probePaddingMessage) checkAnswer(kind string, v gjson.Result) bool {
	if strings.HasPrefix(kind, "response.reasoning") {
		return !v.Get("item_id").Exists() && !v.Get("output_index").Exists()
	}
	switch kind {
	case "response.created", "response.output_item.added":
		return false
	case "response.output_text.delta", "response.output_text.done", "response.content_part.added", "response.content_part.done":
		return !p.answerDone && probeItemFragment(v, p.answerID, p.answerIndex) &&
			(kind != "response.content_part.added" || trimProbeAnswer(v.Get("part.text").Str) == "") &&
			(!v.Get("phase").Exists() || v.Get("phase").Str == "final_answer")
	case "response.output_item.done":
		text, ok := probeCompletedMessage(v.Get("item"), p.answerID, "final_answer")
		if p.answerDone || !ok || trimProbeAnswer(text) == "" || v.Get("output_index").Raw != strconv.Itoa(p.answerIndex) {
			return false
		}
		p.answerDone = true
	case "response.completed", "response.done":
		output := v.Get("response.output")
		if !p.answerDone || v.Get("response.id").Str == "" || v.Get("response.status").Str != "completed" ||
			!output.IsArray() || output.Get("#").Int() != int64(p.answerIndex+1) {
			return false
		}
		items := output.Array()
		blank, ok := probeCompletedMessage(items[0], p.id, "")
		if !ok || blank == "" || trimProbeAnswer(blank) != "" {
			return false
		}
		seen := map[string]bool{p.id: true, p.answerID: true}
		for i := 1; i < p.answerIndex; i++ {
			id := items[i].Get("id").Str
			expected := p.reasoning[i].id
			if items[i].Get("type").Str != "reasoning" || seen[id] || (expected != "" && id != expected) {
				return false
			}
			if id != "" {
				seen[id] = true
			}
		}
		_, ok = probeCompletedMessage(items[p.answerIndex], p.answerID, "final_answer")
		return ok // completeResponses still compares all visible text and snapshots.
	}
	return true
}
