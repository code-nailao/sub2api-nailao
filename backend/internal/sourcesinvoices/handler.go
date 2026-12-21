// Package sourcesinvoices records requests and the results of offline invoicing.
package sourcesinvoices

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/requestmodel"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/sourcessupport"
	"github.com/gin-gonic/gin"
	"github.com/lib/pq"
)

type Handler struct {
	db           *sql.DB
	storage      invoiceStorage
	authCache    authInvalidator
	balanceCache balanceInvalidator
}

func New(db *sql.DB) *Handler { return &Handler{db: db} }

func (h *Handler) Register(user, admin *gin.RouterGroup) {
	if user != nil {
		g := user.Group("/invoices")
		g.GET("/headers", h.handle(false, h.headers))
		g.POST("/headers", h.handle(false, h.saveHeader))
		g.PUT("/headers/:id", h.handle(false, h.saveHeader))
		g.DELETE("/headers/:id", h.handle(false, h.deleteHeader))
		g.GET("/orders", h.handle(false, h.orders))
		g.GET("/:id/attachments/:fileId", h.handle(false, h.download(false, originalFile)))
		g.GET("/:id/pictures/:fileId", h.handle(false, h.download(false, pictureFile)))
		g.POST("/preview", h.handle(false, h.preview))
		g.POST("", h.handle(false, h.apply))
		g.GET("", h.handle(false, h.list))
	}
	if admin != nil {
		g := admin.Group("/invoices")
		g.GET("", h.handle(true, func(c *gin.Context, _ int64) (any, error) { return h.list(c, 0) }))
		g.GET("/orders", h.handle(true, func(c *gin.Context, _ int64) (any, error) { return h.orders(c, 0) }))
		g.GET("/policy", h.handle(true, h.getPolicy))
		g.PUT("/policy", h.handle(true, h.putPolicy))
		g.POST("/:id/finance", h.handle(true, h.finance))
		g.POST("/:id/reopen", h.handle(true, h.reopen))
		g.PATCH("/:id", h.handle(true, h.review))
		g.POST("/:id/attachments", h.handle(true, h.upload))
		g.GET("/:id/attachments/:fileId", h.handle(true, h.download(true, originalFile)))
		g.GET("/:id/pictures/:fileId", h.handle(true, h.download(true, pictureFile)))
	}
}

var (
	errInput            = errors.New("请检查提交的资料")
	errUnavailable      = errors.New("订单开票资格已变更，请刷新后重新选择")
	errReviewed         = errors.New("该申请已处理")
	errConfirmNotIssued = errors.New("该申请已交财务，请确认尚未开票后再驳回")
	errNumberTaken      = errors.New("该发票号码已被其他申请使用")
)

type action func(*gin.Context, int64) (any, error)

