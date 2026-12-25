package admin

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *AccountHandler) RegisterSourcesSites(r *gin.RouterGroup, stepUp gin.HandlerFunc) {
	r.GET("", h.sourcesOpsSiteEndpoint(h.sourcesOpsSiteList))
	r.GET("/site", h.sourcesOpsSiteEndpoint(h.sourcesOpsSiteDetail))
	r.GET("/assets", h.sourcesOpsSiteEndpoint(h.sourcesOpsSiteAssets))
	r.GET("/history", h.sourcesOpsSiteEndpoint(h.sourcesOpsSiteHistory))
	r.GET("/sites/:site_id/notices", h.sourcesOpsSiteEndpoint(sourcesOpsSiteNotices))
	r.GET("/sites/:site_id/activity", h.sourcesOpsSiteEndpoint(sourcesOpsSiteActivity))
	r.POST("/import/preview", h.sourcesOpsSiteEndpoint(h.sourcesOpsSiteImport(false)))

	writes := r.Group("", stepUp)
	writes.POST("/sites", h.sourcesOpsSiteEndpoint(sourcesOpsSiteCreate))
	writes.PUT("/sites/:site_id", h.sourcesOpsSiteEndpoint(sourcesOpsSiteUpdate))
	writes.PUT("/sites/:site_id/links", h.sourcesOpsSiteEndpoint(h.sourcesOpsSiteLink))
	writes.POST("/sites/:site_id/notices", h.sourcesOpsSiteEndpoint(sourcesOpsSiteSaveNotice(false)))
	writes.PUT("/sites/:site_id/notices/:notice_id", h.sourcesOpsSiteEndpoint(sourcesOpsSiteSaveNotice(true)))
	writes.DELETE("/sites/:site_id/notices/:notice_id", h.sourcesOpsSiteEndpoint(sourcesOpsSiteDeleteNotice))
	writes.POST("/import/apply", h.sourcesOpsSiteEndpoint(h.sourcesOpsSiteImport(true)))
}

type sourcesOpsSiteAction func(*gin.Context, *service.AccountOperationsService) (any, error)

func (h *AccountHandler) sourcesOpsSiteEndpoint(action sourcesOpsSiteAction) gin.HandlerFunc {
	return func(c *gin.Context) {
		svc := h.operations(c)
		if svc == nil {
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), 20*time.Second)
		defer cancel()
		c.Request = c.Request.WithContext(ctx)
		result, err := action(c, svc)
		if err == nil {
			response.Success(c, result)
			return
		}
		status, detail := infraerrors.ToHTTP(err)
		switch {
		case status < 500 || errors.Is(err, service.ErrSourcesOpsSiteUnavailable):
			response.ErrorWithDetails(c, status, detail.Message, detail.Reason, detail.Metadata)
		case errors.Is(err, context.DeadlineExceeded):
			response.Error(c, http.StatusGatewayTimeout, "Site operation timed out")
		default:
			// Driver errors can include values from operator metadata.
			response.InternalError(c, "Site operation failed")
		}
	}
}

var errSourcesOpsSiteJSONType = infraerrors.New(http.StatusUnsupportedMediaType, "site_json_required", "Send application/json")

func readSourcesOpsSiteJSON(c *gin.Context, out any, limit int64) error {
	mediaType, _, err := mime.ParseMediaType(c.GetHeader("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return errSourcesOpsSiteJSONType
	}
	if c.Request.Body == nil {
		return service.ErrSourcesOpsSiteInvalid
	}
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, limit))
	decoder.DisallowUnknownFields()
	if decoder.Decode(out) != nil || decoder.Decode(new(any)) != io.EOF {
		return service.ErrSourcesOpsSiteInvalid
	}
	return nil
}

func sourcesOpsSitePageQuery(c *gin.Context, pageKey string) service.SourcesOpsSitePagination {
	param := service.SourcesOpsSitePagination{Page: 1, Size: 20}
	if raw, set := c.GetQuery(pageKey); set {
		param.Page, _ = strconv.Atoi(raw)
	}
	if raw, set := c.GetQuery("page_size"); set {
		param.Size, _ = strconv.Atoi(raw)
	}
	return param
}

func sourcesOpsSiteRateQuery(c *gin.Context) int {
	raw, set := c.GetQuery("rate_hours")
	if !set {
		return 0
	}
	rate, err := strconv.Atoi(raw)
	if err != nil {
		return -1
	}
	return rate
}

func sourcesOpsSitePathID(c *gin.Context, param string) int64 {
	value, _ := strconv.ParseInt(c.Param(param), 10, 64)
	if strconv.FormatInt(value, 10) != c.Param(param) {
		return 0
	}
	return value
}

func (h *AccountHandler) sourcesOpsSiteList(c *gin.Context, svc *service.AccountOperationsService) (any, error) {
	return svc.ListSourcesOpsSites(c.Request.Context(), h.walletOverview, service.SourcesOpsSiteFilters{
		SourcesOpsSitePagination: sourcesOpsSitePageQuery(c, "page"),
		Query:                    c.Query("q"), Category: c.Query("category"), State: c.Query("state"), Risk: c.Query("risk"),
		RateHours: sourcesOpsSiteRateQuery(c),
	})
}

