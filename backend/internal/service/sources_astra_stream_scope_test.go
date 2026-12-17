//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestSourcesAstraStreamScope(t *testing.T) {
	const (
		on  = `{"reasoning":{"effort":"disabled"}}`
		api = `{"tools":[{"type":"clock"}],"reasoning":{"effort":null,"experimental":{"persistent":{"deadline":"24h"}}}}`
	)
	for _, tc := range []struct {
		name string
		body string
		want bool
	}{
		{"codex", on, true},
		{"api", api, true},
		{"effort-alias", `{"reasoning":{"effort":" Disabled "}}`, true},
		{"clock", `{"tools":[{"type":"clock"}],"store":false,"input":[{"type":"reasoning_deadline","deadline":"24h"}]}`, false},
		{"metadata", `{"metadata":{"reasoning":{"effort":"disabled"}},"input":"configuration_update disabled"}`, false},
		{"other-fields", `{"reasoning_effort":"disabled","output_config":{"effort":"disabled"},"thinking":{"type":"disabled"},"reasoning":{"mode":"persistent"}}`, false},
		{"empty", `{"reasoning":{"experimental":{"persistent":{}}}}`, false},
		{"wrong-type", `{"reasoning":{"experimental":{"persistent":true}}}`, false},
		{"fixed-and-deadline", `{"reasoning":{"effort":"max","experimental":{"persistent":{"deadline":"24h"}}}}`, false},
		{"not-array", `{"input":{"item":{"type":"configuration_update","reasoning":{"effort":"disabled"}}}}`, false},
		{"not-update", `{"input":[{"type":"message","reasoning":{"effort":"disabled"}}]}`, false},
		{"escaped", `{"input":[{"type":"configuration_\u0075pdate","reasoning":{"effort":"disa\u0062led"}}]}`, true},
		{"unknown-update", `{"input":[{"type":"configuration_update","reasoning":{"effort":"disabled"}},{"type":"configuration_update","reasoning":{"effort":"unknown"}}]}`, true},
		{"switched-back", `{"reasoning":{"effort":"disabled"},"input":[{"type":"configuration_update","reasoning":{"effort":"none"}},{"type":"configuration_update","reasoning":{"effort":""}}]}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, model := range []string{astraPersistentModel, "gpt-6.3-astra-2026-12-10"} {
				require.Equal(t, tc.want, sourcesVerifyAstraStreamID(model, []byte(tc.body)), model)
			}
			for _, model := range []string{"", "gpt-6.2-sol", "gpt-6.2-astra", "gpt-6.3-astra-preview", "gpt-6.3-sol"} {
				require.False(t, sourcesVerifyAstraStreamID(model, []byte(tc.body)), model)
			}
		})
	}
}

func TestSourcesAstraStreamScopeIsolation(t *testing.T) {
	account := newOpenAIImageGenerationControlTestAccount()
	body := []byte(astraPersistentCreate)
	ctx := withSourcesAstraStreamScope(t.Context(), astraPersistentModel, body)
	require.True(t, sourcesHTTPStreamChecksID(ctx, account))
	require.False(t, sourcesHTTPStreamChecksID(ctx, nil))
	require.False(t, sourcesHTTPStreamChecksID(ctx, &Account{Platform: PlatformGrok}))
	require.False(t, sourcesHTTPStreamChecksID(withSourcesAstraStreamScope(ctx, "gpt-6.2-sol", body), account))
	require.False(t, sourcesHTTPStreamChecksID(withSourcesAstraStreamScope(ctx, astraPersistentModel, nil), account))
	require.False(t, sourcesHTTPStreamChecksID(t.Context(), account))

	ctx = context.WithValue(t.Context(), sourcesResponseModeKey{}, sourcesSkipResponseID)
	ctx = context.WithValue(ctx, openAICachePrewarmKey{}, true)
	require.Equal(t, sourcesSkipResponseID, newSourcesResponsesStreamID(ctx).mode)
}
