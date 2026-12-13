//go:build unit

package admin

import (
	"net/http"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestBillingMenuOrderSettings(t *testing.T) {
	h, repo := newStepUpSwitchTestHandler(t, map[string]string{})
	for _, tc := range []struct {
		body map[string]any
		want string
	}{
		{map[string]any{"billing_menu_order": []string{"orders", "orders", "unknown", "redeem"}}, "orders,redeem,purchase,vouchers"},
		{map[string]any{}, "orders,redeem,purchase,vouchers"},
		{map[string]any{"billing_menu_order": nil}, "orders,redeem,purchase,vouchers"},
		{map[string]any{"billing_menu_order": []string{}}, "purchase,vouchers,redeem,orders"},
	} {
		rec := doUpdateSettings(t, h, tc.body, nil)
		require.Equal(t, http.StatusOK, rec.Code)
		require.Equal(t, tc.want, repo.values[service.SettingKeyBillingMenuOrder])
		require.Contains(t, rec.Body.String(), `"billing_menu_order":[`)
	}
}
