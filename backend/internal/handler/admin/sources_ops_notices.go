package admin

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *AccountHandler) RegisterSourcesNotices(r *gin.RouterGroup, stepUp gin.HandlerFunc) {
	if stepUp == nil {
		stepUp = func(c *gin.Context) {
			c.Abort()
			writeNoticeError(c, service.ErrNoticeUnavailable)
		}
	}
	r.GET("/overview", h.noticeOverview)
	r.PUT("/settings", stepUp, h.noticeSettings)
	r.GET("/channels", h.noticeChannels)
	r.POST("/channels", stepUp, h.noticeSaveChannel)
	r.PUT("/channels/:id", stepUp, h.noticeSaveChannel)
	r.DELETE("/channels/:id", stepUp, h.noticeDeleteChannel)
	r.POST("/channels/:id/test", stepUp, h.noticeTestChannel)
	r.GET("/rules", h.noticeRules)
	r.GET("/targets", h.noticeTargets)
	r.POST("/rules", stepUp, h.noticeSaveRule)
	r.PUT("/rules/:id", stepUp, h.noticeSaveRule)
	r.DELETE("/rules/:id", stepUp, h.noticeDeleteRule)
	r.GET("/records", h.noticeRecords)
}

func writeNoticeError(c *gin.Context, err error) {
	var application *infraerrors.ApplicationError
	if errors.As(err, &application) && strings.HasPrefix(application.Reason, "NOTICE_") {
		response.ErrorWithDetails(c, infraerrors.Code(application), application.Message, application.Reason, nil)
		return
	}
	response.ErrorWithDetails(c, http.StatusServiceUnavailable, "Notification service is unavailable", "NOTICE_UNAVAILABLE", nil)
}

func noticeBody(c *gin.Context, dst any) bool {
	mediaType, _, err := mime.ParseMediaType(c.GetHeader("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeNoticeError(c, service.ErrNoticeInput)
		return false
	}
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 8192))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		writeNoticeError(c, service.ErrNoticeInput)
		return false
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		writeNoticeError(c, service.ErrNoticeInput)
		return false
	}
	return true
}

