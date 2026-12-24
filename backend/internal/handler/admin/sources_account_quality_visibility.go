package admin

import (
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *AccountHandler) QualityVisibility(c *gin.Context) {
	q := h.quality(c)
	if q == nil {
		return
	}
	if c.Request.Method == http.MethodPut {
		var in struct {
			Revision                *int64  `json:"revision"`
			ProbeExcludedGroupIDs   []int64 `json:"probe_excluded_group_ids"`
			MetricsExcludedGroupIDs []int64 `json:"metrics_excluded_group_ids"`
		}
		if !qualityJSON(c, &in, 1<<20) {
			return
		}
		if in.Revision == nil {
			response.BadRequest(c, "Revision required")
			return
		}
		out, err := q.SaveVisibility(c.Request.Context(), service.AccountQualityVisibility{
			Revision: *in.Revision, ProbeExcludedGroupIDs: in.ProbeExcludedGroupIDs,
			MetricsExcludedGroupIDs: in.MetricsExcludedGroupIDs,
		})
		qualityResponse(c, out, err)
		return
	}
	out, err := q.Visibility(c.Request.Context())
	qualityResponse(c, out, err)
}
