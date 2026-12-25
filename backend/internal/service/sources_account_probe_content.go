package service

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/tidwall/gjson"
)

const probeMaxTextParts = 64

type probeContentPart struct {
	text          strings.Builder
	added         bool
	delta         bool
	textDone      bool
	partDone      bool
	textDoneFrame string
	partDoneFrame string
}

func (p *probeContentPart) closed() bool { return p.textDone || p.partDone }

type probeContentMessage struct {
	responseID   string
	itemID       string
	outputIndex  int
	phase        string
	parts        []*probeContentPart
	runes        int
	sequence     int
	sequenceKind string
	sequencePart int64
	active       bool
	blocked      bool
	itemDone     bool
	reasoning    [probeMaxTextParts]probeReasoningSlot
	commentary   *probeContentMessage
}

func probeIndex(value gjson.Result) (int, bool) {
	index, err := strconv.Atoi(value.Raw)
	return index, err == nil && index >= 0 && index < probeMaxTextParts && strconv.Itoa(index) == value.Raw
}

func probeIsContentFrame(kind string, v gjson.Result) bool {
	switch kind {
	case "response.content_part.added", "response.content_part.done":
		return v.Get("part.type").Str != "reasoning_text"
	case "response.output_text.delta", "response.output_text.done":
		return true
	default:
		return false
	}
}

func probeIsContentSnapshot(kind string) bool {
	switch kind {
	case "response.output_text.done", "response.content_part.done", "response.output_item.done":
		return true
	default:
		return false
	}
}

func probeMultiPartSnapshot(kind string, v gjson.Result) bool {
	switch kind {
	case "response.output_item.done":
		item := v.Get("item")
		return item.Get("type").Str == "message" && item.Get("phase").Str != "commentary" && item.Get("content.#").Int() > 1
	case "response.completed", "response.done":
		output := v.Get("response.output")
		if !output.IsArray() || output.Get("#").Int() > probeMaxTextParts {
			return false
		}
		for _, item := range output.Array() {
			if item.Get("type").Str == "message" && item.Get("phase").Str != "commentary" && item.Get("content.#").Int() > 1 {
				return true
			}
		}
	}
	return false
}

// Track a candidate alongside the legacy parser. A second indexed text part
// opts into strict validation and can never fall back to a flat snapshot.
func (s *probeTextStream) scopedContent(kind string, v gjson.Result) (handled, done bool, code string) {
	p := &s.content
	if !p.active {
		part := v.Get("content_index")
		if (probeIsContentFrame(kind, v) && !s.commentary && v.Get("phase").Str != "commentary" &&
			part.Exists() && part.Raw != "0") || probeMultiPartSnapshot(kind, v) {
			p.active = true
			if p.blocked || p.itemID == "" {
				return true, false, s.conflict("content_identity")
			}
		}
	}
	if p.blocked {
		return false, false, ""
	}
	if p.active {
		if !probeAssistantText(v) {
			return true, false, s.conflict("content_identity")
		}
		switch kind {
		case "response.audio.done", "responsesapi.websocket_timing":
			done, code := s.consumeResponses(kind, v)
			return true, done, code
		}
	}
	stage := p.observe(kind, v, s)
	if stage != "" {
		if p.active {
			if stage == "response_too_large" {
				return true, false, stage
			}
			return true, false, s.conflict(stage)
		}
		p.blocked = true
		p.parts = nil
		return false, false, ""
	}
	if !p.active {
		return false, false, ""
	}
	return true, kind == "response.completed" || kind == "response.done", ""
}

func (p *probeContentMessage) observe(kind string, v gjson.Result, s *probeTextStream) string {
	if kind == "response.created" {
		if p.itemID != "" || !probeEmptyLifecycle(v.Get("response")) {
			return "content_identity"
		}
		p.responseID = v.Get("response.id").Str
	}
	if p.replayedOldPartSnapshot(kind, v) {
		return ""
	}
	if p.itemID != "" && !p.observeSequence(kind, v) {
		return "content_order"
	}
	if openAIStreamEventIsMetadata(kind) {
		if !probeEmptyLifecycle(v) || !probeEmptyLifecycle(v.Get("response")) {
			return "content_snapshot"
		}
		return ""
	}
	switch kind {
	case "response.output_item.added", "response.output_item.done":
		item := v.Get("item")
		index, ok := probeIndex(v.Get("output_index"))
		if !ok {
			return "content_identity"
		}
		if item.Get("type").Str == "reasoning" {
			return p.observeReasoningItem(kind, item, index)
		}
		if item.Get("phase").Str == "commentary" {
			return p.observeCommentary(kind, v, s.id, index)
		}
		if kind == "response.output_item.added" {
			phase := item.Get("phase")
			if p.itemID != "" || p.responseID == "" || p.responseID != s.id ||
				!probeMessageStart(item) || !probeAssistantText(item) ||
				(phase.Exists() && phase.Str != "final_answer") || item.Get("id").Str == "" {
				return "content_identity"
			}
			for i, slot := range p.reasoning {
				if slot.id != "" && (i >= index || slot.id == item.Get("id").Str) {
					return "content_identity"
				}
			}
			if c := p.commentary; c != nil && (!c.itemDone || c.outputIndex >= index || c.itemID == item.Get("id").Str) {
				return "content_identity"
			}
			p.itemID, p.outputIndex, p.phase = item.Get("id").Str, index, phase.Str
			p.sequence = -1
			if !p.observeSequence(kind, v) {
				return "content_order"
			}
			return ""
		}
		if index != p.outputIndex || !p.matchesItem(item) {
			return "content_item_done"
		}
		p.itemDone = true
	case "response.completed", "response.done":
		if !p.active {
			return ""
		}
		return p.complete(v.Get("response"), s)
	case "ping", "response.output_text.annotation.added":
		return ""
	default:
		if probeIsContentFrame(kind, v) {
			if p.itemID == "" && (s.commentary || v.Get("phase").Str == "commentary") {
				c := p.commentary
				if c == nil || !c.observeSequence(kind, v) {
					return "content_identity"
				}
				_, stage := c.observePart(kind, v)
				return stage
			}
			text, stage := p.observePart(kind, v)
			if stage == "" && p.active {
				s.markProbeFirstText(text)
			}
			return stage
		}
		if p.active && !strings.HasPrefix(kind, "response.reasoning") {
			return "content_event"
		}
	}
	return ""
}

