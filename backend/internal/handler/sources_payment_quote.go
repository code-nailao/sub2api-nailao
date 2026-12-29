package handler

import (
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// GetRechargeQuote computes a preview without creating an order or contacting a
// payment gateway. Resume tokens only supply the already signed checkout input.
func (h *PaymentHandler) GetRechargeQuote(c *gin.Context) {
	subject, ok := requireAuth(c)
	if !ok {
		return
	}
	var req CreateOrderRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid recharge quote request")
		return
	}
	if strings.TrimSpace(req.WechatResumeToken) != "" {
		claims, err := h.paymentService.ParseWeChatPaymentResumeToken(req.WechatResumeToken)
		if err != nil {
			response.ErrorFrom(c, err)
			return
		}
		if err := applyWeChatPaymentResumeClaims(&req, claims); err != nil {
			response.ErrorFrom(c, err)
			return
		}
	}
	if req.OrderType != "" && req.OrderType != payment.OrderTypeBalance {
		response.BadRequest(c, "Recharge quotes are available for balance orders only")
		return
	}
	quote, err := h.paymentService.QuoteBalanceRecharge(c.Request.Context(), service.CreateOrderRequest{
		UserID: subject.UserID, Amount: req.Amount, PaymentType: req.PaymentType,
		OrderType: payment.OrderTypeBalance,
	})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, quote)
}

// GetUSDTReference is independent of the payable fiat quote and order creation.
func (h *PaymentHandler) GetUSDTReference(c *gin.Context) {
	if _, ok := requireAuth(c); !ok {
		return
	}
	c.Header("Cache-Control", "private, no-store")
	ref, err := h.paymentService.USDTReference(c.Request.Context(), c.Query("payment_type"))
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, ref)
}
