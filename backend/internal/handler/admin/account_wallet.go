package admin

import (
	"context"
	"strconv"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *AccountHandler) SetAccountWalletReader(reader *service.AccountWalletReader) {
	h.automaticWallet = reader
}

func (h *AccountHandler) SetWalletOverviewService(svc *service.WalletOverviewService) {
	h.walletOverview = svc
}

// GetWalletOverview returns every upstream wallet balance in one read-only
// payload. It never triggers an upstream query; freshness is whatever the
// background refresher and the Portal have already published.
func (h *AccountHandler) GetWalletOverview(c *gin.Context) {
	if h.walletOverview == nil {
		response.Error(c, 503, "Wallet overview unavailable")
		return
	}
	rateHours := 0
	if raw := c.Query("rate_hours"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || !service.ValidWalletRateHours(value) {
			response.BadRequest(c, "Invalid rate window")
			return
		}
		rateHours = value
	}
	includeCostReference := true
	if raw, exists := c.GetQuery("include_cost_reference"); exists {
		switch raw {
		case "true":
		case "false":
			includeCostReference = false
		default:
			response.BadRequest(c, "Invalid cost reference flag")
			return
		}
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 15*time.Second)
	defer cancel()
	now := time.Now().UTC()
	var overview service.WalletOverview
	var err error
	if includeCostReference {
		overview, err = h.walletOverview.Get(ctx, now, rateHours)
	} else if role, _ := middleware.GetUserRoleFromContext(c); role == service.RoleAdmin &&
		walletAdminID(c) > 0 && adminaccess.RestrictedFromContext(ctx) == nil {
		overview, err = h.walletOverview.GetBalancesWithDailyUsage(ctx, now, rateHours)
	} else {
		overview, err = h.walletOverview.GetBalances(ctx, now, rateHours)
	}
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, overview)
}

type renameWalletRowRequest struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

// RenameWalletRow changes only the overview display label. It never edits the
// upstream account, wallet membership, balance or alert rule.
func (h *AccountHandler) RenameWalletRow(c *gin.Context) {
	if h.walletOverview == nil {
		response.Error(c, 503, "Wallet overview unavailable")
		return
	}
	var req renameWalletRowRequest
	if !decodeWalletManagement(c, &req) {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	if err := h.walletOverview.Rename(ctx, req.Key, req.Name, walletAdminID(c)); err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"ok": true})
}

// GetAutomaticWallet uses the existing account configuration without disclosing it.
// The native administrator middleware is required; this endpoint never changes a binding.
func (h *AccountHandler) GetAutomaticWallet(c *gin.Context) {
	raw := c.Query("id")
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 || strconv.FormatInt(id, 10) != raw {
		response.BadRequest(c, "Invalid account ID")
		return
	}
	refresh := c.Query("refresh")
	if refresh != "" && refresh != "1" {
		response.BadRequest(c, "Invalid refresh flag")
		return
	}
	if h.automaticWallet == nil {
		response.Error(c, 503, "Balance reader unavailable")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), service.AccountWalletOperationTimeout)
	defer cancel()
	accounts, err := h.adminService.GetAccountsByIDs(ctx, []int64{id})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	if len(accounts) != 1 || accounts[0] == nil || accounts[0].ID != id {
		response.NotFound(c, "Account not found")
		return
	}
	identity := service.AccountWalletIdentity(accounts[0])
	scope, scopeErr := h.automaticWallet.Scope(ctx, accounts[0])
	if scopeErr != nil {
		response.ErrorFrom(c, scopeErr)
		return
	}
	var value service.AccountWallet
	if requestID := c.Query("request_id"); requestID != "" {
		if refresh != "1" || !service.ValidWalletRequestID(requestID) {
			response.BadRequest(c, "Invalid wallet request ID")
			return
		}
		value = h.automaticWallet.ReadAsync(ctx, accounts[0], requestID)
	} else {
		value = h.automaticWallet.Read(ctx, accounts[0], refresh == "1")
	}
	// Account edits during an upstream query must not expose a previous wallet result.
	current, err := h.adminService.GetAccountsByIDs(ctx, []int64{id})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	if len(current) != 1 || current[0] == nil || service.AccountWalletIdentity(current[0]) != identity {
		response.Error(c, 409, "Account changed; reload balances")
		return
	}
	currentScope, currentScopeErr := h.automaticWallet.Scope(ctx, current[0])
	if currentScopeErr != nil || currentScope != scope {
		response.Error(c, 409, "Wallet membership changed; reload balances")
		return
	}
	response.Success(c, value)
}
