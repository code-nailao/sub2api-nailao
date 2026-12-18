package service

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/Wei-Shaw/sub2api/internal/pkg/claude"
	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// Both bridges determine the policy before converting message history. A nil
// policy retains the legacy protocol behavior, including Chat's auto cache.
type claudeOpenAICachePolicy struct {
	raw         gjson.Result
	control     *apicompat.AnthropicCacheControl
	breakpoints apicompat.ClaudeCacheBreakpoints
	ttl         string
	prewarm     bool
	automatic   bool
}

func (s *GatewayService) claudeOpenAICachePolicy(ctx context.Context, c *gin.Context, account *Account, mappedModel string, body []byte) *claudeOpenAICachePolicy {
	if !s.claudeOpenAICacheEnabled(ctx, c, account, mappedModel) {
		return nil
	}
	raw := parseRawJSONView(body)
	top := raw.Get("cache_control")
	control, explicit := explicitAnthropicCacheControl(top)
	options := raw.Get("prompt_cache_options")
	if options.Get("prewarm").Type == gjson.True {
		return &claudeOpenAICachePolicy{prewarm: true}
	}
	// Client opt-out wins over all explicit markers and Key overrides.
	if (explicit && control == nil) || options.Get("enabled").Type == gjson.False {
		return &claudeOpenAICachePolicy{}
	}
	ttl := strings.TrimSpace(options.Get("ttl").Str)
	if control == nil && top.IsObject() && !top.Get("type").Exists() {
		if value := strings.TrimSpace(top.Get("ttl").Str); value == cacheTTLTarget1h || value == cacheTTLTarget5m {
			control = &apicompat.AnthropicCacheControl{Type: "ephemeral", TTL: value}
		}
	}
	if control != nil && control.TTL == "" && (ttl == cacheTTLTarget5m || ttl == cacheTTLTarget1h) {
		control.TTL = ttl
	}
	if control != nil && control.TTL != "" {
		ttl = control.TTL
		if ttl != cacheTTLTarget1h && ttl != cacheTTLTarget5m {
			control.TTL = ""
		}
	}
	if ttl != cacheTTLTarget1h {
		ttl = claude.DefaultCacheControlTTL
	}
	policy := &claudeOpenAICachePolicy{
		raw:       raw,
		control:   control,
		ttl:       ttl,
		automatic: anthropicRequestCacheTTLMode(c, account) != anthropicCacheTTLOff && strings.TrimSpace(options.Get("mode").Str) != "explicit",
	}
	if bytes.Contains(body, cacheControlKeyBytes) || bytes.Contains(body, []byte(`"prompt_cache_breakpoint"`)) || JSONMayEscapePlainASCII(body) {
		policy.breakpoints.TTL = ttl
	}
	return policy
}

func (p *claudeOpenAICachePolicy) chatInput(cfg *config.Config, input *apicompat.ChatCompletionsRequest) (*apicompat.ResponsesRequest, error) {
	if p != nil && p.breakpoints.TTL != "" {
		return p.breakpoints.ChatToResponses(input, configuredMinOutputTokens(cfg), p.raw.Get("messages"))
	}
	return chatCompletionsToResponses(cfg, input)
}

func (p *claudeOpenAICachePolicy) toAnthropic(input *apicompat.ResponsesRequest, names map[string]apicompat.ResponsesNamespaceName) (*apicompat.AnthropicRequest, error) {
	if p == nil {
		return apicompat.ResponsesToAnthropicRequest(input)
	}
	req, err := p.breakpoints.ToAnthropic(input)
	if err != nil {
		return nil, err
	}
	req.CacheControl = p.control
	if p.ttl != "" {
		p.applyBreakpoints(req, names)
	}
	return req, nil
}

func (s *GatewayService) claudeOpenAICacheEnabled(ctx context.Context, c *gin.Context, account *Account, mappedModel string) bool {
	if s == nil || ctx == nil || s.cfg == nil || len(s.cfg.Gateway.ClaudeOpenAICacheGroupIDs) == 0 || c == nil || account == nil ||
		account.Platform != PlatformAnthropic || account.Type != AccountTypeAPIKey {
		return false
	}
	key := getAPIKeyFromContext(c)
	group, _ := ctx.Value(ctxkey.Group).(*Group)
	// A fallback can change the scheduling group without changing the billing Key.
	if key == nil || key.GroupID == nil || group == nil || group.ID <= 0 || group.ID != *key.GroupID ||
		group.Platform != PlatformAnthropic || !slices.Contains(s.cfg.Gateway.ClaudeOpenAICacheGroupIDs, group.ID) {
		return false
	}
	if key.Group != nil && (key.Group.ID != group.ID || key.Group.Platform != PlatformAnthropic) {
		return false
	}
	model := strings.ToLower(codexProviderQualifiedModelID(mappedModel))
	return strings.HasPrefix(strings.TrimPrefix(model, "anthropic."), "claude-")
}

