package dto

import (
	"encoding/json"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestInvoiceEntryHistoryDTO(t *testing.T) {
	for kind, delta := range map[string]float64{"invoice_fee": -1, "invoice_refund": 1} {
		t.Run(kind, func(t *testing.T) {
			for _, tc := range []struct{ note, want string }{
				{"#7", "#7"}, {"#9223372036854775807", "#9223372036854775807"},
				{"", ""}, {"#", ""}, {"7", ""}, {"#0", ""}, {"#07", ""},
				{"#+7", ""}, {"#-7", ""}, {"#７", ""}, {"#9223372036854775808", ""},
				{" #7", ""}, {"#7\n", ""}, {"#7 extra", ""}, {"text #7", ""},
			} {
				original := service.RedeemCode{
					Type: kind, Status: service.StatusUsed, Code: "internal", Notes: tc.note, Value: delta,
				}
				entry := original
				user := RedeemCodeFromService(&entry)
				admin := RedeemCodeFromServiceAdmin(&entry)
				require.Equal(t, original, entry)
				require.Equal(t, *user, admin.RedeemCode)
				require.Equal(t, tc.want, admin.Notes, "input %q", tc.note)
				if tc.want == "" {
					require.Nil(t, user.Notes)
				} else {
					require.Equal(t, &tc.want, user.Notes)
				}
				for _, dto := range []any{user, admin} {
					raw, err := json.Marshal(dto)
					require.NoError(t, err)
					var got map[string]any
					require.NoError(t, json.Unmarshal(raw, &got))
					require.Empty(t, got["code"])
					require.Equal(t, kind, got["type"])
					require.Equal(t, delta, got["value"])
					require.Equal(t, service.StatusUsed, got["status"])
					if dto == user && tc.want == "" {
						require.NotContains(t, got, "notes")
					} else {
						require.Equal(t, tc.want, got["notes"])
					}
				}
			}
		})
	}
}

func TestInvoiceEntryPreservesLegacyDTOs(t *testing.T) {
	for _, kind := range []string{service.RedeemTypeBalance, service.AdjustmentTypeAdminBalance, service.AdjustmentTypeAdminConcurrency} {
		entry := service.RedeemCode{Type: kind, Code: "ordinary", Notes: "original"}
		user := RedeemCodeFromService(&entry)
		admin := RedeemCodeFromServiceAdmin(&entry)
		require.Equal(t, entry.Code, user.Code)
		require.Equal(t, entry.Code, admin.Code)
		require.Equal(t, entry.Notes, admin.Notes)
		if kind == service.RedeemTypeBalance {
			require.Nil(t, user.Notes)
		} else {
			require.Equal(t, &entry.Notes, user.Notes)
		}
	}
}
