//go:build unit

package handler

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/handler/dto"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestSourcesAstraMappedTurnPolicy(t *testing.T) {
	const model = "gpt-6.3-astra"
	const renewal = `{"type":"configuration_update","reasoning":{"experimental":{"persistent":{"deadline":"24h"}}}}`
	const low = `{"type":"configuration_update","reasoning":{"effort":"low"}}`
	const cli = `{"type":"configuration_update","reasoning":{"effort":"disabled"}}`
	for _, tc := range []struct {
		name, public, actual, initial, updates, over, requested, want string
		pass                                                          bool
		status                                                        int
	}{
		{"renew-deny", "public-alias", model, "low", renewal, "deny", "persistent", "", false, 403},
		{"renew-cap", "public-alias", model, "max", renewal, "downgrade", "persistent", "high", false, 200},
		{"cli-cap", model, model, "low", cli, "downgrade", "persistent", "high", true, 200},
		{"public-cap", model, model, "max", renewal, "downgrade", "persistent", "high", true, 200},
		{"resume", "public-alias", model, "disabled", renewal + "," + low, "deny", "low", "medium", false, 200},
		{"resume-pass", model, model, "disabled", renewal + "," + low, "deny", "low", "medium", true, 200},
		{"mapped-away", model, "gpt-6.2-astra", "low", renewal, "deny", "low", "medium", false, 200},
	} {
		t.Run(tc.name, func(t *testing.T) {
			accounts := astraChatCompatibilityAccounts(true)
			accounts[0].Credentials["model_mapping"] = map[string]any{tc.public: tc.actual}
			accounts[0].Extra["openai_passthrough"] = tc.pass
			body := `{"model":"` + tc.public + `","stream":false,"reasoning":{"effort":"` + tc.initial + `"},"input":[{"role":"user","content":"test"},` + tc.updates + `]}`
			c, w := newAstraProFailoverContext(t, body)
			key, ok := middleware.GetAPIKeyFromContext(c)
			require.True(t, ok)
			key.Group.MaxReasoningEffort = "high"
			key.Group.MaxReasoningEffortOverLimit = tc.over
			key.Group.ReasoningEffortMappings = []service.ReasoningEffortMapping{
				{From: "low", To: "medium", MatchType: "exact", Model: tc.public},
				{From: "medium", To: "high"}, {From: "max", To: "deny"},
			}
			_, requested, _ := applyMappedResponsesEffort(c, key, &accounts[0], []byte(body), tc.public, tc.public, false)
			require.NotNil(t, requested)
			require.Equal(t, tc.requested, *requested)
			up := newAstraProCapturedUpstream(astra200())
			h, _ := newSolToolsFailoverHandler(t, accounts, up)
			h.Responses(c)
			_, _, sent := up.snapshot()
			require.Equal(t, tc.status, w.Code, w.Body.String())
			if tc.status == http.StatusForbidden {
				require.Empty(t, sent)
				return
			}
			require.Len(t, sent, 1)
			wire := sent[0]
			require.Equal(t, tc.actual, gjson.GetBytes(wire, "model").Str)
			if tc.actual != model {
				require.Equal(t, tc.want, gjson.GetBytes(wire, "reasoning.effort").Str)
				require.JSONEq(t, renewal, gjson.GetBytes(wire, "input.1").Raw)
				return
			}
			require.Equal(t, tc.initial, gjson.GetBytes(wire, "reasoning.effort").Str)
			path := "input.1.reasoning"
			if tc.requested == "low" {
				require.JSONEq(t, renewal, gjson.GetBytes(wire, "input.1").Raw)
				path = "input.2.reasoning"
			}
			require.Equal(t, tc.want, gjson.GetBytes(wire, path+".effort").Str)
			require.False(t, gjson.GetBytes(wire, path+".experimental.persistent").Exists())
		})
	}
}

func TestSourcesAstraUsageHistory(t *testing.T) {
	persistent, high := "persistent", "high"
	for _, tc := range []struct {
		name                                  string
		requested, actual, visible, adminOnly *string
	}{
		{"legacy-unspecified", nil, nil, nil, nil},
		{"legacy-fixed", nil, &high, &high, nil},
		{"persistent", &persistent, &persistent, &persistent, nil},
		{"downgraded", &persistent, &high, &persistent, &high},
	} {
		t.Run(tc.name, func(t *testing.T) {
			log := &service.UsageLog{
				Model:                    "gpt-6.3-astra",
				RequestedReasoningEffort: tc.requested,
				ReasoningEffort:          tc.actual,
			}
			require.Equal(t, tc.visible, dto.UsageLogFromService(log).ReasoningEffort)
			admin := dto.UsageLogFromServiceAdmin(log)
			require.Equal(t, tc.visible, admin.ReasoningEffort)
			require.Equal(t, tc.adminOnly, admin.UpstreamReasoningEffort)
		})
	}
}

func TestSourcesAstraActiveTimeoutOneSubmission(t *testing.T) {
	const renewal = `{"type":"configuration_update","reasoning":{"experimental":{"persistent":{"deadline":"24h"}}}}`
	const cli = `{"type":"configuration_update","reasoning":{"effort":"disabled"}}`
	for _, status := range []int{http.StatusRequestTimeout, http.StatusGatewayTimeout} {
		for _, pass := range []bool{false, true} {
			for _, update := range []string{renewal, cli} {
				accounts := astraChatCompatibilityAccounts(true, true)
				model := "public-alias"
				if pass {
					model = "gpt-6.3-astra"
				}
				for i := range accounts {
					accounts[i].Credentials["model_mapping"] = map[string]any{model: "gpt-6.3-astra"}
					accounts[i].Extra["openai_passthrough"] = pass
				}
				response := &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"error":{"type":"upstream_error","message":"fixture"}}`))}
				up := newAstraProCapturedUpstream(response, astra200())
				h, _ := newSolToolsFailoverHandler(t, accounts, up)
				c, w := newAstraProFailoverContext(t, `{"model":"`+model+`","reasoning":{"effort":"low"},"input":[{"role":"user","content":"test"},`+update+`]}`)
				h.Responses(c)
				_, ids, sent := up.snapshot()
				require.Len(t, ids, 1, "status=%d passthrough=%t", status, pass)
				require.JSONEq(t, update, gjson.GetBytes(sent[0], "input.1").Raw)
				require.NotEqual(t, http.StatusOK, w.Code)
				require.Equal(t, "false", w.Header().Get("X-Should-Retry"))
			}
		}
	}
}