func (h *AccountHandler) sourcesOpsSiteDetail(c *gin.Context, svc *service.AccountOperationsService) (any, error) {
	return svc.GetSourcesOpsSite(c.Request.Context(), h.walletOverview, c.Query("key"),
		sourcesOpsSitePageQuery(c, "wallet_page"), sourcesOpsSitePageQuery(c, "channel_page"), sourcesOpsSiteRateQuery(c))
}

func (h *AccountHandler) sourcesOpsSiteAssets(c *gin.Context, svc *service.AccountOperationsService) (any, error) {
	var id int64
	if raw, supplied := c.GetQuery("assigned_site_id"); supplied {
		var err error
		id, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 || strconv.FormatInt(id, 10) != raw {
			return nil, service.ErrSourcesOpsSiteInvalid
		}
	}
	return svc.ListSourcesOpsSiteAssets(c.Request.Context(), h.walletOverview, service.SourcesOpsSiteAssetFilters{
		SourcesOpsSitePagination: sourcesOpsSitePageQuery(c, "page"),
		Kind:                     c.Query("kind"), Query: c.Query("q"), AssignedSiteID: id,
	})
}

func (h *AccountHandler) sourcesOpsSiteHistory(c *gin.Context, svc *service.AccountOperationsService) (any, error) {
	return svc.SourcesOpsSiteHistory(c.Request.Context(), h.walletOverview, c.Query("site_key"),
		service.SourcesOpsSiteAssetKey{Kind: c.Query("kind"), Key: c.Query("key")}, sourcesOpsSitePageQuery(c, "page"))
}

func sourcesOpsSiteCreate(c *gin.Context, svc *service.AccountOperationsService) (any, error) {
	var in service.SourcesOpsSiteFields
	if err := readSourcesOpsSiteJSON(c, &in, 16<<10); err != nil {
		return nil, err
	}
	return svc.CreateSourcesOpsSite(c.Request.Context(), in)
}

func sourcesOpsSiteUpdate(c *gin.Context, svc *service.AccountOperationsService) (any, error) {
	var in service.SourcesOpsSitePatch
	if err := readSourcesOpsSiteJSON(c, &in, 16<<10); err != nil {
		return nil, err
	}
	return svc.UpdateSourcesOpsSite(c.Request.Context(), sourcesOpsSitePathID(c, "site_id"), in)
}

func (h *AccountHandler) sourcesOpsSiteLink(c *gin.Context, svc *service.AccountOperationsService) (any, error) {
	var in service.SourcesOpsSiteLinkChange
	if err := readSourcesOpsSiteJSON(c, &in, 1024); err != nil {
		return nil, err
	}
	return svc.ChangeSourcesOpsSiteLink(c.Request.Context(), h.walletOverview, sourcesOpsSitePathID(c, "site_id"), in)
}

func sourcesOpsSiteActivity(c *gin.Context, svc *service.AccountOperationsService) (any, error) {
	return svc.ListSourcesOpsSiteActivity(c.Request.Context(), sourcesOpsSitePathID(c, "site_id"), sourcesOpsSitePageQuery(c, "page"))
}

func sourcesOpsSiteNotices(c *gin.Context, svc *service.AccountOperationsService) (any, error) {
	return svc.ListSourcesOpsSiteNotices(c.Request.Context(), sourcesOpsSitePathID(c, "site_id"), sourcesOpsSitePageQuery(c, "page"))
}

func sourcesOpsSiteSaveNotice(update bool) sourcesOpsSiteAction {
	return func(c *gin.Context, svc *service.AccountOperationsService) (any, error) {
		var in service.SourcesOpsSiteNoticeInput
		if err := readSourcesOpsSiteJSON(c, &in, 32<<10); err != nil {
			return nil, err
		}
		var noticeID int64
		if update {
			noticeID = sourcesOpsSitePathID(c, "notice_id")
			if noticeID <= 0 {
				return nil, service.ErrSourcesOpsSiteInvalid
			}
		}
		return svc.SaveSourcesOpsSiteNotice(c.Request.Context(), sourcesOpsSitePathID(c, "site_id"), noticeID, in)
	}
}

func sourcesOpsSiteDeleteNotice(c *gin.Context, svc *service.AccountOperationsService) (any, error) {
	var in struct {
		Revision int64 `json:"revision"`
	}
	if err := readSourcesOpsSiteJSON(c, &in, 1024); err != nil {
		return nil, err
	}
	err := svc.DeleteSourcesOpsSiteNotice(c.Request.Context(), sourcesOpsSitePathID(c, "site_id"), sourcesOpsSitePathID(c, "notice_id"), in.Revision)
	return gin.H{"deleted": true}, err
}

func (h *AccountHandler) sourcesOpsSiteImport(apply bool) sourcesOpsSiteAction {
	return func(c *gin.Context, svc *service.AccountOperationsService) (any, error) {
		if apply {
			var in service.SourcesOpsSiteImportApply
			if err := readSourcesOpsSiteJSON(c, &in, 224<<10); err != nil {
				return nil, err
			}
			return svc.ApplySourcesOpsSiteImport(c.Request.Context(), h.walletOverview, in)
		}
		var in service.SourcesOpsSiteImport
		if err := readSourcesOpsSiteJSON(c, &in, 192<<10); err != nil {
			return nil, err
		}
		return svc.PreviewSourcesOpsSiteImport(c.Request.Context(), h.walletOverview, in)
	}
}
