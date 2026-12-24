package handler

import (
	"context"
	"database/sql"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/dbcleanup"
	"github.com/Wei-Shaw/sub2api/internal/sourcesteams"
	"github.com/gin-gonic/gin"
)

type teamUsageItem struct {
	ID       int64     `json:"id"`
	UserID   int64     `json:"user_id"`
	Username string    `json:"username"`
	KeyID    int64     `json:"api_key_id"`
	Model    string    `json:"model"`
	Input    int64     `json:"input_tokens"`
	Output   int64     `json:"output_tokens"`
	Cost     float64   `json:"actual_cost"`
	Created  time.Time `json:"created_at"`
}

type teamUsageTotals struct {
	Requests int64   `json:"requests"`
	Input    int64   `json:"input_tokens"`
	Output   int64   `json:"output_tokens"`
	Cost     float64 `json:"actual_cost"`
}

type teamUsageMember struct {
	UserID   int64  `json:"user_id"`
	Username string `json:"username"`
	teamUsageTotals
}

func (h *SourcesTeamsHandler) Usage(c *gin.Context)             { h.queryTeamUsage(c, false, false) }
func (h *SourcesTeamsHandler) UsageSummary(c *gin.Context)      { h.queryTeamUsage(c, false, true) }
func (h *SourcesTeamsHandler) AdminUsage(c *gin.Context)        { h.queryTeamUsage(c, true, false) }
func (h *SourcesTeamsHandler) AdminUsageSummary(c *gin.Context) { h.queryTeamUsage(c, true, true) }

func teamUsageArgs(c *gin.Context, a teamKeyAccess) ([]any, error) {
	ids := [2]int64{}
	for i, key := range []string{"user_id", "api_key_id"} {
		if s := c.Query(key); s != "" {
			id, err := strconv.ParseInt(s, 10, 64)
			if err != nil || id <= 0 {
				return nil, sourcesteams.ErrInvalid
			}
			ids[i] = id
		}
	}
	if member := a.memberFilter(); member != 0 {
		if ids[0] != 0 && ids[0] != member {
			return nil, sourcesteams.ErrForbidden
		}
		ids[0] = member
	}
	zone, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return nil, err
	}
	now := time.Now().In(zone)
	end := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, zone)
	if s := c.Query("end_date"); s != "" {
		end, err = time.ParseInLocation(time.DateOnly, s, zone)
		if err != nil {
			return nil, sourcesteams.ErrInvalid
		}
	}
	start := end.AddDate(0, 0, -29)
	if s := c.Query("start_date"); s != "" {
		start, err = time.ParseInLocation(time.DateOnly, s, zone)
		if err != nil {
			return nil, sourcesteams.ErrInvalid
		}
	}
	model := strings.TrimSpace(c.Query("model"))
	if start.After(end) || end.After(start.AddDate(0, 0, 365)) || len(model) > 512 || strings.ContainsRune(model, 0) {
		return nil, sourcesteams.ErrInvalid
	}
	return []any{a.team, a.wallet, ids[0], ids[1], model, start, end.AddDate(0, 0, 1)}, nil
}

// Never join via the key's current status. Retired keys retain their original
// creator. Both the immutable binding and the billed wallet must match.
const teamModelSQL = `coalesce(nullif(trim(l.requested_model),''),l.model)`
const teamUsageFrom = ` FROM usage_logs l JOIN sources_team_keys k ON k.api_key_id=l.api_key_id
 JOIN users u ON u.id=k.user_id
 WHERE k.team_id=$1 AND l.user_id=$2 AND ($3::bigint=0 OR k.user_id=$3)
 AND ($4::bigint=0 OR l.api_key_id=$4) AND ($5::text='' OR ` + teamModelSQL + `=$5)
 AND l.created_at>=$6 AND l.created_at<$7`

func (h *SourcesTeamsHandler) queryTeamUsage(c *gin.Context, admin, summary bool) {
	h.teamKeyTransaction(c, admin, false, func(ctx context.Context, tx *sql.Tx, a teamKeyAccess) (_ any, retErr error) {
		args, err := teamUsageArgs(c, a)
		if err != nil {
			return nil, err
		}
		if summary {
			return summarizeTeamUsage(ctx, tx, args)
		}
		var count int64
		if err = tx.QueryRowContext(ctx, "SELECT count(*)"+teamUsageFrom, args...).Scan(&count); err != nil {
			return nil, err
		}
		page, size := teamKeyPage(c)
		rows, err := tx.QueryContext(ctx, `SELECT l.id,k.user_id,coalesce(u.username,''),l.api_key_id,`+teamModelSQL+`,
 l.input_tokens,l.output_tokens,l.actual_cost,l.created_at`+teamUsageFrom+
			" ORDER BY l.created_at DESC,l.id DESC LIMIT $8 OFFSET $9", append(args, size, (page-1)*size)...)
		if err != nil {
			return nil, err
		}
		defer dbcleanup.Close(rows, &retErr)
		items := make([]teamUsageItem, 0, size)
		for rows.Next() {
			var item teamUsageItem
			if err = rows.Scan(&item.ID, &item.UserID, &item.Username, &item.KeyID, &item.Model, &item.Input, &item.Output, &item.Cost, &item.Created); err != nil {
				return nil, err
			}
			items = append(items, item)
		}
		return teamPageData(items, count, page, size), rows.Err()
	})
}

func summarizeTeamUsage(ctx context.Context, tx *sql.Tx, args []any) (_ any, retErr error) {
	rows, err := tx.QueryContext(ctx, `SELECT coalesce(k.user_id,0),coalesce(max(u.username),''),count(*),
 coalesce(sum(l.input_tokens),0),coalesce(sum(l.output_tokens),0),coalesce(sum(l.actual_cost),0)`+
		teamUsageFrom+" GROUP BY GROUPING SETS ((k.user_id),()) ORDER BY sum(l.actual_cost) DESC,k.user_id", args...)
	if err != nil {
		return nil, err
	}
	defer dbcleanup.Close(rows, &retErr)
	result := struct {
		teamUsageTotals
		Members []teamUsageMember `json:"members"`
	}{Members: []teamUsageMember{}}
	for rows.Next() {
		var m teamUsageMember
		if err = rows.Scan(&m.UserID, &m.Username, &m.Requests, &m.Input, &m.Output, &m.Cost); err != nil {
			return nil, err
		}
		if m.UserID == 0 {
			result.teamUsageTotals = m.teamUsageTotals
		} else {
			result.Members = append(result.Members, m)
		}
	}
	return result, rows.Err()
}
