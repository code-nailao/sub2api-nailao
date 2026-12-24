package handler

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/sourcesteams"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// Never expose the persisted command, upstream account or original request.
const teamHoldProjection = `SELECT id,team_id,user_id,api_key_id,
 CASE WHEN state='released' AND starts_with(request_id,'released:'||id||':')
 THEN substr(request_id,length('released:'||id||':')+1) ELSE request_id END request_id,state,phase,amount,created_at,updated_at,
 coalesce(reason,'') reason,coalesce(upstream_ref,'') upstream_ref,
 (state='held' AND ((phase IN ('reserved','rejected') AND evidence IS NULL)
 OR (phase IN ('recorded','failed') AND evidence IS NOT NULL))) can_reconcile
 FROM sources_team_holds WHERE team_id=$1`

func (h *SourcesTeamsHandler) AdminHolds(c *gin.Context) {
	h.teamKeyTransaction(c, true, false, func(ctx context.Context, tx *sql.Tx, a teamKeyAccess) (any, error) {
		state := c.DefaultQuery("state", "held")
		if state != "held" && state != "settled" && state != "released" {
			return nil, sourcesteams.ErrInvalid
		}
		page, size := teamKeyPage(c)
		var count int64
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM sources_team_holds WHERE team_id=$1 AND state=$2", a.team, state).Scan(&count); err != nil {
			return nil, err
		}
		var items json.RawMessage
		err := tx.QueryRowContext(ctx, `SELECT coalesce(json_agg(t),'[]'::json) FROM (`+teamHoldProjection+
			` AND state=$2 ORDER BY created_at DESC,id DESC LIMIT $3 OFFSET $4) t`, a.team, state, size, (page-1)*size).Scan(&items)
		return teamPageData(items, count, page, size), err
	})
}

type teamRecoveryBlocked struct{}

func (h *SourcesTeamsHandler) AdminHold(c *gin.Context)     { h.teamRecovery(c, false) }
func (h *SourcesTeamsHandler) ReconcileHold(c *gin.Context) { h.teamRecovery(c, true) }

func (h *SourcesTeamsHandler) teamRecovery(c *gin.Context, write bool) {
	id := c.Param("hold_id")
	if _, err := uuid.Parse(id); err != nil {
		response.BadRequest(c, "预占编号无效")
		return
	}
	if write && c.Request.URL.RawQuery != "" {
		response.BadRequest(c, "核验只接受已有的预占编号")
		return
	}
	if write && c.Request.Body != nil {
		data, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 1024))
		data = bytes.TrimSpace(data)
		var obj map[string]json.RawMessage
		if err != nil || (len(data) > 0 && (json.Unmarshal(data, &obj) != nil || obj == nil || len(obj) != 0)) {
			response.BadRequest(c, "核验只接受已有的预占编号")
			return
		}
	}
	h.teamKeyTransaction(c, true, write, func(ctx context.Context, tx *sql.Tx, a teamKeyAccess) (any, error) {
		if write {
			ok, err := h.Keys.ReconcileTeamHold(ctx, tx, a.team, a.actor, id)
			if err != nil {
				return nil, err
			}
			if !ok {
				return teamRecoveryBlocked{}, nil
			}
		}
		var result json.RawMessage
		err := tx.QueryRowContext(ctx, `SELECT to_jsonb(t)||jsonb_build_object('events',(
 SELECT coalesce(jsonb_agg(jsonb_strip_nulls(jsonb_build_object('phase',e.phase,'reason',e.reason,'actor_user_id',e.actor_user_id,
 'created_at',e.created_at)) ORDER BY e.id),'[]'::jsonb) FROM sources_team_hold_events e WHERE e.hold_id=t.id))
 FROM (`+teamHoldProjection+` AND id=$2) t`, a.team, id).Scan(&result)
		return result, err
	})
}
