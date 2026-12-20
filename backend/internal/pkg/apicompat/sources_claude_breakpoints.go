package apicompat

import (
	"encoding/json"
	"strings"

	"github.com/tidwall/gjson"
)

// ClaudeCacheBreakpoints is local to one OpenAI → Messages conversion. Keep
// provider-only metadata out of the shared Chat and Responses wire types.
// An empty TTL disables markers while retaining assistant input_text.
type ClaudeCacheBreakpoints struct {
	TTL string
	// A later implicit breakpoint would also cache an earlier excluded part.
	// Keep only client-selected boundaries if any block explicitly opts out.
	SkipAutomatic bool
	chat          []gjson.Result
	items         map[int]claudeCacheItem
}

type claudeCacheItem struct {
	end      *AnthropicCacheControl
	parts    map[int]*AnthropicCacheControl
	textEnds []claudeTextEnd
}

type claudeTextEnd struct {
	end     int
	control *AnthropicCacheControl
}

// ExplicitControl accepts native block settings and the OpenAI breakpoint
// syntax. OpenAI-only lifetimes do not imply a longer Anthropic cache write.
func (b *ClaudeCacheBreakpoints) ExplicitControl(node gjson.Result) *AnthropicCacheControl {
	if b == nil || b.TTL == "" {
		return nil
	}
	cc := node.Get("cache_control")
	if cc.Exists() {
		if cc.Type == gjson.False || cc.Type == gjson.Null {
			b.SkipAutomatic = true
			return nil
		}
		if !cc.IsObject() || strings.TrimSpace(cc.Get("type").Str) != "ephemeral" {
			return nil
		}
	} else {
		cc = node.Get("prompt_cache_breakpoint")
		if cc.Get("mode").Str != "explicit" {
			return nil
		}
	}
	ttl := strings.TrimSpace(cc.Get("ttl").Str)
	if ttl != "1h" && ttl != "5m" {
		ttl = b.TTL
	}
	return &AnthropicCacheControl{Type: "ephemeral", TTL: ttl}
}

func (b *ClaudeCacheBreakpoints) item(raw gjson.Result) claudeCacheItem {
	item := claudeCacheItem{end: b.ExplicitControl(raw)}
	content := raw.Get("content")
	if raw.Get("type").Str == "function_call_output" {
		content = raw.Get("output")
	}
	if content.IsArray() {
		i := 0
		content.ForEach(func(_, part gjson.Result) bool {
			// output_text in Responses is generated history. Only its native
			// cache_control is meaningful, not an input breakpoint.
			if part.Get("type").Str != "output_text" || part.Get("cache_control").Exists() {
				if cc := b.ExplicitControl(part); cc != nil {
					if item.parts == nil {
						item.parts = make(map[int]*AnthropicCacheControl)
					}
					item.parts[i] = cc
				}
			}
			i++
			return true
		})
	}
	return item
}

func (b *ClaudeCacheBreakpoints) responseItems(input json.RawMessage) map[int]claudeCacheItem {
	if b == nil || b.TTL == "" {
		return nil
	}
	if b.items != nil {
		return b.items
	}
	items := make(map[int]claudeCacheItem)
	i := 0
	gjson.ParseBytes(input).ForEach(func(_, raw gjson.Result) bool {
		item := b.item(raw)
		if item.end != nil || len(item.parts) != 0 {
			items[i] = item
		}
		i++
		return true
	})
	return items
}

// Chat can emit both a text item and several function calls. Bind each
// boundary before tool pairing reorders results or adjacent messages merge.
func (b *ClaudeCacheBreakpoints) recordChat(index, start int, items []ResponsesInputItem, item claudeCacheItem) {
	if len(items) == 0 {
		return
	}
	// Chat flattens assistant parts and tool outputs. Only their translated
	// text boundaries or the outer tool result can be marked.
	if items[0].Role == "assistant" || items[0].Type != "message" {
		item.parts = nil
	}
	last := start + len(items) - 1
	if item.end != nil {
		b.items[last] = claudeCacheItem{end: item.end}
		if last != start {
			item.end = nil
		}
	}
	if len(item.parts) > 0 || len(item.textEnds) > 0 {
		b.items[start] = item
	}
	calls := b.chat[index].Get("tool_calls").Array()
	if len(calls) == 0 || len(calls) > len(items) || items[len(items)-1].Type != "function_call" {
		return
	}
	for i, call := range calls {
		if control := b.ExplicitControl(call); control != nil {
			b.items[last-len(calls)+1+i] = claudeCacheItem{end: control}
		}
	}
}