// A relay can replay the original numbered snapshot after moving on to
// another block. Only the exact earlier payload can bypass sequence checking.
func (p *probeContentMessage) replayedOldPartSnapshot(kind string, v gjson.Result) bool {
	if kind != "response.output_text.done" && kind != "response.content_part.done" {
		return false
	}
	index, ok := probeIndex(v.Get("content_index"))
	sequence := v.Get("sequence_number")
	if !ok || index >= len(p.parts)-1 || p.itemDone || !p.matchesPartIdentity(v) ||
		!sequence.Exists() || sequence.Int() >= int64(p.sequence) {
		return false
	}
	part := p.parts[index]
	if kind == "response.output_text.done" {
		return part.textDoneFrame == v.Raw
	}
	return part.partDoneFrame == v.Raw
}

func (p *probeContentMessage) observeSequence(kind string, v gjson.Result) bool {
	if value := v.Get("sequence_number"); value.Exists() {
		seq, err := strconv.Atoi(value.Raw)
		part := v.Get("content_index").Int()
		if err != nil || seq < 0 || seq < p.sequence || (seq == p.sequence &&
			(kind != p.sequenceKind || part != p.sequencePart || !probeIsContentSnapshot(kind))) {
			return false
		}
		p.sequence, p.sequenceKind, p.sequencePart = seq, kind, part
	}
	return true
}

// A preceding commentary has its own identity and snapshots. It can be
// confirmed by item.done without separate part.done frames and never supplies
// text or timing to the final answer.
func (p *probeContentMessage) observeCommentary(kind string, v gjson.Result, responseID string, index int) string {
	item := v.Get("item")
	c := p.commentary
	if p.itemID != "" || p.responseID == "" || p.responseID != responseID {
		return "content_identity"
	}
	if kind == "response.output_item.added" {
		id := item.Get("id").Str
		if c != nil || id == "" || !probeMessageStart(item) || !probeAssistantText(item) {
			return "content_identity"
		}
		for i, slot := range p.reasoning {
			if slot.id != "" && (i == index || slot.id == id) {
				return "content_identity"
			}
		}
		c = &probeContentMessage{itemID: id, phase: "commentary", outputIndex: index, sequence: -1}
		p.commentary = c
		if !c.observeSequence(kind, v) {
			return "content_order"
		}
		return ""
	}
	if c == nil || index != c.outputIndex || !c.observeSequence(kind, v) || !c.matchesItem(item) {
		return "content_item_done"
	}
	c.itemDone = true
	return ""
}

func (p *probeContentMessage) observeReasoningItem(kind string, item gjson.Result, index int) string {
	id := item.Get("id").Str
	slot := &p.reasoning[index]
	if c := p.commentary; c != nil && (index == c.outputIndex || id == c.itemID) {
		return "content_identity"
	}
	if p.itemID != "" || id == "" || !probeAssistantText(item) ||
		slot.done || (slot.id != "" && (slot.id != id || kind == "response.output_item.added")) {
		return "content_identity"
	}
	slot.id, slot.done = id, kind == "response.output_item.done"
	return ""
}

func (p *probeContentMessage) matchesPartIdentity(v gjson.Result) bool {
	phase := v.Get("phase")
	return p.itemID != "" && v.Get("item_id").Str == p.itemID &&
		v.Get("output_index").Raw == strconv.Itoa(p.outputIndex) &&
		(!phase.Exists() || phase.Str == p.phase) && probeAssistantText(v)
}

