package admin

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

func (h *AccountHandler) quality(c *gin.Context) *service.AccountQualityService {
	c.Header("Cache-Control", "no-store")
	if adminaccess.RestrictedFromContext(c.Request.Context()) != nil {
		response.Forbidden(c, "Administrator access required")
		return nil
	}
	q := h.accountTestService.AccountQuality()
	if q == nil {
		response.Error(c, http.StatusServiceUnavailable, "Account quality unavailable")
	}
	return q
}

func qualityID(c *gin.Context, key string) (int64, bool) {
	id, err := strconv.ParseInt(c.Param(key), 10, 64)
	if err != nil || id <= 0 {
		response.BadRequest(c, "Invalid identifier")
		return 0, false
	}
	return id, true
}

func qualityJSON(c *gin.Context, v any, maximum int64) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, maximum))
	decoder.DisallowUnknownFields()
	if decoder.Decode(v) != nil || decoder.Decode(new(any)) != io.EOF {
		response.BadRequest(c, "Invalid probe data")
		return false
	}
	return true
}

func qualityResponse(c *gin.Context, v any, err error) {
	if !response.ErrorFrom(c, err) {
		response.Success(c, v)
	}
}

func (h *AccountHandler) QualityBatch(c *gin.Context) {
	q := h.quality(c)
	if q == nil {
		return
	}
	var in struct {
		IDs     []int64 `json:"account_ids"`
		Metrics bool    `json:"include_metrics"`
	}
	if !qualityJSON(c, &in, 8192) {
		return
	}
	out, err := q.Batch(c.Request.Context(), in.IDs, in.Metrics)
	qualityResponse(c, out, err)
}

func (h *AccountHandler) QualityMetricsBatch(c *gin.Context) {
	q := h.quality(c)
	if q == nil {
		return
	}
	// Omitting the window keeps the original API contract. An explicit
	// null, zero or other unsupported value must not select a wider range.
	in := struct {
		IDs   []int64 `json:"account_ids"`
		Hours *int    `json:"window_hours"`
	}{Hours: new(24)}
	if !qualityJSON(c, &in, 8192) {
		return
	}
	if in.Hours == nil || !service.ValidAccountMetricsWindow(*in.Hours) {
		response.BadRequest(c, "Invalid metrics window")
		return
	}
	out, err := q.MetricsBatchWindow(c.Request.Context(), in.IDs, *in.Hours)
	qualityResponse(c, out, err)
}

func (h *AccountHandler) ProbeDefaults(c *gin.Context) {
	q := h.quality(c)
	if q == nil {
		return
	}
	if c.Request.Method == http.MethodPut {
		var in service.ProbeDefaults
		if !qualityJSON(c, &in, 4096) {
			return
		}
		out, err := q.SaveDefaults(c.Request.Context(), in)
		qualityResponse(c, out, err)
		return
	}
	out, err := q.Defaults(c.Request.Context())
	qualityResponse(c, out, err)
}

func (h *AccountHandler) PreviewProbePlans(c *gin.Context) {
	q := h.quality(c)
	if q == nil {
		return
	}
	var in service.ProbeBatchInput
	if !qualityJSON(c, &in, 256<<10) {
		return
	}
	out, err := q.PreviewProbePlans(c.Request.Context(), in)
	qualityResponse(c, out, err)
}

func (h *AccountHandler) ApplyProbePlans(c *gin.Context) {
	q := h.quality(c)
	if q == nil {
		return
	}
	var in struct {
		service.ProbeBatchInput
		ChangeID    string `json:"change_id"`
		ConfirmCost bool   `json:"confirm_cost"`
	}
	if !qualityJSON(c, &in, 256<<10) {
		return
	}
	out, err := q.ApplyProbePlans(c.Request.Context(), in.ProbeBatchInput, in.ChangeID, in.ConfirmCost)
	qualityResponse(c, out, err)
}

func (h *AccountHandler) ProbeBanks(c *gin.Context) {
	q := h.quality(c)
	if q == nil {
		return
	}
	banks, err := q.Banks(c.Request.Context())
	qualityResponse(c, banks, err)
}

func (h *AccountHandler) SaveProbeBank(c *gin.Context) {
	q := h.quality(c)
	if q == nil {
		return
	}
	var id int64
	if c.Request.Method == http.MethodPut {
		var ok bool
		if id, ok = qualityID(c, "bank"); !ok {
			return
		}
	}
	var in service.ProbeBank
	if !qualityJSON(c, &in, 1<<20) {
		return
	}
	bank, err := q.SaveBank(c.Request.Context(), id, in)
	qualityResponse(c, bank, err)
}

func (h *AccountHandler) DeleteProbeBank(c *gin.Context) {
	q := h.quality(c)
	if q == nil {
		return
	}
	id, ok := qualityID(c, "bank")
	if !ok {
		return
	}
	version, err := strconv.ParseInt(c.Query("revision"), 10, 64)
	if err != nil || version <= 0 {
		response.BadRequest(c, "Revision required")
		return
	}
	qualityResponse(c, gin.H{"deleted": true}, q.DeleteBank(c.Request.Context(), id, version))
}

func (h *AccountHandler) ProbeDetails(c *gin.Context) {
	q := h.quality(c)
	if q == nil {
		return
	}
	id, ok := qualityID(c, "id")
	if !ok {
		return
	}
	details, err := q.Details(c.Request.Context(), id)
	qualityResponse(c, details, err)
}

func (h *AccountHandler) SaveProbePlan(c *gin.Context) {
	q := h.quality(c)
	if q == nil {
		return
	}
	id, ok := qualityID(c, "id")
	if !ok {
		return
	}
	var in struct {
		BankID       int64   `json:"bank_id"`
		BankIDs      []int64 `json:"bank_ids"`
		Model        string  `json:"model"`
		Enabled      *bool   `json:"enabled"`
		GuardEnabled bool    `json:"guard_enabled"`
		Minutes      int     `json:"interval_minutes"`
		Revision     int64   `json:"revision"`
		ConfirmCost  bool    `json:"confirm_cost"`
	}
	if !qualityJSON(c, &in, 4096) {
		return
	}
	if in.Enabled == nil {
		response.BadRequest(c, "Select a schedule state")
		return
	}
	p, err := q.SavePlan(c.Request.Context(), id, service.ProbePlan{
		Model: in.Model, BankID: in.BankID, BankIDs: in.BankIDs, IntervalMinutes: in.Minutes, Enabled: *in.Enabled,
		GuardEnabled: in.GuardEnabled, Revision: in.Revision,
	}, in.ConfirmCost)
	qualityResponse(c, p, err)
}

func (h *AccountHandler) RunProbe(c *gin.Context) {
	q := h.quality(c)
	if q == nil {
		return
	}
	id, ok := qualityID(c, "id")
	if !ok {
		return
	}
	var in service.ProbeRunInput
	if !qualityJSON(c, &in, 4096) {
		return
	}
	run, err := q.Run(c.Request.Context(), id, in)
	qualityResponse(c, run, err)
}

func (h *AccountHandler) AcknowledgeProbe(c *gin.Context) {
	q := h.quality(c)
	if q == nil {
		return
	}
	id, ok := qualityID(c, "id")
	if !ok {
		return
	}
	runID, ok := qualityID(c, "run")
	if !ok {
		return
	}
	qualityResponse(c, gin.H{"reviewed": true}, q.Acknowledge(c.Request.Context(), id, runID))
}
