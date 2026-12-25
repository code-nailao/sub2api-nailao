package handler

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"time"

	app "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/sourcesteams"
	"github.com/gin-gonic/gin"
)

type SourcesTeamsHandler struct {
	VerifyHold sourcesteams.HoldCost
	DB         *sql.DB
	Keys       *service.APIKeyService
	Billing    interface {
		AcquireTeamDepositFence(context.Context, int64) (func(), error)
		InvalidateUserBalance(context.Context, int64) error
	}
}

func (h *SourcesTeamsHandler) SimpleMode() bool { return h.Keys.TeamSimpleMode() }

func (h *Handlers) TeamStepUp(settings *service.SettingService) gin.HandlerFunc {
	return gin.HandlerFunc(middleware.NewStepUpAuthMiddleware(h.Totp.totpService, h.User.userService, settings))
}

func teamID(v string) int64 {
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < 1 {
		return -1
	}
	return n
}

func teamBody[T any](c *gin.Context, fn func(*sourcesteams.Session, T) (any, error)) sourcesteams.Action {
	var v T
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&v) != nil || decoder.Decode(new(any)) != io.EOF {
		return nil
	}
	return func(s *sourcesteams.Session) (any, error) { return fn(s, v) }
}

type teamSecret struct {
	Token string `json:"token"`
}
type teamPassword struct {
	Password string `json:"password"`
}

func (h *SourcesTeamsHandler) teamAction(c *gin.Context, op string, admin bool, fence func() error) sourcesteams.Action {
	page, size := response.ParsePagination(c)
	size = min(size, 100)
	uid, iid := teamID(c.Param("user_id")), teamID(c.Param("invite_id"))
	switch op {
	case "settings":
		return func(s *sourcesteams.Session) (any, error) {
			settings := s.Settings
			if h.SimpleMode() {
				settings.Enabled = false
			}
			return settings, nil
		}
	case "configure":
		return teamBody(c, func(s *sourcesteams.Session, v sourcesteams.Settings) (any, error) {
			if h.SimpleMode() && v.Enabled {
				return nil, sourcesteams.ErrForbidden
			}
			return s.UpdateSettings(v)
		})
	case "search":
		filter := int64(0)
		if v := c.Query("user_id"); v != "" {
			filter = teamID(v)
		}
		return func(s *sourcesteams.Session) (any, error) {
			return s.Search(page, size, c.Query("search"), c.Query("status"), filter)
		}
	case "mine":
		return (*sourcesteams.Session).Mine
	case "detail":
		return (*sourcesteams.Session).Detail
	case "create":
		return teamBody(c, (*sourcesteams.Session).Create)
	case "update":
		return teamBody(c, func(s *sourcesteams.Session, v sourcesteams.TeamInput) (any, error) {
			if h.SimpleMode() && v.Status != nil && *v.Status == "active" {
				return nil, sourcesteams.ErrForbidden
			}
			return s.Update(v)
		})
	case "members":
		return (*sourcesteams.Session).Members
	case "leave":
		return (*sourcesteams.Session).Leave
	case "edit":
		return teamBody(c, func(s *sourcesteams.Session, v sourcesteams.MemberInput) (any, error) {
			if h.VerifyHold == nil {
				return nil, sourcesteams.ErrBusy
			}
			return s.EditMember(uid, v, h.VerifyHold)
		})
	case "remove", "reset":
		return func(s *sourcesteams.Session) (any, error) { return s.MemberAction(uid, op, sourcesteams.MemberInput{}) }
	case "transfer":
		return teamBody(c, (*sourcesteams.Session).Transfer)
	case "dissolve":
		if admin {
			return func(s *sourcesteams.Session) (any, error) { return s.Dissolve("") }
		}
		return teamBody(c, func(s *sourcesteams.Session, v teamPassword) (any, error) { return s.Dissolve(v.Password) })
	case "receipt":
		return teamBody(c, (*sourcesteams.Session).Receipt)
	case "deposit", "withdraw":
		return teamBody(c, func(s *sourcesteams.Session, v sourcesteams.TransferInput) (any, error) {
			return s.Move(v, op == "withdraw", fence)
		})
	case "ledger":
		return func(s *sourcesteams.Session) (any, error) { return s.Ledger(page, size) }
	case "invite":
		return teamBody(c, (*sourcesteams.Session).Invite)
	case "invitations":
		return (*sourcesteams.Session).Invitations
	case "inbox":
		return (*sourcesteams.Session).Inbox
	case "revoke":
		return func(s *sourcesteams.Session) (any, error) { return s.Revoke(iid) }
	case "accept", "decline", "preview":
		if iid > 0 {
			return func(s *sourcesteams.Session) (any, error) { return s.Respond(iid, "", op) }
		}
		return teamBody(c, func(s *sourcesteams.Session, v teamSecret) (any, error) { return s.Respond(0, v.Token, op) })
	}
	return nil
}

// Endpoint parses the body before taking database locks. Admin status is a
// property of the mounted route and cannot be requested by the client.
func (h *SourcesTeamsHandler) Endpoint(admin bool, op string) gin.HandlerFunc {
	return func(c *gin.Context) {
		subject, ok := middleware.GetAuthSubjectFromContext(c)
		if !ok || subject.UserID <= 0 {
			response.Unauthorized(c, "请先登录")
			return
		}
		var id int64
		for _, p := range c.Params {
			if teamID(p.Value) < 1 {
				response.BadRequest(c, "编号无效")
				return
			}
			if p.Key == "id" {
				id = teamID(p.Value)
			}
		}
		if !admin && h.SimpleMode() {
			if op == "mine" {
				response.Success(c, gin.H{"enabled": false, "teams": []any{}})
			} else {
				response.Forbidden(c, "简易模式不支持团队协作")
			}
			return
		}
		ctx, cancelRequest := context.WithTimeout(c.Request.Context(), 12*time.Second)
		defer cancelRequest()
		var release func()
		defer func() {
			if release != nil {
				release()
			}
		}()
		action := h.teamAction(c, op, admin, func() error {
			if h.Billing == nil {
				return service.ErrBillingServiceUnavailable
			}
			var err error
			release, err = h.Billing.AcquireTeamDepositFence(ctx, subject.UserID)
			return err
		})
		if action == nil {
			response.BadRequest(c, "请求格式无效")
			return
		}
		data, changed, err := sourcesteams.Run(ctx, h.DB, subject.UserID, id, admin, c.Request.Method != "GET" && op != "preview" && op != "receipt", action)
		if err != nil {
			// Driver errors may include private data. Return only classified errors.
			status, result := app.ToHTTP(err)
			if status >= 500 {
				response.InternalError(c, "团队操作暂未完成")
				return
			}
			response.ErrorWithDetails(c, status, result.Message, result.Reason, nil)
			return
		}
		if len(changed) > 0 {
			invalidate, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
			defer cancel()
			seen := make(map[int64]bool)
			for _, user := range changed {
				if seen[user] {
					continue
				}
				seen[user] = true
				if h.Billing != nil {
					_ = h.Billing.InvalidateUserBalance(invalidate, user)
				}
				if h.Keys != nil {
					h.Keys.InvalidateAuthCacheByUserID(invalidate, user)
				}
			}
		}
		response.Success(c, data)
	}
}
