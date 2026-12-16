//go:build unit

package service

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func TestParseKeyRecommendedGroupIDs(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want []int64
	}{
		{"empty", "", []int64{}},
		{"blank", "  \t\n ", []int64{}},
		{"ascii commas", "3,1,2", []int64{3, 1, 2}},
		{"chinese commas and whitespace", "3，1 2,\n4\t5", []int64{3, 1, 2, 4, 5}},
		{"dedupe keeps first occurrence", "5,2,5,2,7", []int64{5, 2, 7}},
		{"drops non-positive and invalid", "0,-3,abc,1.5,9,,x7,99999999999999999999", []int64{9}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseKeyRecommendedGroupIDs(tc.raw)
			require.NotNil(t, got)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestNormalizeKeyRecommendedGroupIDs(t *testing.T) {
	got := NormalizeKeyRecommendedGroupIDs(nil)
	require.NotNil(t, got)
	require.Empty(t, got)
	require.Equal(t, []int64{4, 2}, NormalizeKeyRecommendedGroupIDs([]int64{0, 4, -1, 4, 2}))
}

func TestFormatKeyRecommendedGroupIDs(t *testing.T) {
	require.Equal(t, "", FormatKeyRecommendedGroupIDs(nil))
	require.Equal(t, "3,1", FormatKeyRecommendedGroupIDs([]int64{3, 0, 3, 1}))
}

func TestNormalizeKeyRecommendedLabel(t *testing.T) {
	require.Equal(t, "Starter picks", NormalizeKeyRecommendedLabel("  Starter picks \t"))
	require.Equal(t, "", NormalizeKeyRecommendedLabel("   "))
}

func TestSettingService_GetPublicSettingsKeyRecommendedGroupsDefaultToEmpty(t *testing.T) {
	svc := NewSettingService(&settingPublicRepoStub{values: map[string]string{}}, &config.Config{})

	settings, err := svc.GetPublicSettings(context.Background())
	require.NoError(t, err)
	require.NotNil(t, settings.KeyRecommendedGroupIDs)
	require.Empty(t, settings.KeyRecommendedGroupIDs)
	require.Equal(t, "", settings.KeyRecommendedLabel)

	raw, err := json.Marshal(settings)
	require.NoError(t, err)
	require.Contains(t, string(raw), `"key_recommended_group_ids":[]`)
}

func TestSettingService_GetPublicSettingsKeyRecommendedGroupsNormalizesStoredValue(t *testing.T) {
	svc := NewSettingService(&settingPublicRepoStub{values: map[string]string{
		SettingKeyKeyRecommendedGroupIDs: "7，3,3,0,abc",
		SettingKeyKeyRecommendedLabel:    "  Starter picks ",
	}}, &config.Config{})

	settings, err := svc.GetPublicSettings(context.Background())
	require.NoError(t, err)
	require.Equal(t, []int64{7, 3}, settings.KeyRecommendedGroupIDs)
	require.Equal(t, "Starter picks", settings.KeyRecommendedLabel)
}

func TestSettingService_KeyRecommendedEnabledInitialization(t *testing.T) {
	repo := &forwardedIPMigrationRepoStub{values: map[string]string{}}
	svc := NewSettingService(repo, &config.Config{})
	require.NoError(t, svc.InitializeDefaultSettings(t.Context()))
	require.Equal(t, "true", repo.values[SettingKeyKeyRecommendedEnabled])
}

func TestSettingService_GetAllSettingsParsesKeyRecommendedGroups(t *testing.T) {
	svc := NewSettingService(&settingGetAllRepoStub{values: map[string]string{
		SettingKeyKeyRecommendedGroupIDs: "7,3 3",
		SettingKeyKeyRecommendedLabel:    "Starter picks",
	}}, &config.Config{})

	settings, err := svc.GetAllSettings(context.Background())
	require.NoError(t, err)
	require.True(t, settings.KeyRecommendedEnabled)
	require.Equal(t, []int64{7, 3}, settings.KeyRecommendedGroupIDs)
	require.Equal(t, "Starter picks", settings.KeyRecommendedLabel)
}

func TestSettingService_GetAllSettingsKeyRecommendedGroupsDefaultToEmpty(t *testing.T) {
	svc := NewSettingService(&settingGetAllRepoStub{values: map[string]string{}}, &config.Config{})

	settings, err := svc.GetAllSettings(context.Background())
	require.NoError(t, err)
	require.NotNil(t, settings.KeyRecommendedGroupIDs)
	require.Empty(t, settings.KeyRecommendedGroupIDs)
	require.Equal(t, "", settings.KeyRecommendedLabel)
}
