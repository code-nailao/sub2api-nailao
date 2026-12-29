package sourcesnotifications

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/pkg/requestmodel"
	"github.com/Wei-Shaw/sub2api/internal/sourcesforecast"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

func (h *Handler) WithForecast(e *sourcesforecast.Engine) *Handler { h.forecast = e; return h }

func (h *Handler) balanceForecast(c *gin.Context, id int64, _ string) (any, error) {
	ctx := c.Request.Context()
	if c.Request.Method == http.MethodPut {
		raw, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 1024))
		if err != nil {
			return nil, errInput
		}
		if _, conflict := requestmodel.ConflictingField("application/json", raw); conflict {
			return nil, errInput
		}
		var in struct {
			Enabled   *bool           `json:"enabled"`
			Type      string          `json:"threshold_type"`
			Threshold json.RawMessage `json:"threshold"`
		}
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&in) != nil || decoder.Decode(new(any)) != io.EOF || in.Enabled == nil || in.Threshold == nil {
			return nil, errInput
		}
		// Reject JSON literals that would round into an otherwise valid setting.
		rawThreshold := string(in.Threshold)
		n, err := strconv.ParseFloat(rawThreshold, 64)
		if err != nil || len(rawThreshold) > 48 {
			return nil, errInput
		}
		exact, err := decimal.NewFromString(rawThreshold)
		if err != nil || exact.Exponent() < -32 || exact.Exponent() > 32 || !decimal.NewFromFloat(n).Equal(exact) {
			return nil, errInput
		}
		p := sourcesforecast.Preferences{Enabled: *in.Enabled, Type: in.Type, Threshold: n}
		if !p.Valid() {
			return nil, errInput
		}
		if err = h.forecast.Save(ctx, id, p); err != nil {
			return nil, err
		}
		return p, nil
	}
	return h.forecast.Status(ctx, id, h.now().UTC())
}
