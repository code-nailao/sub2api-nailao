package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLoadClaudeOpenAICacheGroupIDs(t *testing.T) {
	for _, tt := range []struct {
		name    string
		yaml    string
		env     string
		want    []int64
		wantErr string
	}{
		{name: "default empty", want: []int64{}},
		{name: "empty YAML list", yaml: "[]", want: []int64{}},
		{name: "YAML list", yaml: "[17, 2147483650]", want: []int64{17, 2147483650}},
		{name: "environment list", env: " 17, 2147483650 ", want: []int64{17, 2147483650}},
		{name: "environment overrides YAML", yaml: "[17]", env: "23", want: []int64{23}},
		{name: "zero ID", yaml: "[17, 0]", wantErr: "gateway.claude_openai_cache_group_ids"},
		{name: "negative ID", env: "17, -23", wantErr: "gateway.claude_openai_cache_group_ids"},
		{name: "boolean", yaml: "[17, true]", wantErr: "gateway.claude_openai_cache_group_ids"},
		{name: "fraction", yaml: "[17, 23.5]", wantErr: "gateway.claude_openai_cache_group_ids"},
		{name: "scalar", yaml: `"17"`, wantErr: "gateway.claude_openai_cache_group_ids"},
		{name: "null ID", yaml: "[17, null]", wantErr: "gateway.claude_openai_cache_group_ids"},
		{name: "invalid environment item", yaml: "[23]", env: "17, typo", wantErr: "GATEWAY_CLAUDE_OPENAI_CACHE_GROUP_IDS"},
		{name: "missing environment item", env: "17, ,23", wantErr: "GATEWAY_CLAUDE_OPENAI_CACHE_GROUP_IDS"},
		{name: "environment overflow", env: "17,9223372036854775808", wantErr: "GATEWAY_CLAUDE_OPENAI_CACHE_GROUP_IDS"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			resetViperWithJWTSecret(t)
			t.Setenv("GATEWAY_CLAUDE_OPENAI_CACHE_GROUP_IDS", tt.env)
			yaml := "gateway: {}\n"
			if tt.yaml != "" {
				yaml = "gateway:\n  claude_openai_cache_group_ids: " + tt.yaml + "\n"
			}
			path := filepath.Join(t.TempDir(), "config.yaml")
			require.NoError(t, os.WriteFile(path, []byte(yaml), 0o600))
			t.Setenv("CONFIG_FILE", path)

			cfg, err := Load()
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				require.Nil(t, cfg)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tt.want, cfg.Gateway.ClaudeOpenAICacheGroupIDs)
		})
	}
}
