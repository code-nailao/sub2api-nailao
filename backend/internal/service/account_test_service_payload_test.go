//go:build unit

package service

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCreateTestPayload_Temperature(t *testing.T) {
	tests := []struct {
		model           string
		wantTemperature bool
	}{
		{model: "claude-sonnet-4-6", wantTemperature: true},
		{model: "claude-opus-4-6", wantTemperature: true},
		{model: "claude-sonnet-5-5", wantTemperature: true},
		{model: "claude-haiku-5-5", wantTemperature: true},
		{model: "claude-opus-4-7", wantTemperature: false},
		{model: "claude-opus-4-8", wantTemperature: false},
		{model: "claude-opus-5-6", wantTemperature: false},
		{model: "claude-sonnet-5-6", wantTemperature: false},
		{model: "claude-opus-5-5", wantTemperature: false},
		{model: "claude-fable-5-2", wantTemperature: false},
		{model: "claude-mythos-5-2", wantTemperature: false},
	}
	for _, tt := range tests {
		t.Run(tt.model, func(t *testing.T) {
			payload, err := createTestPayload(tt.model)
			require.NoError(t, err)

			temperature, present := payload["temperature"]
			require.Equal(t, tt.wantTemperature, present)
			if tt.wantTemperature {
				require.Equal(t, 1, temperature)
			}
			require.Equal(t, tt.model, payload["model"])
		})
	}
}

func TestBuildBedrockTestPayload_Temperature(t *testing.T) {
	tests := []struct {
		model           string
		wantTemperature bool
	}{
		{model: "us.anthropic.claude-sonnet-4-6", wantTemperature: true},
		{model: "us.anthropic.claude-opus-4-8-v1", wantTemperature: false},
		{model: "global.anthropic.claude-opus-5-6", wantTemperature: false},
		{model: "global.anthropic.claude-sonnet-5-6", wantTemperature: false},
	}
	for _, tt := range tests {
		t.Run(tt.model, func(t *testing.T) {
			_, present := buildBedrockTestPayload(tt.model)["temperature"]
			require.Equal(t, tt.wantTemperature, present)
		})
	}
}

func TestAccountTestService_ClaudeAPIKeyProbeTemperature(t *testing.T) {
	const opus, sonnet = "claude-opus-5-6", "claude-sonnet-5-6"
	for _, tc := range []struct {
		request, mapFrom, mapTo string
		wantRelayTemperature    bool
	}{
		{request: opus},
		{request: sonnet},
		{request: "anthropic/claude-opus-5.6"},
		{request: "models/claude-sonnet-5-6-thinking"},
		{request: "alias", mapFrom: "alias", mapTo: opus},
		{request: "alias-chat", mapFrom: "alias-*", mapTo: sonnet},
		{request: sonnet, mapFrom: sonnet, mapTo: "claude-sonnet-4-6", wantRelayTemperature: true},
		{request: "claude-opus-5-5"},
		{request: "claude-sonnet-5-5", wantRelayTemperature: true},
		{request: "claude-haiku-5-5", wantRelayTemperature: true},
		{request: "claude-opus-5-60", wantRelayTemperature: true},
		{request: "claude-sonnet-5-6-preview", wantRelayTemperature: true},
	} {
		name, wantModel := tc.request, tc.request
		if tc.mapFrom != "" {
			name += "->" + tc.mapTo
			wantModel = tc.mapTo
		}
		for _, route := range []string{"official", "relay", "passthrough"} {
			t.Run(route+"/"+name, func(t *testing.T) {
				account := newAnthropicAPIKeyAccountForTest()
				account.Extra["anthropic_passthrough"] = route == "passthrough"
				if route != "official" {
					account.Credentials["base_url"] = "https://relay.example"
				}
				if tc.mapFrom != "" {
					account.Credentials["model_mapping"] = map[string]any{tc.mapFrom: tc.mapTo}
				}

				svc, upstream := adaptiveCNAccountTestService(account, adaptiveCNAnthropicTestResponse())
				c, rec := newTestContext()
				require.NoError(t, svc.TestAccountConnection(c, account.ID, tc.request, "", AccountTestModeDefault))
				require.Contains(t, rec.Body.String(), `"success":true`)
				require.Len(t, upstream.requests, 1)
				req := upstream.requests[0]
				require.Equal(t, account.GetBaseURL()+"/v1/messages?beta=true", req.URL.String())
				var body map[string]any
				require.NoError(t, json.Unmarshal(upstream.lastBody, &body))
				require.Equal(t, wantModel, body["model"])
				require.Equal(t, true, body["stream"])
				if route == "official" {
					require.NotContains(t, body, "metadata")
					require.NotContains(t, body, "system")
				} else {
					require.True(t, NewClaudeCodeValidator().Validate(req, body))
				}
				temperature, present := body["temperature"]
				require.Equal(t, route != "official" && tc.wantRelayTemperature, present, "temperature field")
				if present {
					require.Equal(t, float64(1), temperature)
				}
			})
		}
	}
}
