package service

import (
	"bytes"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

const astraPersistentUnsupported GatewayFailureReason = "astra_persistent_unsupported"

// Codex encodes Persistent as "disabled". The public Responses API needs
// clock and an explicit deadline instead. Run only after mapping and group
// policy, and leave the Codex OAuth protocol and other models untouched.
func prepareAstraPersistent(account *Account, model string, body []byte) ([]byte, bool, error) {
	if account == nil || !account.IsOpenAIApiKey() || openai.GPT63ModelID(model) == "" ||
		(!bytes.Contains(body, []byte("disabled")) && !JSONMayEscapePlainASCII(body)) {
		return body, false, nil
	}
	req := parseRawJSONView(body)
	tools := req.Get("tools")
	if tools.Type != gjson.Null && !tools.IsArray() {
		return body, false, nil
	}
	// Rewrite only protocol objects, never a nested message, tool argument
	// or text. Rebuild the input array once even with many historical updates.
	out := body
	changed := false
	if r := req.Get("reasoning"); r.Get("effort").Str == "disabled" {
		converted, err := astraPersistentReasoning(r)
		if err != nil {
			return body, false, err
		}
		out, err = sjson.SetRawBytes(out, "reasoning", converted)
		if err != nil {
			return body, false, err
		}
		changed = true
	}
	if input := req.Get("input"); input.IsArray() && (strings.Contains(input.Raw, responsesConfigurationUpdate) || JSONMayEscapePlainASCII(body)) {
		var updates []byte
		offset := 0
		var updateErr error
		input.ForEach(func(_, item gjson.Result) bool {
			if item.Get("type").Str != responsesConfigurationUpdate {
				return true
			}
			r := item.Get("reasoning")
			if r.Get("effort").Str != "disabled" {
				return true
			}
			converted, err := astraPersistentReasoning(r)
			if err != nil {
				updateErr = err
				return false
			}
			pos := r.Index - input.Index
			if pos < offset || pos+len(r.Raw) > len(input.Raw) || input.Raw[pos:pos+len(r.Raw)] != r.Raw {
				updateErr = fmt.Errorf("invalid configuration_update reasoning offset")
				return false
			}
			updates = append(updates, input.Raw[offset:pos]...)
			updates = append(updates, converted...)
			offset = pos + len(r.Raw)
			return true
		})
		if updateErr != nil {
			return body, false, updateErr
		}
		if offset > 0 {
			updates = append(updates, input.Raw[offset:]...)
			var err error
			out, err = sjson.SetRawBytes(out, "input", updates)
			if err != nil {
				return body, false, err
			}
			changed = true
		}
	}
	if !changed || req.Get(`tools.#(type=="clock")`).Exists() {
		return out, changed, nil
	}
	var err error
	if tools.Type == gjson.Null {
		out, err = sjson.SetRawBytes(out, "tools", []byte(`[{"type":"clock"}]`))
	} else {
		out, err = sjson.SetRawBytes(out, "tools.-1", []byte(`{"type":"clock"}`))
	}
	return out, true, err
}

func astraPersistentReasoning(r gjson.Result) ([]byte, error) {
	v, err := sjson.DeleteBytes([]byte(r.Raw), "effort")
	if err != nil {
		return nil, err
	}
	if r.Get("experimental.persistent.deadline").Exists() {
		return v, nil
	}
	return sjson.SetBytes(v, "experimental.persistent.deadline", "24h")
}

func prepareAstraWSRequest(account *Account, model string, body []byte, hooks *OpenAIWSIngressHooks) ([]byte, error) {
	body, err := enforceOpenAIWSGPT63PersistentCeiling(body, model, hooks)
	if err != nil {
		return nil, err
	}
	body, _, err = prepareAstraPersistent(account, model, body)
	return body, err
}

func astraUnboundRequest(c *gin.Context) bool {
	if c == nil || c.Request == nil || c.Request.Context().Err() != nil || IsResponseCommitted(c) {
		return false
	}
	_, parent := openAIGuardianParentAffinityFromContext(c.Request.Context())
	return !parent && c.GetHeader(openAIWSTurnStateHeader) == "" && c.GetHeader(codexParentThreadIDHeader) == "" &&
		c.GetHeader("OpenAI-Project") == "" && c.GetHeader("OpenAI-Organization") == ""
}

func astraCompleteHTTPRejection(resp *http.Response, payload []byte) bool {
	return resp.StatusCode == http.StatusBadRequest && (resp.ContentLength <= 0 || resp.ContentLength == int64(len(payload)))
}

// Only a structured, pre-execution parameter rejection can move a request.
// Match the exact outgoing feature and diagnostic, not arbitrary user text.
func astraPersistentRejection(c *gin.Context, account *Account, model string, wire, original []byte, status int, payload []byte, canSwitch bool) *UpstreamFailoverError {
	if status != http.StatusBadRequest || account == nil || !account.IsOpenAI() || openai.GPT63ModelID(model) == "" || !gjson.ValidBytes(payload) || !utf8.Valid(payload) {
		return nil
	}
	event := parseRawJSONView(payload)
	if event.Get("error.type").Str != "invalid_request_error" || !responsesCapabilityEnvelope(event, event.Get("error")) {
		return nil
	}
	switch event.Get("error.code").Str {
	case "", "invalid_request_error", "invalid_value", "unsupported_value", "unknown_parameter", "unsupported_parameter", "unsupported_tool_type":
	default:
		return nil
	}
	param := event.Get("error.param").Str
	req := parseRawJSONView(wire)
	message := strings.TrimSpace(event.Get("error.message").Str)
	disabled, persistent := astraPersistentFields(req)
	switch message {
	case "invalid requested reasoning effort: request.reasoning.effort has invalid value \"disabled\"":
		if !disabled || (param != "" && param != "reasoning.effort" && param != "request.reasoning.effort") {
			return nil
		}
	case "Unsupported tool type: clock", "Unsupported tool type: 'clock'", "clock is not supported on this model":
		if !matchesResponsesToolParam(param, "clock", wire) || !req.Get(`tools.#(type=="clock")`).Exists() || (!persistent && !disabled) {
			return nil
		}
	case "Unknown parameter: 'reasoning.experimental.persistent'.", "Unknown parameter: 'reasoning.experimental'.":
		if !persistent || (param != "" && message != "Unknown parameter: '"+param+"'.") {
			return nil
		}
	default:
		return nil
	}
	action := NextAccountStop
	if canSwitch && astraUnboundRequest(c) && !account.IsOpenAIAgentIdentity() && account.GetUpstreamRejectionProfile() == "" && astraStatelessInput(original) && astraStatelessInput(wire) {
		action = NextAccountRetry
		c.Set(astraPersistentRetryKey, true)
	}
	return astraPersistentFailure(action)
}

// The same public alias can resolve to a different model on the next
// account. Require Astra on every fallback, even after another account fails.
const astraPersistentRetryKey = "sources_astra_persistent_retry"

func astraPersistentRetryMismatch(c *gin.Context, account *Account, model string) bool {
	return c != nil && c.GetBool(astraPersistentRetryKey) && (!account.IsOpenAI() || openai.GPT63ModelID(model) == "")
}

// IsResponsesCapabilityRejection lets a real capacity error take priority
// when another route cannot represent the requested feature.
func (e *UpstreamFailoverError) IsResponsesCapabilityRejection() bool {
	return e != nil && (e.Reason == astraPersistentUnsupported || e.Reason == OpenAIResponsesCapabilityUnsupported)
}

func astraPersistentFailure(action NextAccountAction) *UpstreamFailoverError {
	return &UpstreamFailoverError{
		StatusCode:        http.StatusBadRequest,
		Stage:             GatewayFailureStageRequestCompatibility,
		Scope:             GatewayFailureScopeRequest,
		Reason:            astraPersistentUnsupported,
		NextAccountAction: action,
		ClientStatusCode:  http.StatusBadRequest,
		ClientMessage:     "GPT-6.3 Astra persistent mode is unsupported on this route. Select a compatible route or a fixed effort.",
	}
}

// A first request with only free-standing text can be rebuilt from the
// original client bytes. Unknown input types and provider-owned state stay put.
func astraStatelessInput(body []byte) bool {
	req := parseRawJSONView(body)
	if !gjson.ValidBytes(body) || !responsesUnboundObject(req) {
		return false
	}
	for _, key := range []string{"prompt", "background", "prompt_cache_options.prewarm", "prompt_cache_options.comparison_response_id", "session_id", "additional_tools"} {
		if req.Get(key).Exists() {
			return false
		}
	}
	for _, key := range []string{"metadata", "client_metadata", "reasoning", "prompt_cache_options"} {
		if value := req.Get(key); value.Exists() && !responsesUnboundObject(value) {
			return false
		}
	}
	safe := true
	req.Get("tools").ForEach(func(_, tool gjson.Result) bool {
		if !responsesUnboundObject(tool) {
			safe = false
			return false
		}
		switch tool.Get("type").Str {
		case "clock", "function":
		default:
			safe = false
		}
		return safe
	})
	input := req.Get("input")
	if input.Type == gjson.String {
		return safe
	}
	if !safe || !input.IsArray() {
		return false
	}
	input.ForEach(func(_, item gjson.Result) bool {
		if !responsesUnboundObject(item) {
			safe = false
			return false
		}
		switch item.Get("type").Str {
		case "configuration_update":
			return true
		case "", "message":
			switch item.Get("role").Str {
			case "user", "system", "developer":
			default:
				safe = false
				return false
			}
			content := item.Get("content")
			if content.Type == gjson.String {
				return true
			}
			if !content.IsArray() {
				safe = false
				return false
			}
			content.ForEach(func(_, part gjson.Result) bool {
				safe = part.Get("type").Str == "input_text" && responsesUnboundObject(part)
				return safe
			})
		default:
			safe = false
		}
		return safe
	})
	return safe
}

func astraPersistentFields(req gjson.Result) (bool, bool) {
	disabled := req.Get("reasoning.effort").Str == "disabled"
	persistent := req.Get("reasoning.experimental.persistent").IsObject()
	req.Get("input").ForEach(func(_, item gjson.Result) bool {
		if item.Get("type").Str == responsesConfigurationUpdate {
			if effort := item.Get("reasoning.effort"); effort.Str != "" {
				disabled, persistent = effort.Str == "disabled", false
			} else if item.Get("reasoning.experimental.persistent").IsObject() {
				disabled, persistent = false, true
			}
		}
		return true
	})
	return disabled, persistent
}
