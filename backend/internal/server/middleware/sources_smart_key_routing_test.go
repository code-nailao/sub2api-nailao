//go:build unit

package middleware

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestSmartKeyAdmissionGuards(t *testing.T) {
	for _, google := range []bool{false, true} {
		for _, tc := range []struct {
			name   string
			status int
			edit   func(*service.APIKey)
		}{
			{"empty balance", 403, func(k *service.APIKey) { k.User.Balance = 0 }},
			{"expired", 403, func(k *service.APIKey) { d := time.Now().Add(-time.Minute); k.ExpiresAt = &d }},
			{"disabled by quota", 429, func(k *service.APIKey) { k.Status = service.StatusAPIKeyQuotaExhausted }},
			{"quota runtime", 429, func(k *service.APIKey) { k.Quota = 1; k.QuotaUsed = 1 }},
			{"subscription primary", 403, func(*service.APIKey) {}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				path := "/v1/responses"
				if google {
					path = "/v1beta/models/demo:generateContent"
				}
				recorder := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(recorder)
				c.Request = httptest.NewRequest(http.MethodPost, path, nil)
				key := &service.APIKey{Status: service.StatusAPIKeyActive, User: &service.User{Balance: 1}, Group: &service.Group{SubscriptionType: service.SubscriptionTypeSubscription}}
				tc.edit(key)
				calls := 0
				c.Set(smartKeyPickerContext, SmartKeyPicker(func(_ *gin.Context, k *service.APIKey, _ []byte) (*service.APIKey, func(), error) {
					calls++
					return k, nil, nil
				}))
				selected, finish := smartKeyAdmission(c, nil, key, &config.Config{}, google)
				require.Nil(t, selected)
				require.Nil(t, finish)
				require.True(t, c.IsAborted())
				require.Equal(t, tc.status, recorder.Code)
				if tc.name == "subscription primary" {
					require.Equal(t, 1, calls)
				} else {
					require.Zero(t, calls)
				}
			})
		}
	}
}

func TestSmartKeyErrorsRespectInboundProtocol(t *testing.T) {
	for _, tc := range []struct {
		path         string
		err          error
		status       int
		field, value string
	}{
		{"/v1/responses", service.ErrSmartRouteState, 409, "error.code", "route_state_unavailable"},
		{"/v1/chat/completions", service.ErrSmartRouteModel, 404, "error.code", "model_not_found"},
		{"/v1/responses", service.ErrNoAvailableAccounts, 503, "error.code", "route_unavailable"},
		{"/v1/responses", service.ErrGroupNotAllowed, 403, "error.code", "route_not_allowed"},
		{"/v1/messages", service.ErrGroupNotAllowed, 403, "error.type", "permission_error"},
		{"/v1/messages", service.ErrSmartRouteModel, 404, "error.type", "not_found_error"},
		{"/v1beta/models/m:generateContent", service.ErrNoAvailableAccounts, 503, "error.code", "503"},
		{"/v1/responses", errors.New("internal route details"), 503, "error.type", "server_error"},
	} {
		t.Run(tc.path+"/"+tc.value, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(recorder)
			c.Request = httptest.NewRequest(http.MethodPost, tc.path, nil)
			c.Set(smartKeyPickerContext, SmartKeyPicker(func(*gin.Context, *service.APIKey, []byte) (*service.APIKey, func(), error) { return nil, nil, tc.err }))
			selected, _ := pickSmartKey(c, nil, &service.APIKey{})
			require.Nil(t, selected)
			require.True(t, c.IsAborted())
			require.Equal(t, tc.status, recorder.Code)
			require.Equal(t, tc.value, gjson.Get(recorder.Body.String(), tc.field).String())
			require.NotContains(t, recorder.Body.String(), "internal route details")
		})
	}
}
