package sourcesteams

import (
	"encoding/json"
	"strings"
)

// Build the visible columns in SQL. A nonmanager never receives other
// members' budgets or the wallet snapshot, even through the list endpoint.
const teamsSQL = `SELECT t.id,t.name,t.description,t.owner_user_id,t.status,t.created_at,
 t.max_members,t.max_api_keys,t.allow_member_key_creation,
 (SELECT count(*) FROM sources_team_members WHERE team_id=t.id AND status<>'removed') member_count,
 m.role AS my_role,m.status AS my_status,m.quota_limit AS my_quota_limit,
 m.quota_period AS my_quota_period,personal.consumed AS my_quota_used,
 CASE WHEN visible THEN t.daily_limit_usd END daily_limit_usd,
 CASE WHEN visible THEN t.monthly_limit_usd END monthly_limit_usd,
 CASE WHEN visible THEN spent.daily END daily_usage_usd,
 CASE WHEN visible THEN spent.monthly END monthly_usage_usd,
 CASE WHEN visible THEN w.balance END balance, CASE WHEN visible THEN w.frozen_balance END frozen_balance,
 CASE WHEN visible THEN greatest(w.balance-t.non_owner_balance,0) END withdrawable_balance
 FROM sources_teams t JOIN users w ON w.id=t.wallet_user_id
 LEFT JOIN sources_team_members m ON m.team_id=t.id AND m.user_id=$1 AND m.status<>'removed'
 CROSS JOIN LATERAL (SELECT ($2::bool OR (m.role IN ('owner','admin') AND m.status='active' AND t.status='active')) AS visible) permission
 ` + usageJoin + memberJoin + ` WHERE t.deleted_at IS NULL AND ($2 OR m.user_id IS NOT NULL) `

func (s *Session) Detail() (any, error) {
	return s.one(`SELECT json_strip_nulls(row_to_json(r)) FROM (`+teamsSQL+` AND t.id=$3) r`, s.user, s.siteAdmin, s.team)
}

func (s *Session) Mine() (any, error) {
	if !s.Settings.Enabled {
		return map[string]any{"enabled": false, "teams": []any{}}, nil
	}
	items, err := s.one(`SELECT coalesce(json_agg(json_strip_nulls(row_to_json(r))),'[]') FROM (`+teamsSQL+` ORDER BY t.id DESC) r`, s.user, false)
	return map[string]any{"enabled": true, "teams": items}, err
}

type Page struct {
	Items json.RawMessage `json:"items"`
	Total int64           `json:"total"`
	Page  int             `json:"page"`
	Size  int             `json:"page_size"`
	Pages int64           `json:"pages"`
}

func page(items json.RawMessage, total int64, p, n int) Page {
	return Page{items, total, p, n, max(1, (total+int64(n)-1)/int64(n))}
}

func (s *Session) Search(p, n int, search, status string, userID int64) (any, error) {
	if !s.siteAdmin {
		return nil, ErrForbidden
	}
	if !validText(search, 100) || status != "" && status != "active" && status != "disabled" || userID < 0 {
		return nil, ErrInvalid
	}
	const filter = ` AND ($3='' OR position(lower($3) in lower(t.name))>0 OR t.id::text=$3)
 AND ($4='' OR t.status=$4) AND ($5::bigint=0 OR EXISTS (SELECT 1 FROM sources_team_members b
 WHERE b.team_id=t.id AND b.user_id=$5 AND b.status<>'removed'))`
	var total int64
	var items json.RawMessage
	err := s.tx.QueryRowContext(s.ctx, `WITH matches AS MATERIALIZED (
 SELECT t.id FROM sources_teams t WHERE t.deleted_at IS NULL `+filter+`)
 SELECT (SELECT count(*) FROM matches),coalesce(json_agg(json_strip_nulls(row_to_json(r))),'[]') FROM (
 `+teamsSQL+` AND t.id IN (SELECT id FROM matches ORDER BY id DESC LIMIT $6 OFFSET $7) ORDER BY t.id DESC) r`,
		s.user, true, strings.TrimSpace(search), status, userID, n, int64(p-1)*int64(n)).Scan(&total, &items)
	return page(items, total, p, n), err
}

func (s *Session) Members() (any, error) {
	return s.one(`SELECT coalesce(json_agg(json_strip_nulls(row_to_json(r))),'[]') FROM (
 SELECT m.user_id,u.username,m.role,m.status,m.joined_at,
 CASE WHEN $2 OR m.user_id=$3 THEN u.email END email,
 CASE WHEN $2 OR m.user_id=$3 THEN m.quota_limit END quota_limit,
 CASE WHEN $2 OR m.user_id=$3 THEN m.quota_period END quota_period,
 CASE WHEN $2 OR m.user_id=$3 THEN personal.consumed END quota_used
 FROM sources_team_members m JOIN users u ON u.id=m.user_id `+memberJoin+`
 WHERE m.team_id=$1 AND m.status<>'removed' AND ($2 OR m.status='active') ORDER BY (m.role='owner') DESC,m.joined_at,m.user_id) r`, s.team, s.manager(), s.user)
}

func (s *Session) Ledger(p, n int) (any, error) {
	if !s.manager() {
		return nil, ErrForbidden
	}
	var total int64
	err := s.tx.QueryRowContext(s.ctx, `SELECT count(*) FROM sources_team_ledger WHERE team_id=$1`, s.team).Scan(&total)
	if err != nil {
		return nil, err
	}
	items, err := s.list(`SELECT l.id,l.actor_user_id,u.username actor_username,l.action,l.amount,l.team_balance_after,l.note,l.created_at
 FROM sources_team_ledger l JOIN users u ON u.id=l.actor_user_id WHERE l.team_id=$1 ORDER BY l.id DESC LIMIT $2 OFFSET $3`, s.team, n, int64(p-1)*int64(n))
	return page(items, total, p, n), err
}