func (p *claudeOpenAICachePolicy) applyBreakpoints(req *apicompat.AnthropicRequest, names map[string]apicompat.ResponsesNamespaceName) {
	// Explicit content markers take precedence. Leave the final cap and TTL
	// order to enforceCacheControlLimit, shared with the native request path.
	remaining := maxCacheControlBlocks
	if req.CacheControl != nil {
		remaining--
	}
	var tools map[string]claudeToolCache
	if len(req.Tools) != 0 {
		tools = p.toolCache(names)
		for i := range req.Tools {
			t := &req.Tools[i]
			hint := tools[t.Name]
			if hint.control != nil && !hint.deferred && !t.DeferLoading && strings.TrimSpace(t.Name) != "" {
				t.CacheControl = hint.control
				remaining--
			}
		}
	}
	if !p.automatic || p.breakpoints.SkipAutomatic {
		return
	}
	if p.breakpoints.TTL != "" {
		remaining -= countClaudeCacheMarkers(req.System)
		for _, msg := range req.Messages {
			remaining -= countClaudeCacheMarkers(msg.Content)
		}
	}
	if remaining <= 0 {
		return
	}
	// Apply the Key's explicit 5m/1h override at the existing wire boundary.
	// The shared limiter orders mixed TTLs and strips illegal markers.
	cc := &apicompat.AnthropicCacheControl{Type: "ephemeral", TTL: p.ttl}
	markers := claudeCacheMarkers{control: cc, remaining: remaining}
	// A single system breakpoint also covers the preceding tools. For a
	// long template and one short question, keep the final write boundary
	// stable even if the upstream coalesces nearby breakpoints. Never move
	// a caller's explicit boundary or truncate a conversation's history.
	stableTemplate := remaining == maxCacheControlBlocks && preferClaudeSystemPrefix(req)
	if markers.mark(&req.System) && stableTemplate {
		return
	}
	// Start with the first follow-up (user, assistant, user). A signed
	// thinking-only message cannot carry a breakpoint, so look further back.
	markedLast := req.CacheControl != nil
	users := 0
	for i := len(req.Messages) - 1; i >= 0; i-- {
		msg := &req.Messages[i]
		if msg.Role == "user" {
			users++
		}
		previousUser := msg.Role == "user" && users == 2
		if !markedLast || previousUser {
			markedLast = markers.mark(&msg.Content) || markedLast
		}
		if markers.remaining == 0 || (markedLast && users >= 2) {
			break
		}
	}
	if markers.remaining == 0 || len(req.Tools) == 0 {
		return
	}
	for i := len(req.Tools) - 1; i >= 0; i-- {
		tool := &req.Tools[i]
		if tool.DeferLoading || tools[tool.Name].deferred || strings.TrimSpace(tool.Name) == "" {
			continue
		}
		if tool.CacheControl == nil {
			tool.CacheControl = cc
		}
		break
	}
}

// These UTF-8 sizes select a template-heavy request, not a model token
// threshold. Only the upstream determines cache eligibility and usage.
func preferClaudeSystemPrefix(req *apicompat.AnthropicRequest) bool {
	const minTemplateBytes, maxQuestionBytes = 16 << 10, 2 << 10
	if len(req.System) < minTemplateBytes || len(req.Messages) != 1 || req.Messages[0].Role != "user" {
		return false
	}
	question := parseRawJSONView(req.Messages[0].Content)
	if question.IsArray() {
		if question.Get("1").Exists() || question.Get("0.type").Str != "text" {
			return false
		}
		question = question.Get("0.text")
	}
	if question.Type != gjson.String || len(question.Str) > maxQuestionBytes || strings.TrimSpace(question.Str) == "" {
		return false
	}
	// With no explicit markers, the converter joins system text into one string.
	system := parseRawJSONView(req.System)
	return system.Type == gjson.String && len(system.Str) >= minTemplateBytes
}

func countClaudeCacheMarkers(content json.RawMessage) int {
	count := 0
	if bytes.Contains(content, cacheControlKeyBytes) {
		parseRawJSONView(content).ForEach(func(_, block gjson.Result) bool {
			if block.Get("cache_control").IsObject() {
				count++
			}
			return true
		})
	}
	return count
}

// The Responses adapter lifts additional and discovered tools, flattens
// namespaces and can drop defer_loading. Match names, not array indexes.
type claudeToolCache struct {
	deferred bool
	control  *apicompat.AnthropicCacheControl
}