func (b *ClaudeCacheBreakpoints) ChatToResponses(req *ChatCompletionsRequest, minOutputTokens int, rawMessages gjson.Result) (*ResponsesRequest, error) {
	b.chat = rawMessages.Array()
	b.items = make(map[int]claudeCacheItem)
	return chatCompletionsToResponses(req, minOutputTokens, b)
}

func (b *ClaudeCacheBreakpoints) ToAnthropic(req *ResponsesRequest) (*AnthropicRequest, error) {
	return responsesToAnthropicRequest(req, b)
}

func markClaudeItemEnd(blocks []AnthropicContentBlock, cc *AnthropicCacheControl) {
	if cc == nil || len(blocks) == 0 {
		return
	}
	last := &blocks[len(blocks)-1]
	if last.CacheControl == nil && isCacheableResponsesBlock(*last) {
		last.CacheControl = cc
	}
}

func marshalResponsesSystem(texts []string, breakpoints []claudeTextEnd) json.RawMessage {
	if len(texts) == 0 {
		return nil
	}
	const separator = "\n\n"
	if len(breakpoints) == 0 {
		system, _ := json.Marshal(strings.Join(texts, separator))
		return system
	}

	blocks := make([]AnthropicContentBlock, 0, len(breakpoints)+1)
	start := 0
	for _, boundary := range breakpoints {
		end := boundary.end
		text := strings.Join(texts[start:end], separator)
		if start > 0 {
			// Keep the separator on the later side of the breakpoint.
			text = separator + text
		}
		blocks = append(blocks, AnthropicContentBlock{Type: "text", Text: text, CacheControl: boundary.control})
		start = end
	}
	if start < len(texts) {
		tail := separator + strings.Join(texts[start:], separator)
		if strings.TrimSpace(tail) == "" {
			// Anthropic rejects a separate whitespace-only text block.
			blocks[len(blocks)-1].Text += tail
		} else {
			blocks = append(blocks, AnthropicContentBlock{Type: "text", Text: tail})
		}
	}
	system, _ := json.Marshal(blocks)
	return system
}

func isCacheableResponsesBlock(block AnthropicContentBlock) bool {
	if block.Type == "text" {
		return strings.TrimSpace(block.Text) != ""
	}
	return block.Source != nil && ClaudeCacheableMedia(block.Type, block.Source.MediaType, block.Source.Data)
}

// ClaudeCacheableMedia applies the same media checks to automatic and explicit boundaries.
func ClaudeCacheableMedia(kind, mediaType, data string) bool {
	if strings.TrimSpace(data) == "" {
		return false
	}
	switch kind {
	case "image":
		switch mediaType {
		case "image/jpeg", "image/png", "image/gif", "image/webp":
			return true
		}
	case "document":
		return mediaType == "application/pdf"
	}
	return false
}

func appendChatAssistantTextBlocks(blocks []AnthropicContentBlock, text string, ends []claudeTextEnd) []AnthropicContentBlock {
	start := 0
	for _, boundary := range ends {
		end := boundary.end
		if end <= start || end > len(text) {
			continue
		}
		blocks = append(blocks, AnthropicContentBlock{Type: "text", Text: text[start:end], CacheControl: boundary.control})
		start = end
	}
	if start < len(text) {
		tail := text[start:]
		if start > 0 && strings.TrimSpace(tail) == "" {
			// Keep trailing whitespace without emitting a blank text block.
			blocks[len(blocks)-1].Text += tail
		} else {
			blocks = append(blocks, AnthropicContentBlock{Type: "text", Text: tail})
		}
	}
	return blocks
}
