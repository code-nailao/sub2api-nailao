//go:build unit

package admin

import (
	"net/http"
	"strconv"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// The recommended-groups settings follow the whole-document PUT rules: a key that is
// not sent (or sent as null) keeps its stored value, an empty list or empty string
// clears it, and the stored list is normalized on write.

func TestUpdateSettingsKeyRecommendedGroupsKeptWhenOmitted(t *testing.T) {
	h, repo := newStepUpSwitchTestHandler(t, map[string]string{
		service.SettingKeyKeyRecommendedEnabled:  "false",
		service.SettingKeyKeyRecommendedGroupIDs: "4,2",
		service.SettingKeyKeyRecommendedLabel:    "Starter picks",
	})

	rec := doUpdateSettings(t, h, map[string]any{"risk_control_enabled": true}, nil)
	require.Equal(t, http.StatusOK, rec.Code)

	require.NotContains(t, repo.lastUpdates, service.SettingKeyKeyRecommendedEnabled)
	require.Equal(t, "false", gjson.GetBytes(rec.Body.Bytes(), "data.key_recommended_enabled").Raw)
	require.Equal(t, "4,2", repo.values[service.SettingKeyKeyRecommendedGroupIDs])
	require.Equal(t, "Starter picks", repo.values[service.SettingKeyKeyRecommendedLabel])
}

func TestUpdateSettingsKeyRecommendedGroupsKeptWhenSentAsNull(t *testing.T) {
	h, repo := newStepUpSwitchTestHandler(t, map[string]string{
		service.SettingKeyKeyRecommendedEnabled:  "false",
		service.SettingKeyKeyRecommendedGroupIDs: "4,2",
		service.SettingKeyKeyRecommendedLabel:    "Starter picks",
	})

	rec := doUpdateSettings(t, h, map[string]any{
		"key_recommended_enabled":   nil,
		"key_recommended_group_ids": nil,
		"key_recommended_label":     nil,
	}, nil)
	require.Equal(t, http.StatusOK, rec.Code)

	require.Nil(t, repo.lastUpdates)
	require.Equal(t, "false", repo.values[service.SettingKeyKeyRecommendedEnabled])
	require.Equal(t, "4,2", repo.values[service.SettingKeyKeyRecommendedGroupIDs])
	require.Equal(t, "Starter picks", repo.values[service.SettingKeyKeyRecommendedLabel])
}

func TestUpdateSettingsKeyRecommendedEnabledKeepsSelections(t *testing.T) {
	h, repo := newStepUpSwitchTestHandler(t, map[string]string{
		service.SettingKeyKeyRecommendedGroupIDs: "4,2",
		service.SettingKeyKeyRecommendedLabel:    "Starter picks",
	})
	var invalidations int
	h.settingService.SetOnUpdateCallback(func() { invalidations++ })
	for _, enabled := range []bool{false, true} {
		before, err := h.settingService.GetAllSettings(t.Context())
		require.NoError(t, err)
		rec := doUpdateSettings(t, h, map[string]any{"key_recommended_enabled": enabled}, nil)
		require.Equal(t, http.StatusOK, rec.Code)
		require.Equal(t, map[string]string{service.SettingKeyKeyRecommendedEnabled: strconv.FormatBool(enabled)}, repo.lastUpdates)
		data := gjson.GetBytes(rec.Body.Bytes(), "data")
		require.Equal(t, enabled, data.Get("key_recommended_enabled").Value())
		require.JSONEq(t, "[4,2]", data.Get("key_recommended_group_ids").Raw)
		require.Equal(t, "Starter picks", data.Get("key_recommended_label").String())

		after, err := h.settingService.GetAllSettings(t.Context())
		require.NoError(t, err)
		require.Equal(t, []string{"key_recommended_enabled"}, diffSettings(before, after, nil, nil, UpdateSettingsRequest{}))
		public, err := h.settingService.GetPublicSettings(t.Context())
		require.NoError(t, err)
		if enabled {
			require.Equal(t, []int64{4, 2}, public.KeyRecommendedGroupIDs)
		} else {
			require.Equal(t, []int64{}, public.KeyRecommendedGroupIDs)
		}
	}
	require.Equal(t, 2, invalidations)
}

func TestUpdateSettingsKeyRecommendedGroupsMixedSave(t *testing.T) {
	h, repo := newStepUpSwitchTestHandler(t, map[string]string{})
	rec := doUpdateSettings(t, h, map[string]any{
		"compact_home_enabled":      true,
		"key_recommended_enabled":   false,
		"key_recommended_group_ids": []int64{4, 2, 4},
		"key_recommended_label":     " Starter picks ",
	}, nil)
	require.Equal(t, http.StatusOK, rec.Code)
	require.Equal(t, "true", repo.values[service.SettingKeyCompactHomeEnabled])
	require.Equal(t, "false", repo.values[service.SettingKeyKeyRecommendedEnabled])
	require.Equal(t, "4,2", repo.values[service.SettingKeyKeyRecommendedGroupIDs])
	require.Equal(t, "Starter picks", repo.values[service.SettingKeyKeyRecommendedLabel])
	data := gjson.GetBytes(rec.Body.Bytes(), "data")
	require.Equal(t, false, data.Get("key_recommended_enabled").Value())
	require.JSONEq(t, "[4,2]", data.Get("key_recommended_group_ids").Raw)
	require.Equal(t, "Starter picks", data.Get("key_recommended_label").String())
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
