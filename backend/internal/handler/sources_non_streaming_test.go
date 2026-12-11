//go:build unit

package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestSourcesNonStreamingSelectionError(t *testing.T) {
	for _, tc := range []struct {
		name        string
		stream      bool
		unsupported bool
		err         error
		want        bool
	}{
		{"unsupported", false, true, service.ErrNoAvailableAccounts, true},
		{"queue_configuration_changed", false, true, service.ErrNonStreamingAccountUnsupported, true},
		{"busy_supporting_account", false, false, service.ErrNoAvailableAccounts, false},
		{"streaming_unchanged", true, true, service.ErrNoAvailableAccounts, false},
		{"unknown_400_not_reclassified", false, true, errors.New("400 invalid request"), false},
		{"lookup_failure_not_reclassified", false, false, errors.New("lookup failure"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil).WithContext(service.WithTextGenerationStream(context.Background(), tc.stream))
			fd := &fakeDiagnoser{resp: service.ModelAvailabilityDiagnosis{HasAccountsInPool: true, HasModelSupport: true, NonStreamingUnsupported: tc.unsupported}}
			got := respondNonStreamingSelectionError(c, fd, &service.APIKey{GroupID: ptrInt64(81)}, "test-model", service.PlatformOpenAI, tc.err)
			require.Equal(t, tc.want, got)
			if tc.want {
				require.Equal(t, http.StatusBadRequest, w.Code)
				require.JSONEq(t, `{"error":{"type":"invalid_request_error","code":"non_streaming_not_supported","message":"当前分组暂无支持非流式请求的账号"}}`, w.Body.String())
				require.True(t, service.HasOpsClientBusinessLimited(c))
				require.Empty(t, w.Header().Get("Retry-After"))
			} else {
				require.Empty(t, w.Body.String())
			}
		})
	}
}
