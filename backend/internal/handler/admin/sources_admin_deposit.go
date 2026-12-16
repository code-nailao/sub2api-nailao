package admin

import (
	"context"
	"encoding/json"
	"math/big"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/handler/dto"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// Preserve the original JSON number for exact cent validation without changing
// the legacy float64 request fingerprint or its sub-cent adjustment semantics.
func (r *UpdateBalanceRequest) UnmarshalJSON(data []byte) error {
	type plain UpdateBalanceRequest
	if err := json.Unmarshal(data, (*plain)(r)); err != nil || (r.BonusCents == nil && r.CreditRef == nil) {
		return err
	}
	var raw struct {
		Balance json.RawMessage `json:"balance"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	r.rawBalance = raw.Balance
	return nil
}

func (h *UserHandler) addUserDeposit(c *gin.Context, userID int64, req UpdateBalanceRequest) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	role, _ := middleware.GetUserRoleFromContext(c)
	if !ok || subject.UserID <= 0 || role != service.RoleAdmin || c.GetString("auth_method") != service.AuditAuthMethodJWT ||
		adminaccess.FromContext(c.Request.Context()) != nil {
		response.Forbidden(c, "仅限管理员登录后充值")
		return
	}
	if req.Operation != "add" || userID <= 0 {
		response.BadRequest(c, "充值明细仅适用于增加余额")
		return
	}
	var ref string
	if json.Unmarshal(req.CreditRef, &ref) != nil || len(ref) != 36 {
		response.BadRequest(c, "请提供有效的充值编号")
		return
	}
	id, err := uuid.Parse(ref)
	if err != nil || id == uuid.Nil || !strings.EqualFold(c.GetHeader("Idempotency-Key"), ref) {
		response.BadRequest(c, "充值编号无效或与幂等键不一致")
		return
	}
	total, valid := new(big.Rat).SetString(string(req.rawBalance))
	if !valid {
		response.BadRequest(c, "到账总额无效")
		return
	}
	total.Mul(total, big.NewRat(100, 1))
	if !total.IsInt() || !total.Num().IsInt64() || total.Sign() <= 0 || total.Num().Int64() > service.MaxAdminDepositCents {
		response.BadRequest(c, "到账总额需在有效范围内且精确到分")
		return
	}
	var bonus *int64
	if json.Unmarshal(req.BonusCents, &bonus) != nil || bonus == nil || *bonus < 0 || *bonus > total.Num().Int64() {
		response.BadRequest(c, "其中赠送须为整数分，且在零和到账总额之间")
		return
	}
	in := service.AdminDepositInput{
		UserID: userID, AdminID: subject.UserID, TotalCents: total.Num().Int64(),
		BonusCents: *bonus, CreditRef: id, Notes: req.Notes,
	}
	executeAdminIdempotentJSON(c, "admin.users.balance.update", in, service.DefaultWriteIdempotencyTTL(), func(ctx context.Context) (any, error) {
		user, err := h.adminService.AddUserDeposit(ctx, in)
		if err != nil {
			return nil, err
		}
		return dto.UserFromServiceAdmin(user), nil
	})
}
