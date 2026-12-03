package admin

import (
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *PaymentHandler) GetRechargeMethodPolicies(c *gin.Context) {
	policies, err := h.configService.GetRechargeMethodPolicies(c.Request.Context())
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	view, err := h.configService.ViewRechargeMethodPolicies(c.Request.Context(), policies)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, view)
}

func (h *PaymentHandler) UpdateRechargeMethodPolicies(c *gin.Context) {
	var req service.UpdateRechargeMethodPoliciesRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid recharge method policies")
		return
	}
	policies, err := h.configService.UpdateRechargeMethodPolicies(c.Request.Context(), req)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	view, err := h.configService.ViewRechargeMethodPolicies(c.Request.Context(), policies)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, view)
}