func noticeID(raw string, optional bool) (int64, error) {
	if raw == "" && optional {
		return 0, nil
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 || strconv.FormatInt(id, 10) != raw {
		return 0, service.ErrNoticeInput
	}
	return id, nil
}

func noticePage(c *gin.Context) (service.NoticePage, error) {
	page, err := noticeID(c.DefaultQuery("page", "1"), false)
	if err != nil || page > 1000000 {
		return service.NoticePage{}, service.ErrNoticeInput
	}
	size, err := noticeID(c.DefaultQuery("page_size", "20"), false)
	if err != nil || size > 100 {
		return service.NoticePage{}, service.ErrNoticeInput
	}
	return service.NoticePage{Page: int(page), Size: int(size)}, nil
}

func noticeActor(c *gin.Context) int64 {
	subject, _ := middleware.GetAuthSubjectFromContext(c)
	return subject.UserID
}

func (h *AccountHandler) noticeOverview(c *gin.Context) {
	s := h.operations(c)
	if s == nil {
		return
	}
	result, err := s.NoticeOverview(c.Request.Context())
	if err != nil {
		writeNoticeError(c, err)
		return
	}
	response.Success(c, result)
}

func (h *AccountHandler) noticeSettings(c *gin.Context) {
	s := h.operations(c)
	if s == nil {
		return
	}
	var req struct {
		Revision int64 `json:"revision"`
		Enabled  *bool `json:"enabled"`
	}
	if !noticeBody(c, &req) {
		return
	}
	if req.Enabled == nil {
		writeNoticeError(c, service.ErrNoticeInput)
		return
	}
	result, err := s.SaveNoticeConfig(c.Request.Context(), req.Revision, noticeActor(c), *req.Enabled)
	if err != nil {
		writeNoticeError(c, err)
		return
	}
	response.Success(c, result)
}

func (h *AccountHandler) noticeChannels(c *gin.Context) {
	s := h.operations(c)
	if s == nil {
		return
	}
	p, err := noticePage(c)
	if err != nil {
		writeNoticeError(c, err)
		return
	}
	items, total, err := s.ListNoticeChannels(c.Request.Context(), p, c.Query("kind"), c.Query("q"), c.Query("enabled"))
	if err != nil {
		writeNoticeError(c, err)
		return
	}
	response.Paginated(c, items, total, p.Page, p.Size)
}

func (h *AccountHandler) noticeSaveChannel(c *gin.Context) {
	s := h.operations(c)
	if s == nil {
		return
	}
	id, err := noticeID(c.Param("id"), c.Request.Method == http.MethodPost)
	if err != nil {
		writeNoticeError(c, err)
		return
	}
	var req service.NoticeChannelInput
	if !noticeBody(c, &req) {
		return
	}
	result, err := s.SaveNoticeChannel(c.Request.Context(), id, noticeActor(c), req)
	if err != nil {
		writeNoticeError(c, err)
		return
	}
	response.Success(c, result)
}

type noticeRevision struct {
	Revision int64 `json:"revision"`
}

func (h *AccountHandler) noticeDeleteChannel(c *gin.Context) {
	s := h.operations(c)
	if s == nil {
		return
	}
	id, err := noticeID(c.Param("id"), false)
	if err != nil {
		writeNoticeError(c, err)
		return
	}
	var req noticeRevision
	if !noticeBody(c, &req) {
		return
	}
	if err := s.DeleteNoticeChannel(c.Request.Context(), id, req.Revision, noticeActor(c)); err != nil {
		writeNoticeError(c, err)
		return
	}
	response.Success(c, gin.H{"deleted": true})
}

func (h *AccountHandler) noticeTestChannel(c *gin.Context) {
	s := h.operations(c)
	if s == nil {
		return
	}
	id, err := noticeID(c.Param("id"), false)
	if err != nil {
		writeNoticeError(c, err)
		return
	}
	var req struct {
		Revision  int64  `json:"revision"`
		RequestID string `json:"request_id"`
		Confirm   bool   `json:"confirm"`
	}
	if !noticeBody(c, &req) {
		return
	}
	if !req.Confirm {
		writeNoticeError(c, service.ErrNoticeInput)
		return
	}
	result, err := s.QueueNoticeTest(c.Request.Context(), id, req.Revision, noticeActor(c), req.RequestID)
	if err != nil {
		writeNoticeError(c, err)
		return
	}
	response.Accepted(c, result)
}

func (h *AccountHandler) noticeRules(c *gin.Context) {
	s := h.operations(c)
	if s == nil {
		return
	}
	p, err := noticePage(c)
	if err != nil {
		writeNoticeError(c, err)
		return
	}
	items, total, err := s.ListNoticeRules(c.Request.Context(), p, c.Query("scope"), c.Query("metric"), c.Query("q"), c.Query("enabled"))
	if err != nil {
		writeNoticeError(c, err)
		return
	}
	response.Paginated(c, items, total, p.Page, p.Size)
}

func (h *AccountHandler) noticeSaveRule(c *gin.Context) {
	s := h.operations(c)
	if s == nil {
		return
	}
	id, err := noticeID(c.Param("id"), c.Request.Method == http.MethodPost)
	if err != nil {
		writeNoticeError(c, err)
		return
	}
	var req service.NoticeRule
	if !noticeBody(c, &req) {
		return
	}
	result, err := s.SaveNoticeRule(c.Request.Context(), id, noticeActor(c), req)
	if err != nil {
		writeNoticeError(c, err)
		return
	}
	response.Success(c, result)
}

func (h *AccountHandler) noticeDeleteRule(c *gin.Context) {
	s := h.operations(c)
	if s == nil {
		return
	}
	id, err := noticeID(c.Param("id"), false)
	if err != nil {
		writeNoticeError(c, err)
		return
	}
	var req noticeRevision
	if !noticeBody(c, &req) {
		return
	}
	if err := s.DeleteNoticeRule(c.Request.Context(), id, req.Revision, noticeActor(c)); err != nil {
		writeNoticeError(c, err)
		return
	}
	response.Success(c, gin.H{"deleted": true})
}

func (h *AccountHandler) noticeRecords(c *gin.Context) {
	s := h.operations(c)
	if s == nil {
		return
	}
	p, err := noticePage(c)
	if err != nil {
		writeNoticeError(c, err)
		return
	}
	f := service.NoticeRecordFilters{Source: c.Query("source"), Event: c.Query("event"), Status: c.Query("status"),
		Metric: c.Query("metric"), WalletID: c.Query("wallet_id")}
	for _, input := range []struct {
		key string
		dst *int64
	}{{"account_id", &f.AccountID}, {"group_id", &f.GroupID}, {"channel_id", &f.ChannelID}} {
		*input.dst, err = noticeID(c.Query(input.key), true)
		if err != nil {
			writeNoticeError(c, err)
			return
		}
	}
	items, total, err := s.ListNoticeRecords(c.Request.Context(), p, f)
	if err != nil {
		writeNoticeError(c, err)
		return
	}
	response.Paginated(c, items, total, p.Page, p.Size)
}

func (h *AccountHandler) noticeTargets(c *gin.Context) {
	s := h.operations(c)
	if s == nil {
		return
	}
	p, err := noticePage(c)
	if err != nil {
		writeNoticeError(c, err)
		return
	}
	items, total, err := s.ListNoticeTargets(c.Request.Context(), p, c.Query("scope"), c.Query("metric"), c.Query("q"))
	if err != nil {
		writeNoticeError(c, err)
		return
	}
	response.Paginated(c, items, total, p.Page, p.Size)
}
