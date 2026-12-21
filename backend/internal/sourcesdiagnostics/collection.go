package sourcesdiagnostics

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/gin-gonic/gin"
)

type policy struct {
	Version         int64      `json:"version"`
	NormalPercent   int        `json:"normal_percent"`
	SlowSeconds     int        `json:"slow_seconds"`
	CriticalSeconds int        `json:"critical_seconds"`
	RetentionHours  int        `json:"retention_hours"`
	Capacity        int        `json:"capacity"`
	FocusAccount    *int64     `json:"focus_account_id"`
	FocusUntil      *time.Time `json:"focus_until"`
}

type collection struct {
	policy
	Stats health `json:"stats"`
}

type policyUpdate struct {
	Version         int64  `json:"version"`
	NormalPercent   *int   `json:"normal_percent"`
	SlowSeconds     int    `json:"slow_seconds"`
	CriticalSeconds int    `json:"critical_seconds"`
	RetentionHours  int    `json:"retention_hours"`
	Capacity        int    `json:"capacity"`
	FocusAccount    *int64 `json:"focus_account_id"`
	FocusMinutes    *int   `json:"focus_minutes"`
}

func (u policyUpdate) valid() bool {
	if u.Version <= 0 || u.NormalPercent == nil || *u.NormalPercent < 0 || *u.NormalPercent > 100 ||
		u.SlowSeconds < 1 || u.SlowSeconds > 120 || u.CriticalSeconds <= u.SlowSeconds ||
		u.CriticalSeconds > 600 || u.RetentionHours < 1 || u.RetentionHours > historyHours ||
		u.Capacity < 50000 || u.Capacity > 2000000 {
		return false
	}
	if u.FocusAccount == nil || u.FocusMinutes == nil {
		return u.FocusAccount == nil && u.FocusMinutes == nil
	}
	if *u.FocusAccount == 0 {
		return *u.FocusMinutes == 0
	}
	switch *u.FocusMinutes {
	case 5, 15, 30, 60:
		return *u.FocusAccount > 0
	}
	return false
}

const policyColumns = `version, normal_percent, slow_seconds, critical_seconds, retention_hours, capacity,
    CASE WHEN focus_until > now() THEN focus_account_id END,
    CASE WHEN focus_until > now() THEN focus_until END`

func scanPolicy(row *sql.Row) (policy, error) {
	var p policy
	err := row.Scan(&p.Version, &p.NormalPercent, &p.SlowSeconds, &p.CriticalSeconds,
		&p.RetentionHours, &p.Capacity, &p.FocusAccount, &p.FocusUntil)
	return p, err
}

// A delayed refresh must never overwrite a newer administrator edit.
func (h *Handler) publish(p policy) {
	for {
		old := h.config.Load()
		if old != nil && old.Version >= p.Version {
			return
		}
		if h.config.CompareAndSwap(old, &p) {
			return
		}
	}
}

func (h *Handler) loadPolicy(ctx context.Context) (policy, error) {
	p, err := scanPolicy(h.db.QueryRowContext(ctx, "SELECT "+policyColumns+" FROM sources_timing_policy WHERE singleton"))
	if err == nil {
		h.publish(p)
	}
	return p, err
}

var errFocusMissing = errors.New("diagnostic focus account not found")

func (h *Handler) savePolicy(ctx context.Context, u policyUpdate) (policy, error) {
	if u.FocusAccount != nil && *u.FocusAccount > 0 {
		var found bool
		err := h.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM accounts WHERE id=$1 AND deleted_at IS NULL)", *u.FocusAccount).Scan(&found)
		if err != nil {
			return policy{}, err
		}
		if !found {
			return policy{}, errFocusMissing
		}
	}
	// Save only an explicit focus change. Saving unrelated settings cannot
	// extend an earlier session, even if the old form was open past expiry.
	p, err := scanPolicy(h.db.QueryRowContext(ctx, `
      UPDATE sources_timing_policy SET version=version+1, normal_percent=$2, slow_seconds=$3,
        critical_seconds=$4, retention_hours=$5, capacity=$6,
        focus_account_id=CASE WHEN $7::bigint IS NULL THEN focus_account_id ELSE NULLIF($7,0) END,
        focus_until=CASE WHEN $7::bigint IS NULL THEN focus_until WHEN $7=0 THEN NULL
                         ELSE now() + $8::int * interval '1 minute' END
      WHERE singleton AND version=$1 RETURNING `+policyColumns,
		u.Version, *u.NormalPercent, u.SlowSeconds, u.CriticalSeconds, u.RetentionHours, u.Capacity,
		u.FocusAccount, u.FocusMinutes))
	if err == nil {
		h.publish(p)
	}
	return p, err
}

func (h *Handler) collection(c *gin.Context, ctx context.Context) {
	var cfg collection
	var update policyUpdate
	const maxBytes = 2048
	put := c.Request.Method == http.MethodPut
	if put {
		data, err := io.ReadAll(io.LimitReader(c.Request.Body, maxBytes+1))
		if err != nil || len(data) > maxBytes || json.Unmarshal(data, &update, json.RejectUnknownMembers(true)) != nil || !update.valid() {
			response.BadRequest(c, "Invalid collection settings")
			return
		}
	}
	// Read health first: never report a failed save because a subsequent
	// unrelated statistics query failed.
	if err := h.readHealth(ctx, &cfg.Stats); err != nil {
		unavailable(c)
		return
	}
	var err error
	if put {
		cfg.policy, err = h.savePolicy(ctx, update)
	} else {
		cfg.policy, err = h.loadPolicy(ctx)
	}
	switch {
	case errors.Is(err, errFocusMissing):
		response.NotFound(c, "Account not found")
	case put && errors.Is(err, sql.ErrNoRows):
		response.Error(c, http.StatusConflict, "Collection settings changed. Reload before saving.")
	case err != nil:
		unavailable(c)
	default:
		response.Success(c, cfg)
	}
}