func (h *Handler) handle(admin bool, fn action) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		subject, ok := middleware.GetAuthSubjectFromContext(c)
		if !ok || subject.UserID <= 0 {
			response.Unauthorized(c, "请先登录")
			return
		}
		if admin {
			if role, ok := middleware.GetUserRoleFromContext(c); !ok || role != domain.RoleAdmin {
				response.Forbidden(c, "需要管理员权限")
				return
			}
		} else {
			writing := c.Request.Method != http.MethodGet
			if response.ErrorFrom(c, sourcessupport.CheckInvoice(c.Request.Context(), h.db, writing)) {
				return
			}
		}
		data, err := fn(c, subject.UserID)
		var pg *pq.Error
		switch {
		case err == nil:
			if !c.Writer.Written() {
				response.Success(c, data)
			}
		case err == errPictureResolution:
			response.ErrorWithDetails(c, http.StatusBadRequest, err.Error(), "INVOICE_PICTURE_RESOLUTION", nil)
		case err == errAttachment || err == errAttachmentTooLarge ||
			err == errPicture || err == errPictureLimit || err == errPictureNeedsOriginal:
			response.BadRequest(c, err.Error())
		case err == errStorage:
			response.ErrorWithDetails(c, http.StatusServiceUnavailable, err.Error(), "INVOICE_STORAGE_UNAVAILABLE", nil)
		case err == errFileVersion:
			response.Error(c, http.StatusConflict, err.Error())
		case err == errConfirmFee:
			response.ErrorWithDetails(c, http.StatusBadRequest, err.Error(), "INVOICE_FEE_CONFIRMATION_REQUIRED", nil)
		case err == errConfirmNotIssued:
			response.ErrorWithDetails(c, http.StatusBadRequest, err.Error(), "INVOICE_NOT_ISSUED_CONFIRMATION_REQUIRED", nil)
		case err == errLowBalance:
			response.ErrorWithDetails(c, http.StatusConflict, err.Error(), "INVOICE_INSUFFICIENT_BALANCE", nil)
		case err == errAlreadySubmitted:
			response.ErrorWithDetails(c, http.StatusConflict, err.Error(), "INVOICE_ALREADY_SUBMITTED", nil)
		case err == errPolicyConflict:
			response.ErrorWithDetails(c, http.StatusConflict, "开票设置已变更，请重新加载", "INVOICE_POLICY_CONFLICT", nil)
		case err == errPreviewChanged:
			response.ErrorWithDetails(c, http.StatusConflict, "订单、抬头或开票设置已变更，请重新预览", "INVOICE_PREVIEW_CHANGED", nil)
		case err == errInvoiceAmount:
			response.ErrorWithDetails(c, http.StatusBadRequest, err.Error(), "INVOICE_AMOUNT_INVALID", nil)
		case err == errBelowMinimum:
			response.ErrorWithDetails(c, http.StatusBadRequest, err.Error(), "INVOICE_BELOW_MINIMUM", nil)
		case err == errInput:
			response.BadRequest(c, errInput.Error())
		case err == errUnavailable || err == errReviewed || err == errNumberTaken:
			response.Error(c, http.StatusConflict, err.Error())
		case errors.Is(err, sql.ErrNoRows):
			response.NotFound(c, "记录不存在")
		case errors.As(err, &pg) && pg.Code == "23505":
			response.Error(c, http.StatusConflict, "抬头、订单或发票号码已存在")
		default:
			// Neither driver diagnostics nor submitted data belong in an error response.
			response.InternalError(c, "暂时无法处理发票请求")
		}
	}
}

func decode(c *gin.Context, v any) bool {
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 32<<10))
	if err != nil || !utf8.Valid(body) {
		return false
	}
	if _, conflict := requestmodel.ConflictingField("application/json", body); conflict {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(body))
	d.DisallowUnknownFields()
	return d.Decode(v) == nil && d.Decode(new(any)) == io.EOF
}

func pathID(c *gin.Context) (int64, error) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		return 0, errInput
	}
	return id, nil
}

func validEmail(s string) bool {
	if len(s) > 254 || !cleanText(s, 254) {
		return false
	}
	_, host, ok := strings.Cut(s, "@")
	if !ok || strings.Contains(host, "@") || !strings.Contains(host, ".") {
		return false
	}
	a, err := mail.ParseAddress(s)
	return err == nil && a.Address == s
}

func cleanText(s string, maxLen int) bool {
	return utf8.RuneCountInString(s) <= maxLen && strings.IndexFunc(s, unicode.IsControl) < 0
}

func validNote(s string) bool {
	return utf8.RuneCountInString(s) <= 160 && !strings.ContainsRune(s, 0)
}

func (h *Handler) write(ctx context.Context, f func(*sql.Tx) error) error {
	tx, err := h.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err = f(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// Page and total share a single statement snapshot, even for an empty page.
func (h *Handler) page(c *gin.Context, query string, args ...any) (json.RawMessage, error) {
	q := strings.TrimSpace(c.Query("q"))
	if !cleanText(q, 128) {
		return nil, errInput
	}
	page, size := response.ParsePagination(c)
	var data json.RawMessage
	err := h.db.QueryRowContext(c.Request.Context(), query, append(args, q, size, (page-1)*size)...).Scan(&data)
	return data, err
}