func (p *probeContentMessage) observePart(kind string, v gjson.Result) (string, string) {
	index, ok := probeIndex(v.Get("content_index"))
	if p.itemDone || !ok || !p.matchesPartIdentity(v) {
		return "", "content_identity"
	}
	if index == len(p.parts) && (index == 0 || p.parts[index-1].closed()) {
		p.parts = append(p.parts, &probeContentPart{})
	}
	if index < len(p.parts)-1 {
		part := p.parts[index]
		var text gjson.Result
		switch {
		case kind == "response.output_text.done" && part.textDone:
			text = v.Get("text")
		case kind == "response.content_part.done" && part.partDone:
			block := v.Get("part")
			if block.Get("type").Str != "output_text" || !probeAssistantText(block) {
				return "", "content_snapshot"
			}
			text = block.Get("text")
		default:
			return "", "content_order"
		}
		if text.Type != gjson.String || text.Str != part.text.String() {
			return "", "content_snapshot"
		}
		return "", ""
	}
	if index != len(p.parts)-1 {
		return "", "content_order"
	}
	part := p.parts[index]
	switch kind {
	case "response.content_part.added", "response.content_part.done":
		block := v.Get("part")
		if block.Get("type").Str != "output_text" || !probeAssistantText(block) || block.Get("text").Type != gjson.String {
			return "", "content_snapshot"
		}
		if kind == "response.content_part.added" {
			if part.added || part.delta || part.closed() || block.Get("text").Str != "" {
				return "", "content_order"
			}
			part.added = true
			return "", ""
		}
		return p.snapshot(part, block.Get("text").Str, v.Raw, false)
	case "response.output_text.done":
		if (part.partDone && !part.textDone) || v.Get("text").Type != gjson.String {
			return "", "content_order"
		}
		return p.snapshot(part, v.Get("text").Str, v.Raw, true)
	default:
		if part.closed() || v.Get("delta").Type != gjson.String {
			return "", "content_order"
		}
		part.delta = true
		return p.appendText(part, v.Get("delta").Str)
	}
}

func (p *probeContentMessage) snapshot(part *probeContentPart, text, frame string, textDone bool) (string, string) {
	haveText := part.delta || part.closed()
	if textDone && !part.textDone {
		part.textDone = true
		part.textDoneFrame = frame
	}
	if !textDone && !part.partDone {
		part.partDone = true
		part.partDoneFrame = frame
	}
	if haveText {
		if part.text.String() != text {
			return "", "content_snapshot"
		}
		return "", ""
	}
	return p.appendText(part, text)
}

func (p *probeContentMessage) appendText(part *probeContentPart, text string) (string, string) {
	p.runes += utf8.RuneCountInString(text)
	if p.runes > probeMaxOutputRunes {
		return "", "response_too_large"
	}
	_, _ = part.text.WriteString(text)
	return text, ""
}

func (p *probeContentMessage) matchesItem(item gjson.Result) bool {
	content := item.Get("content")
	phase := item.Get("phase")
	if p.itemID == "" || item.Get("id").Str != p.itemID || item.Get("type").Str != "message" ||
		item.Get("role").Str != "assistant" || item.Get("status").Str != "completed" ||
		phase.Str != p.phase || (p.phase == "" && phase.Exists()) || !probeAssistantText(item) ||
		!content.IsArray() || len(p.parts) == 0 || content.Get("#").Int() != int64(len(p.parts)) {
		return false
	}
	for i, block := range content.Array() {
		part := p.parts[i]
		if (!part.closed() && (p.phase != "commentary" || !part.delta)) || block.Get("type").Str != "output_text" || !probeAssistantText(block) ||
			block.Get("text").Type != gjson.String || block.Get("text").Str != part.text.String() {
			return false
		}
	}
	return true
}

func (p *probeContentMessage) complete(response gjson.Result, s *probeTextStream) string {
	output := response.Get("output")
	if !p.itemDone || response.Get("id").Str != p.responseID || response.Get("status").Str != "completed" ||
		!probeAssistantText(response) || !output.IsArray() || output.Get("#").Int() != int64(p.outputIndex+1) {
		return "content_terminal"
	}
	items := output.Array()
	seen := map[string]bool{p.itemID: true}
	for i, item := range items[:p.outputIndex] {
		id := item.Get("id").Str
		if c := p.commentary; c != nil && i == c.outputIndex {
			if !c.itemDone || seen[id] || !c.matchesItem(item) {
				return "content_terminal"
			}
			seen[id] = true
			continue
		}
		if item.Get("type").Str != "reasoning" || id == "" || seen[id] || !probeAssistantText(item) ||
			(p.reasoning[i].id != "" && p.reasoning[i].id != id) {
			return "content_terminal"
		}
		seen[id] = true
	}
	if !p.matchesItem(items[p.outputIndex]) {
		return "content_terminal"
	}
	var answer strings.Builder
	for _, part := range p.parts {
		_, _ = answer.WriteString(part.text.String())
	}
	if summary := response.Get("output_text"); summary.Exists() &&
		(summary.Type != gjson.String || trimProbeAnswer(summary.Str) != trimProbeAnswer(answer.String())) {
		return "content_summary"
	}
	s.text.Reset()
	_, _ = s.text.WriteString(answer.String())
	return ""
}
