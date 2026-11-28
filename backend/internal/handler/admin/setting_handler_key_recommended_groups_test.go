//go:build unit

package admin

import (
	"net/http"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/stretchr/testify/require"
)

// The recommended-groups settings follow the whole-document PUT rules: a key that is
// not sent (or sent as null) keeps its stored value, an empty list or empty string
// clears it, and the stored list is normalized on write.

func TestUpdateSettingsKeyRecommendedGroupsKeptWhenOmitted(t *testing.T) {
	h, repo := newStepUpSwitchTestHandler(t, map[string]string{
		service.SettingKeyKeyRecommendedGroupIDs: "4,2",
		service.SettingKeyKeyRecommendedLabel:    "Starter picks",
	})

	rec := doUpdateSettings(t, h, map[string]any{"risk_control_enabled": true}, nil)
	require.Equal(t, http.StatusOK, rec.Code)

	require.Equal(t, "4,2", repo.values[service.SettingKeyKeyRecommendedGroupIDs])
	require.Equal(t, "Starter picks", repo.values[service.SettingKeyKeyRecommendedLabel])
}

func TestUpdateSettingsKeyRecommendedGroupsKeptWhenSentAsNull(t *testing.T) {
	h, repo := newStepUpSwitchTestHandler(t, map[string]string{
		service.SettingKeyKeyRecommendedGroupIDs: "4,2",
		service.SettingKeyKeyRecommendedLabel:    "Starter picks",
	})

	rec := doUpdateSettings(t, h, map[string]any{
		"key_recommended_group_ids": nil,
		"key_recommended_label":     nil,
	}, nil)
	require.Equal(t, http.StatusOK, rec.Code)

	require.Equal(t, "4,2", repo.values[service.SettingKeyKeyRecommendedGroupIDs])
	require.Equal(t, "Starter picks", repo.values[service.SettingKeyKeyRecommendedLabel])
}

func TestUpdateSettingsKeyRecommendedGroupsWritesNormalizedList(t *testing.T) {
	h, repo := newStepUpSwitchTestHandler(t, map[string]string{})

	rec := doUpdateSettings(t, h, map[string]any{
		"key_recommended_group_ids": []int64{9, 0, 3, 9, -1, 5},
		"key_recommended_label":     "  Starter picks  ",
	}, nil)
	require.Equal(t, http.StatusOK, rec.Code)

	require.Equal(t, "9,3,5", repo.values[service.SettingKeyKeyRecommendedGroupIDs])
	require.Equal(t, "Starter picks", repo.values[service.SettingKeyKeyRecommendedLabel])
	require.Contains(t, rec.Body.String(), `"key_recommended_group_ids":[9,3,5]`)
}

func TestUpdateSettingsKeyRecommendedGroupsEmptyValuesClear(t *testing.T) {
	h, repo := newStepUpSwitchTestHandler(t, map[string]string{
		service.SettingKeyKeyRecommendedGroupIDs: "4,2",
		service.SettingKeyKeyRecommendedLabel:    "Starter picks",
	})

	rec := doUpdateSettings(t, h, map[string]any{
		"key_recommended_group_ids": []int64{},
		"key_recommended_label":     "",
	}, nil)
	require.Equal(t, http.StatusOK, rec.Code)

	require.Equal(t, "", repo.values[service.SettingKeyKeyRecommendedGroupIDs])
	require.Equal(t, "", repo.values[service.SettingKeyKeyRecommendedLabel])
	require.Contains(t, rec.Body.String(), `"key_recommended_group_ids":[]`)
}
