package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

// Internal usage value only. Neither API spelling is converted to the other.
const sourcesPersistentEffort = "persistent"

type sourcesAstraTurn struct {
	effort        string
	index         int // -1 is the initial reasoning object
	public        bool
	sawPersistent bool // includes a superseded setting, for deferred policy
}

// Codex pins the initial effort. A public renewal omits effort or sets it
// to null. Partial and unrecognized updates leave the previous choice intact.
func (t *sourcesAstraTurn) apply(index int, raw string, nullEffort bool, deadline string) {
	effort := normalizeReasoningEffortMappingSource(raw)
	public := nullEffort && deadline == "24h"
	if public || strings.EqualFold(strings.TrimSpace(raw), "disabled") {
		effort = sourcesPersistentEffort
		t.sawPersistent = true
	}
	if effort != "" {
		t.effort, t.index, t.public = effort, index, public
	}
}

func sourcesAstraConfiguration(body []byte) sourcesAstraTurn {
	turn := sourcesAstraTurn{index: -1}
	apply := func(index int, reasoning gjson.Result) {
		effort := reasoning.Get("effort")
		turn.apply(index, effort.Str, effort.Type == gjson.Null, reasoning.Get("experimental.persistent.deadline").Str)
	}
	req := parseRawJSONView(body)
	apply(-1, req.Get("reasoning"))
	if !bytes.Contains(body, []byte(responsesConfigurationUpdate)) && !JSONMayEscapePlainASCII(body) {
		return turn
	}
	if input := req.Get("input"); input.IsArray() {
		i := 0
		input.ForEach(func(_, item gjson.Result) bool {
			if item.Get("type").Str == responsesConfigurationUpdate {
				apply(i, item.Get("reasoning"))
			}
			i++
			return true
		})
	}
	return turn
}

// The WS upstream already owns a decoded payload. Avoid serializing input,
// which may contain large media, just to inspect configuration changes.
func sourcesAstraMapConfiguration(body map[string]any) sourcesAstraTurn {
	turn := sourcesAstraTurn{index: -1}
	apply := func(index int, item map[string]any) {
		reasoning, _ := item["reasoning"].(map[string]any)
		raw, _ := reasoning["effort"].(string)
		exp, _ := reasoning["experimental"].(map[string]any)
		persistent, _ := exp["persistent"].(map[string]any)
		deadline, _ := persistent["deadline"].(string)
		turn.apply(index, raw, reasoning["effort"] == nil, deadline)
	}
	apply(-1, body)
	items, _ := body["input"].([]any)
	for i, value := range items {
		if item, _ := value.(map[string]any); item["type"] == responsesConfigurationUpdate {
			apply(i, item)
		}
	}
	return turn
}

// HasAstraPersistentSetting only signals that policy must wait for model
// resolution. It does not enable persistent mode on an unmapped alias.
func HasAstraPersistentSetting(body []byte) bool {
	if !bytes.Contains(body, []byte("persistent")) && !bytes.Contains(body, []byte("effort")) && !JSONMayEscapePlainASCII(body) {
		return false
	}
	return sourcesAstraConfiguration(body).sawPersistent
}

func sourcesAstraEffort(body []byte, model string) *string {
	if model == "" {
		model = gjson.GetBytes(body, "model").Str
	}
	if openai.GPT63ModelID(model) == "" {
		return nil
	}
	return optionalTrimmedStringPtr(sourcesAstraConfiguration(body).effort)
}

// ApplyMappedResponsesEffortPolicy keeps model-scoped mappings keyed to the
// public request while interpreting persistent fields only for the wire model.
func ApplyMappedResponsesEffortPolicy(body []byte, requestModel, upstreamModel, maxEffort string, mappings []ReasoningEffortMapping, overLimit string) ([]byte, bool, error) {
	return applyReasoningEffortPolicy(body, upstreamModel, requestModel, maxEffort, mappings, overLimit, false)
}

func (t sourcesAstraTurn) rewrite(body []byte, effort string) ([]byte, bool, error) {
	path := "reasoning"
	if t.index >= 0 {
		path = fmt.Sprintf("input.%d.reasoning", t.index)
	}
	result := body
	// Remove only the active public deadline. Preserve sibling experimental
	// fields and every earlier configuration byte, including the pinned one.
	if gjson.GetBytes(body, path+".experimental.persistent").IsObject() {
		var err error
		result, err = sjson.DeleteBytes(result, path+".experimental.persistent")
		if err != nil {
			return body, false, err
		}
		if len(gjson.GetBytes(result, path+".experimental").Map()) == 0 {
			result, err = sjson.DeleteBytes(result, path+".experimental")
			if err != nil {
				return body, false, err
			}
		}
	}
	result, err := sjson.SetBytes(result, path+".effort", effort)
	if err != nil {
		return body, false, err
	}
	return result, true, nil
}

// Local hard stop per response.create, never a sliding idle timer and never
// serialized into the client's request. Earlier cancellation still wins.
const sourcesAstraWaitLimit = 24 * time.Hour

func sourcesAstraWaitContext(ctx context.Context, start time.Time) (context.Context, context.CancelFunc) {
	return context.WithDeadline(ctx, start.Add(sourcesAstraWaitLimit))
}

func sourcesAstraPersistentTurn(account *Account, model string, effort *string) bool {
	return effort != nil && *effort == sourcesPersistentEffort && account != nil && account.IsOpenAI() && openai.GPT63ModelID(model) != ""
}

// Keep the existing timeout response. Once sent, a timed-out turn may have
// executed, even when no semantic output made it back to the gateway.
func sourcesStopAstraTimeoutReplay(c *gin.Context, err error) {
	var failure *UpstreamFailoverError
	if errors.As(err, &failure) && (failure.StatusCode == http.StatusRequestTimeout || failure.StatusCode == http.StatusGatewayTimeout) {
		stopOpenAIUnknownUpstreamSubmission(c, failure)
		failure.SafeToFailoverAfterWrite = false
	}
}
