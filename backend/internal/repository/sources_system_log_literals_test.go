package repository

import (
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestSystemLogLiteralPatterns(t *testing.T) {
	for _, tc := range []struct{ name, text, pattern string }{
		{"plain", "  Timeout  ", "%Timeout%"},
		{"percent", "%", `%\%%`},
		{"underscore", "_", `%\_%`},
		{"backslash", `\`, `%\\%`},
		{"combined", ` a\_b%\ `, `%a\\\_b\%\\%`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			list, args, constrained := buildOpsSystemLogsWhere(&service.OpsSystemLogFilter{
				Component: "part_%", Level: " WARN ", Query: tc.text,
			})
			require.True(t, constrained)
			require.Equal(t, []any{"warn", "part_%", tc.pattern}, args)
			require.Equal(t, 4, strings.Count(list, "ILIKE $3"))
			cleanup, params, ok := buildOpsSystemLogsCleanupWhere(&service.OpsSystemLogCleanupFilter{
				Component: "part_%", Level: " WARN ", Query: tc.text,
			})
			require.True(t, ok)
			require.Equal(t, list, cleanup)
			require.Equal(t, args, params)
		})
	}
}

func TestSystemLogLiteralEmptyQuery(t *testing.T) {
	for _, q := range []string{"", " \n\t "} {
		list, args, constrained := buildOpsSystemLogsWhere(&service.OpsSystemLogFilter{Query: q})
		require.False(t, constrained)
		require.Empty(t, args)
		require.NotContains(t, list, "ILIKE")
		cleanup, params, ok := buildOpsSystemLogsCleanupWhere(&service.OpsSystemLogCleanupFilter{Query: q})
		require.False(t, ok)
		require.Empty(t, params)
		require.Equal(t, list, cleanup)
	}
}
