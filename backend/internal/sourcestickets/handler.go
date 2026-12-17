// Package sourcestickets provides the support ticket API for authenticated groups.
package sourcestickets

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/sourcessupport"
	"github.com/gin-gonic/gin"
)

type Handler struct {
	db      *sql.DB
	storage privateStorage
}

func New(db *sql.DB, storage ...privateStorage) *Handler {
	h := &Handler{db: db}
	if len(storage) > 0 {
		h.storage = storage[0]
	}
	return h
}

// Register accepts the authenticated roots, which may be wired separately.
func (h *Handler) Register(user, admin *gin.RouterGroup) {
	if user != nil {
		h.register(user, false)
	}
	if admin != nil {
		h.register(admin, true)
	}
}

func (h *Handler) register(root *gin.RouterGroup, staff bool) {
	group := root.Group("/tickets")
	group.GET("", h.endpoint(staff, h.list))
	group.GET("/:id", h.endpoint(staff, h.detail))
	group.GET("/:id/attachments/:attachmentID", h.endpoint(staff, h.image))
	group.POST("/:id/read", h.endpoint(staff, h.read))
	group.POST("/:id/messages", h.endpoint(staff, h.reply))
	group.PATCH("/:id", h.endpoint(staff, h.patch))
	if !staff {
		group.POST("", h.endpoint(false, h.create))
	}
}

type actor struct {
	id    int64
	staff bool
}

var (
	errInvalid    = errors.New("请检查工单参数")
	errForbidden  = errors.New("无权执行此操作")
	errClosed     = errors.New("工单已关闭，请先重新打开")
	errDailyLimit = errors.New("今日新建工单已达上限，北京时间明天零点后可再新建。已有工单可继续回复")
)

func (h *Handler) endpoint(staff bool, handle func(*gin.Context, actor, int64) (any, error)) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		subject, ok := middleware.GetAuthSubjectFromContext(c)
		if !ok || subject.UserID <= 0 {
			response.Unauthorized(c, "请先登录")
			return
		}
		if role, _ := middleware.GetUserRoleFromContext(c); staff && role != domain.RoleAdmin {
			response.Forbidden(c, errForbidden.Error())
			return
		}
		raw, hasID := c.Params.Get("id")
		if !staff {
			creating := c.Request.Method == http.MethodPost && !hasID
			if response.ErrorFrom(c, sourcessupport.CheckTicket(c.Request.Context(), h.db, creating)) {
				return
			}
		}
		var id int64
		if hasID {
			n, err := strconv.ParseUint(raw, 10, 63)
			if err != nil || n == 0 {
				response.BadRequest(c, "工单编号无效")
				return
			}
			id = int64(n)
		}
		data, err := handle(c, actor{id: subject.UserID, staff: staff}, id)
		switch err {
		case nil:
			if !c.Writer.Written() {
				response.Success(c, data)
			}
		case errImageInvalid:
			response.ErrorWithDetails(c, http.StatusBadRequest, err.Error(), "TICKET_IMAGE_INVALID", nil)
		case errImageLimit:
			response.ErrorWithDetails(c, http.StatusRequestEntityTooLarge, err.Error(), "TICKET_IMAGE_LIMIT", nil)
		case errStorage:
			response.ErrorWithDetails(c, http.StatusServiceUnavailable, err.Error(), "TICKET_STORAGE_UNAVAILABLE", nil)
		case errSubmissionConflict:
			response.ErrorWithDetails(c, http.StatusConflict, err.Error(), "TICKET_SUBMISSION_CONFLICT", nil)
		case errInvalid:
			response.BadRequest(c, err.Error())
		case errForbidden:
			response.Forbidden(c, err.Error())
		case errClosed:
			response.Error(c, http.StatusConflict, err.Error())
		case errDailyLimit:
			response.ErrorWithDetails(c, http.StatusConflict, err.Error(), "TICKET_DAILY_LIMIT", nil)
		case sql.ErrNoRows:
			response.NotFound(c, "工单不存在")
		default:
			response.InternalError(c, "工单操作失败，请稍后再试")
		}
	}
}

func decode(c *gin.Context, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 32<<10))
	dec.DisallowUnknownFields()
	return dec.Decode(dst) == nil && dec.Decode(new(any)) == io.EOF
}

func validText(s string, max int) bool {
	return s != "" && !strings.ContainsRune(s, 0) && utf8.ValidString(s) && utf8.RuneCountInString(s) <= max
}

func canonicalCategory(category string) string {
	switch category {
	case "usage":
		return "billing"
	case "feedback":
		return "other"
	}
	return category
}

func validCategory(category string) bool {
	switch category {
	case "api", "billing", "account", "other":
		return true
	}
	return false
}

func validStatus(status string) bool {
	switch status {
	case "open", "active", "waiting", "resolved", "closed":
		return true
	}
	return false
}
