package admin

import (
	"context"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
)

type walletOverviewChannelsRequest struct {
	AccountIDs   []int64 `json:"account_ids"`
	IncludeUsage *bool   `json:"include_usage"`
}

// GetWalletOverviewChannels powers the capacity and local usage columns. An
// explicit batch body avoids adding per-channel requests to the overview.
func (h *AccountHandler) GetWalletOverviewChannels(c *gin.Context) {
	if adminaccess.RestrictedFromContext(c.Request.Context()) != nil {
		response.Forbidden(c, "Full administrator access required")
		return
	}
	if h.walletOverview == nil {
		response.Error(c, 503, "Wallet overview unavailable")
		return
	}
	var req walletOverviewChannelsRequest
	if !decodeWalletManagement(c, &req) {
		return
	}
	includeUsage := req.IncludeUsage == nil || *req.IncludeUsage
	timeout := 10 * time.Second
	if includeUsage {
		// Leave room for account lookup and returning a timed-out usage result.
		timeout = 35 * time.Second
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), timeout)
	defer cancel()
	result, err := h.walletOverview.GetChannels(ctx, time.Now(), req.AccountIDs, includeUsage, h.concurrencyService)
	if response.ErrorFrom(c, err) {
		return
	}
	// The regular UI polls this read. It is not a configuration mutation.
	if c.GetString("auth_method") == "jwt" {
		middleware.SkipAudit(c)
	}
	response.Success(c, result)
}
