package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestModelHubModeration(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mode   string
		action string
	}{
		{"keyword", ContentModerationModePreBlock, ContentModerationActionKeywordBlock},
		{"hash", ContentModerationModePreBlock, ContentModerationActionHashBlock},
		{"scanner", ContentModerationModePreBlock, ContentModerationActionBlock},
		{"observer", ContentModerationModeObserve, ContentModerationActionAllow},
		{"scanner error", ContentModerationModePreBlock, ContentModerationActionError},
		{"observer error", ContentModerationModeObserve, ContentModerationActionError},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const marker = "PRIVATE_INPUT"
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, err := io.ReadAll(r.Body)
				if err != nil || !strings.Contains(string(body), marker) {
					t.Error("scanner did not receive the original input")
				}
				if tc.action == ContentModerationActionError {
					http.Error(w, marker, http.StatusBadRequest)
					return
				}
				_ = json.NewEncoder(w).Encode(moderationAPIResponse{
					Model: marker, Results: []moderationAPIResult{{
						CategoryScores: map[string]float64{"violence": 0.99, marker: 1},
					}},
				})
			}))
			defer server.Close()

			cfg := defaultContentModerationConfig()
			cfg.Enabled, cfg.PreHashCheckEnabled, cfg.RecordNonHits = true, true, true
			cfg.Mode, cfg.BaseURL, cfg.APIKeys = tc.mode, server.URL, []string{"PLACEHOLDER"}
			cfg.ExcludedAccountIDs = []int64{1}
			if tc.action == ContentModerationActionKeywordBlock {
				cfg.BlockedKeywords = []string{marker}
			}
			raw, err := json.Marshal(cfg)
			require.NoError(t, err)
			cache := &contentModerationTestHashCache{hasResultUsed: true, hasResult: tc.action == ContentModerationActionHashBlock}
			repo := &contentModerationTestRepo{}
			svc := NewContentModerationService(&contentModerationTestSettingRepo{values: map[string]string{
				SettingKeyRiskControlEnabled:      "true",
				SettingKeyContentModerationConfig: string(raw),
			}}, repo, cache, nil, nil, nil, nil, nil)
			defer svc.Stop()

			input := ContentModerationCheckInput{
				UserID:     1,
				APIKeyName: marker,
				Protocol:   ContentModerationProtocolOpenAIImages,
				Body:       []byte(`{"prompt":"PRIVATE_INPUT","images":[{"image_url":"data:image/png;base64,aGVsbG8="}]}`),
			}
			ctx := WithMemoryOnlyModeration(context.Background())
			require.False(t, svc.ShouldDeferForAccountExclusion(ctx, input))
			require.True(t, svc.ShouldDeferForAccountExclusion(context.Background(), input))

			decision, err := svc.Check(ctx, input)
			require.NoError(t, err)
			require.Equal(t, tc.mode == ContentModerationModePreBlock && tc.action != ContentModerationActionError, decision.Blocked)
			require.Empty(t, decision.InputHash)
			require.NotContains(t, decision.Message, "hash:")
			log := requireContentModerationLogCount(t, repo, 1)[0]
			require.Equal(t, tc.action, log.Action)
			require.Empty(t, log.InputExcerpt)
			require.Empty(t, log.MatchedKeyword)
			require.Empty(t, log.Error)
			require.Empty(t, cache.snapshotRecorded())
			if tc.action != ContentModerationActionError && tc.action != ContentModerationActionHashBlock {
				require.True(t, log.Flagged)
				require.Equal(t, 1, log.ViolationCount)
			}

			status, err := svc.GetStatus(ctx)
			require.NoError(t, err)
			encoded, err := json.Marshal([]any{log, decision, status})
			require.NoError(t, err)
			require.NotContains(t, string(encoded), marker)
			require.NotContains(t, string(encoded), "aGVsbG8=")
		})
	}
}
