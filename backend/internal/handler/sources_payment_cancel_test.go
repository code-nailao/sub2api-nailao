//go:build unit

package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/handler/admin"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestPaymentCancelVerificationPendingResponse(t *testing.T) {
	ctx := context.Background()
	client, _ := newWebhookRefreshClient(t)
	user, err := client.User.Create().SetEmail("test@example.invalid").SetPasswordHash("test").Save(ctx)
	require.NoError(t, err)
	order, err := client.PaymentOrder.Create().SetUserID(user.ID).SetUserName(user.Username).SetUserEmail(user.Email).
		SetOrderType(payment.OrderTypeBalance).SetAmount(1).SetPayAmount(1).SetRechargeCode("test").
		SetProviderKey(payment.TypeBEPusdt).SetPaymentType("usdt_bsc").SetPaymentTradeNo("").
		SetOutTradeNo(payment.BEPusdtOrderPrefix + "pending").SetStatus(service.OrderStatusPending).
		SetExpiresAt(time.Now().Add(time.Hour)).SetClientIP("").SetSrcHost("example.invalid").Save(ctx)
	require.NoError(t, err)
	svc := service.NewPaymentService(client, payment.NewRegistry(), nil, nil, nil, nil, nil, nil, nil)
	userCancel := NewPaymentHandler(svc, nil).CancelOrder
	adminCancel := admin.NewPaymentHandler(svc, nil).CancelOrder
	for _, tc := range []struct {
		name   string
		handle gin.HandlerFunc
		userID int64
		status int
		reason string
	}{
		{"other-user", userCancel, user.ID + 1, http.StatusForbidden, "FORBIDDEN"},
		{"owner", userCancel, user.ID, http.StatusConflict, "PAYMENT_VERIFICATION_PENDING"},
		{"admin", adminCancel, 0, http.StatusConflict, "PAYMENT_VERIFICATION_PENDING"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost, "/", nil)
			c.Params = gin.Params{{Key: "id", Value: strconv.FormatInt(order.ID, 10)}}
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: tc.userID})
			tc.handle(c)
			require.Equal(t, tc.status, rec.Code)
			var body response.Response
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
			require.Equal(t, tc.status, body.Code)
			require.Equal(t, tc.reason, body.Reason)
			require.Nil(t, body.Data)
			if tc.status == http.StatusConflict {
				require.Contains(t, body.Message, "Do not pay again")
			}
		})
	}
	saved, err := client.PaymentOrder.Get(ctx, order.ID)
	require.NoError(t, err)
	require.Equal(t, service.OrderStatusPending, saved.Status)
	require.Nil(t, saved.PaidAt)
}