func (p *claudeOpenAICachePolicy) toolCache(names map[string]apicompat.ResponsesNamespaceName) map[string]claudeToolCache {
	raw := p.raw
	if p.breakpoints.TTL == "" && !strings.Contains(raw.Raw, "defer_loading") {
		return nil
	}
	tools := make(map[string]claudeToolCache)
	qualified := make(map[apicompat.ResponsesNamespaceName]claudeToolCache)
	hint := func(tool gjson.Result) claudeToolCache {
		control := p.breakpoints.ExplicitControl(tool)
		if control == nil && !tool.Get("cache_control").Exists() {
			control = p.breakpoints.ExplicitControl(tool.Get("function"))
		}
		return claudeToolCache{control: control, deferred: isDeferredLoadingTool(tool) || tool.Get("function.defer_loading").Type == gjson.True}
	}
	visit := func(_, tool gjson.Result) bool {
		name := strings.TrimSpace(firstNonEmptyString(tool.Get("name").Str, tool.Get("function.name").Str))
		flag := hint(tool)
		if strings.TrimSpace(tool.Get("type").Str) == "namespace" {
			for _, field := range []string{"tools", "children"} {
				tool.Get(field).ForEach(func(_, child gjson.Result) bool {
					key := apicompat.ResponsesNamespaceName{Namespace: name, Name: strings.TrimSpace(child.Get("name").Str)}
					ch := hint(child)
					ch.deferred = ch.deferred || flag.deferred || qualified[key].deferred
					qualified[key] = ch
					return true
				})
			}
		} else if name != "" {
			flag.deferred = flag.deferred || tools[name].deferred
			tools[name] = flag
		}
		return true
	}
	raw.Get("tools").ForEach(visit)
	raw.Get("functions").ForEach(visit)
	raw.Get("input").ForEach(func(_, item gjson.Result) bool {
		switch strings.TrimSpace(item.Get("type").Str) {
		case "additional_tools":
			item.Get("tools").ForEach(visit)
		case "tool_search_output":
			if status := item.Get("status"); !status.Exists() || strings.TrimSpace(status.Str) == "completed" {
				item.Get("tools").ForEach(visit)
			}
		}
		return true
	})
	for flat, name := range names {
		if entry, ok := qualified[name]; ok {
			tools[flat] = entry
		}
	}
	return tools
}

type claudeCacheMarkers struct {
	control   *apicompat.AnthropicCacheControl
	remaining int
}

// Only touch the selected content fragment. In particular, do not re-encode
// signed blocks or tool arguments while looking for a usable cache boundary.
func (m *claudeCacheMarkers) mark(content *json.RawMessage) bool {
	if m.remaining == 0 || len(*content) == 0 {
		return false
	}
	value := parseRawJSONView(*content)
	if value.Type == gjson.String {
		if strings.TrimSpace(value.Str) == "" {
			return false
		}
		block, err := marshalAnthropicSystemTextBlockWithCacheControl(value.Str, m.control)
		if err != nil {
			return false
		}
		*content = buildJSONArrayRaw([][]byte{block})
		m.remaining--
		return true
	}
	if !value.IsArray() {
		return false
	}
	blocks := value.Array()
	for i := len(blocks) - 1; i >= 0; i-- {
		block := blocks[i]
		switch block.Get("type").Str {
		case "text":
			if strings.TrimSpace(block.Get("text").Str) == "" {
				continue
			}
		case "tool_result":
			result := block.Get("content")
			if !cacheableClaudeToolResult(result) {
				continue
			}
		case "image", "document":
			if !apicompat.ClaudeCacheableMedia(block.Get("type").Str, block.Get("source.media_type").Str, block.Get("source.data").Str) {
				continue
			}
		case "tool_use":
			if strings.TrimSpace(block.Get("id").Str) == "" || strings.TrimSpace(block.Get("name").Str) == "" {
				continue
			}
		default:
			continue
		}
		if block.Get("cache_control").Exists() {
			return true
		}
		updated, err := sjson.SetBytes(*content, strconv.Itoa(i)+".cache_control", m.control)
		if err != nil {
			return false
		}
		*content = updated
		m.remaining--
		return true
	}
	return false
}

// Empty tool outputs become "(empty)" during protocol conversion. Avoid
// selecting that placeholder or an empty list of media as a write boundary.
func cacheableClaudeToolResult(result gjson.Result) bool {
	if result.Type == gjson.String {
		text := strings.TrimSpace(result.Str)
		return text != "" && text != "(empty)"
	}
	if !result.IsArray() {
		return false
	}
	found := false
	result.ForEach(func(_, part gjson.Result) bool {
		kind := part.Get("type").Str
		found = (kind == "text" && strings.TrimSpace(part.Get("text").Str) != "") ||
			apicompat.ClaudeCacheableMedia(kind, part.Get("source.media_type").Str, part.Get("source.data").Str)
		return !found
	})
	return found
}
