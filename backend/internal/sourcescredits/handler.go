// Package sourcescredits registers receipts against completed balance adjustments.
package sourcescredits

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/requestmodel"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/gin-gonic/gin"
)

type Handler struct {
	db *sql.DB
}

func New(db *sql.DB) *Handler { return &Handler{db: db} }

// Register only exposes the administrator endpoints, even when wired separately.
func (h *Handler) Register(_ *gin.RouterGroup, admin *gin.RouterGroup) {
	if admin == nil {
		return
	}
	admin.GET("/invoices/credits", forAdmin(h.list))
	admin.POST("/invoices/credits", forAdmin(h.create))
}

func forAdmin(handle func(*gin.Context, int64)) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		subject, ok := middleware.GetAuthSubjectFromContext(c)
		if !ok || subject.UserID <= 0 {
			response.Unauthorized(c, "请先登录")
			return
		}
		if role, _ := middleware.GetUserRoleFromContext(c); role != domain.RoleAdmin {
			response.Forbidden(c, "仅管理员可操作")
			return
		}
		handle(c, subject.UserID)
	}
}

func (h *Handler) list(c *gin.Context, _ int64) {
	query, err := url.ParseQuery(c.Request.URL.RawQuery)
	if err != nil || len(query["user_id"]) != 1 {
		response.BadRequest(c, "请指定一位用户")
		return
	}
	id, err := strconv.ParseUint(query.Get("user_id"), 10, 63)
	if err != nil || id == 0 {
		response.BadRequest(c, "用户编号无效")
		return
	}
	items, err := h.recent(c.Request.Context(), int64(id))
	if err != nil {
		response.InternalError(c, "暂时无法查询入账记录")
		return
	}
	response.Success(c, gin.H{"items": items})
}

type registration struct {
	UserID         int64  `json:"user_id"`
	AdjustmentID   int64  `json:"adjustment_id"`
	Source         string `json:"source"`
	PaidCents      *int64 `json:"paid_cents"`
	PrincipalCents *int64 `json:"principal_cents"`
	Reference      string `json:"reference"`
}

// Only accept a short internal reference. Exclude phone/card-like numbers,
// even if separated into groups, and common wallet address formats.
var (
	referenceFormat = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,39}$`)
	accountLike     = regexp.MustCompile(`^([0-9][._-]*){7,}$|^[Tt][A-Za-z0-9]{33}$|^[A-Fa-f0-9]{40}$`)
)

func (r *registration) validAmounts() bool {
	if r.PaidCents == nil || r.PrincipalCents == nil {
		return false
	}
	const maxSafeInteger = 1<<53 - 1 // JSON numbers must round-trip through the console.
	switch r.Source {
	case "gift":
		return *r.PaidCents == 0 && *r.PrincipalCents == 0
	case "transfer", "u":
		return *r.PaidCents > 0 && *r.PaidCents <= maxSafeInteger &&
			*r.PrincipalCents > 0 && *r.PrincipalCents <= maxSafeInteger
	default:
		return false
	}
}

func decode(c *gin.Context, r *registration) bool {
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 4<<10))
	if err != nil {
		return false
	}
	if _, duplicate := requestmodel.ConflictingField("application/json", body); duplicate {
		return false
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	return dec.Decode(r) == nil && dec.Decode(new(any)) == io.EOF
}

func (h *Handler) create(c *gin.Context, adminID int64) {
	var r registration
	if !decode(c, &r) || r.UserID <= 0 || r.AdjustmentID <= 0 || !r.validAmounts() {
		response.BadRequest(c, "请核对用户、调账记录、来源及金额")
		return
	}
	r.Reference = strings.TrimSpace(r.Reference)
	if !referenceFormat.MatchString(r.Reference) || accountLike.MatchString(r.Reference) {
		response.BadRequest(c, "请使用不超过 40 位的站内凭证号，勿填写账号或个人信息")
		return
	}
	r.Reference = strings.ToUpper(r.Reference)

	id, err := h.insert(c.Request.Context(), adminID, r)
	switch {
	case err == nil:
		response.Success(c, gin.H{"id": id, "registered": true})
	case errors.Is(err, sql.ErrNoRows):
		response.BadRequest(c, "未找到可登记的入账记录，请刷新核对")
	case errors.Is(err, errMismatch):
		response.BadRequest(c, "本金与赠送之和须等于原入账金额")
	case errors.Is(err, errDuplicate):
		response.Error(c, http.StatusConflict, "该调账记录或凭证号已登记")
	default:
		response.InternalError(c, "登记结果未确认，请刷新核对")
	}
}
