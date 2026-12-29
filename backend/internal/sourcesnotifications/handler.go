// Package sourcesnotifications derives console notifications from support records.
package sourcesnotifications

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/requestmodel"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/sourcesforecast"
	"github.com/gin-gonic/gin"
	"github.com/lib/pq"
)

type Handler struct {
	db       *sql.DB
	forecast *sourcesforecast.Engine
	now      func() time.Time
}

func New(db *sql.DB) *Handler { return &Handler{db: db, now: time.Now} }

// Register accepts either or both authenticated console roots.
func (h *Handler) Register(user, admin *gin.RouterGroup) {
	if user != nil {
		h.register(user, false, personalEvents)
	}
	if admin != nil {
		h.register(admin, true, personalEvents+adminEvents)
	}
}

var errInput = errors.New("请检查通知参数")

type action func(*gin.Context, int64, string) (any, error)

func (h *Handler) register(root *gin.RouterGroup, admin bool, events string) {
	visible := "WITH events AS (" + events + "), " + visibleNotifications
	endpoint := func(handle action) gin.HandlerFunc {
		return func(c *gin.Context) {
			c.Header("Cache-Control", "private, no-store")
			subject, ok := middleware.GetAuthSubjectFromContext(c)
			if !ok || subject.UserID <= 0 {
				response.Unauthorized(c, "请先登录")
				return
			}
			role, _ := middleware.GetUserRoleFromContext(c)
			method := c.GetString("auth_method")
			// User JWT middleware leaves auth_method unset. The admin
			// middleware always identifies interactive sessions explicitly.
			if (method != "" && method != "jwt") || (admin && (role != domain.RoleAdmin || method != "jwt")) {
				response.Forbidden(c, "无权访问通知")
				return
			}
			data, err := handle(c, subject.UserID, visible)
			switch err {
			case nil:
				response.Success(c, data)
			case errInput:
				response.BadRequest(c, errInput.Error())
			default:
				response.InternalError(c, "暂时无法处理通知，请稍后再试")
			}
		}
	}
	g := root.Group("/notifications")
	if !admin && h.forecast != nil {
		g.GET("/balance-forecast", endpoint(h.balanceForecast))
		g.PUT("/balance-forecast", endpoint(h.balanceForecast))
	}
	g.GET("", endpoint(h.list))
	g.GET("/unread", endpoint(h.unread))
	g.POST("/read", endpoint(h.read))
}

func (h *Handler) list(c *gin.Context, userID int64, visible string) (any, error) {
	page, size := response.ParsePagination(c)
	var data json.RawMessage
	err := h.db.QueryRowContext(c.Request.Context(), visible+pageSQL, userID, size, (page-1)*size).Scan(&data)
	return data, err
}

func (h *Handler) unread(c *gin.Context, userID int64, visible string) (any, error) {
	var count int64
	err := h.db.QueryRowContext(c.Request.Context(), visible+unreadSQL, userID).Scan(&count)
	return gin.H{"unread": count}, err
}

// Target IDs narrow the indexed lookups. Only an exact match against a
// currently visible, server-generated ID can produce a receipt.
var eventID = regexp.MustCompile(`^(?:wallet_eta|balance_low|balance_exhausted|balance_eta|ticket_new|ticket_reply|ticket_response|invoice_new|invoice_ready|invoice_rejected):([1-9][0-9]{0,18})(?::[1-9][0-9]{0,18}(?:\.[1-9][0-9]{0,18}){0,2})?$`)

func readSelection(c *gin.Context) (ids []string, targets []int64, err error) {
	body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 128<<10))
	if err != nil {
		return nil, nil, errInput
	}
	if _, conflict := requestmodel.ConflictingField("application/json", body); conflict {
		return nil, nil, errInput
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(body, &fields) != nil || len(fields) != 1 {
		return nil, nil, errInput
	}
	if string(fields["all"]) == "true" {
		return nil, nil, nil
	}
	if json.Unmarshal(fields["ids"], &ids) != nil || len(ids) == 0 || len(ids) > 1000 {
		return nil, nil, errInput
	}
	targets = make([]int64, len(ids))
	for i, id := range ids {
		match := eventID.FindStringSubmatch(id)
		if match == nil {
			return nil, nil, errInput
		}
		targets[i], err = strconv.ParseInt(match[1], 10, 64)
		if err != nil {
			return nil, nil, errInput
		}
	}
	return ids, targets, nil
}

func (h *Handler) read(c *gin.Context, userID int64, visible string) (any, error) {
	ids, targets, err := readSelection(c)
	if err != nil {
		return nil, err
	}
	query := visible + insertReadsSQL
	args := []any{userID}
	if ids != nil {
		query += " AND v.target_id = ANY($2::bigint[]) AND v.id = ANY($3::text[])"
		args = append(args, pq.Array(targets), pq.Array(ids))
	}
	_, err = h.db.ExecContext(c.Request.Context(), query+" ORDER BY v.id ON CONFLICT DO NOTHING", args...)
	return struct{}{}, err
}
