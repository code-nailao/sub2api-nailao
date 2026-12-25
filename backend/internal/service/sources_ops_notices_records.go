package service

import (
	"context"
	"regexp"
	"slices"
	"time"

	"github.com/lib/pq"
)

type NoticeRecord struct {
	ID         string     `json:"id"`
	Source     string     `json:"source"`
	Event      string     `json:"event"`
	Status     string     `json:"status"`
	ActorID    int64      `json:"actor_id,omitempty"`
	ChannelID  int64      `json:"channel_id,omitempty"`
	RuleID     int64      `json:"rule_id,omitempty"`
	Scope      string     `json:"scope,omitempty"`
	TargetID   int64      `json:"target_id,omitempty"`
	SubjectKey string     `json:"subject_key,omitempty"`
	AccountIDs []int64    `json:"account_ids,omitempty"`
	Metric     string     `json:"metric,omitempty"`
	Unit       string     `json:"unit,omitempty"`
	Value      string     `json:"value,omitempty"`
	ObservedAt *time.Time `json:"observed_at,omitempty"`
	ResultCode string     `json:"result_code,omitempty"`
	Attempts   int        `json:"attempts"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
}

type NoticeRecordFilters struct {
	Source, Event, Status, Metric, WalletID string
	AccountID, GroupID, ChannelID           int64
}

const noticeRecordProjection = `id::text, 'account_ops', event, status, coalesce(actor_id,0), coalesce(channel_id,0),
	coalesce(rule_id,0), coalesce(scope,''), coalesce(target_id,0), coalesce(subject_key,''), account_ids,
	coalesce(metric,''), coalesce(unit,''), coalesce(observed_value,''), observed_at,
	coalesce(result_code,''), attempts, created_at, updated_at`

func noticeRecordScan(r *NoticeRecord) []any {
	return []any{&r.ID, &r.Source, &r.Event, &r.Status, &r.ActorID, &r.ChannelID, &r.RuleID,
		&r.Scope, &r.TargetID, &r.SubjectKey, pq.Array(&r.AccountIDs), &r.Metric,
		&r.Unit, &r.Value, &r.ObservedAt, &r.ResultCode, &r.Attempts, &r.CreatedAt, &r.UpdatedAt}
}

func readNoticeRecord(row noticeScanner) (NoticeRecord, error) {
	var r NoticeRecord
	err := row.Scan(noticeRecordScan(&r)...)
	return r, err
}

var noticeWalletID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,80}$`)

func (f NoticeRecordFilters) valid() bool {
	return (f.Source == "" || f.Source == "account_ops" || f.Source == "wallet") &&
		(f.Event == "" || slices.Contains([]string{"alert", "recovery", "failure", "test",
			"notifications_enabled", "notifications_disabled", "channel_created", "channel_updated",
			"channel_deleted", "rule_created", "rule_updated", "rule_deleted"}, f.Event)) &&
		(f.Status == "" || slices.Contains([]string{"pending", "retry", "sending", "sent", "failed",
			"cancelled", "uncertain", "recorded"}, f.Status)) &&
		(f.Metric == "" || validNoticeMetric(f.Metric)) &&
		(f.WalletID == "" || noticeWalletID.MatchString(f.WalletID)) &&
		f.AccountID >= 0 && f.GroupID >= 0 && f.ChannelID >= 0
}

// The legacy wallet delivery JSON contains recipients, rendered HTML and SMTP
// errors. Project only a closed set of statuses/fields at the query boundary.
const noticeRecordList = `WITH records(id,source,event,status,actor_id,channel_id,rule_id,scope,target_id,subject_key,
		account_ids,metric,unit,observed_value,observed_at,result_code,attempts,created_at,updated_at) AS (
	SELECT ` + noticeRecordProjection + ` FROM sources_ops_notice_records WHERE $1<>'wallet'
	UNION ALL
	SELECT 'wallet:' || d.key, 'wallet', CASE d.value->>'kind' WHEN 'low' THEN 'alert' ELSE 'recovery' END,
		CASE WHEN d.value->>'status' IN ('pending','retry','sending','sent','failed','cancelled','uncertain')
			THEN d.value->>'status' ELSE 'recorded' END,
		0, 0, 0, '', 0, 'wallet:' || (d.value->>'wallet_id'),
		ARRAY(SELECT a.id FROM jsonb_each(coalesce(m.value->'members','{}')) member
			JOIN accounts a ON a.id::text=member.key
			WHERE member.value->>'wallet_id'=d.value->>'wallet_id'),
		'balance', '', '', (d.value->>'checked_at')::timestamptz, '',
		coalesce((d.value->>'attempts')::int,0), (d.value->>'created_at')::timestamptz,
		(d.value->>'updated_at')::timestamptz
	FROM sources_wallet_management m
	CROSS JOIN LATERAL jsonb_each(coalesce(m.value->'deliveries','{}')) d
	WHERE m.id=1 AND $1<>'account_ops' AND $8::bigint=0
		AND d.key ~ '^[a-zA-Z0-9_-]{1,80}$' AND d.value->>'wallet_id' ~ '^[a-zA-Z0-9_-]{1,80}$'
		AND d.value->>'kind' IN ('low','recovery') AND d.value ? 'created_at' AND d.value ? 'updated_at'
)
`

const noticeRecordWhere = ` FROM records WHERE ($1='' OR source=$1) AND ($2='' OR event=$2)
	AND ($3='' OR status=$3) AND ($4='' OR metric=$4)
	AND ($5='' OR subject_key='wallet:' || $5)
	AND ($6::bigint=0 OR $6=ANY(account_ids) OR (scope='account' AND target_id=$6))
	AND ($7::bigint=0 OR (scope='group' AND target_id=$7) OR EXISTS (
		SELECT 1 FROM account_groups ag WHERE ag.group_id=$7 AND ag.account_id=ANY(account_ids)))
	AND ($8::bigint=0 OR channel_id=$8)`

func (s *AccountOperationsService) ListNoticeRecords(ctx context.Context, page NoticePage, f NoticeRecordFilters) ([]NoticeRecord, int64, error) {
	limit, offset, err := page.bounds()
	if err != nil || !f.valid() {
		return nil, 0, ErrNoticeInput
	}
	args := []any{f.Source, f.Event, f.Status, f.Metric, f.WalletID, f.AccountID, f.GroupID, f.ChannelID}
	var total int64
	if err := s.db.QueryRowContext(ctx, noticeRecordList+`SELECT count(*)`+noticeRecordWhere, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.QueryContext(ctx, noticeRecordList+`SELECT *`+noticeRecordWhere+
		` ORDER BY created_at DESC,id DESC LIMIT $9 OFFSET $10`, append(args, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	items := []NoticeRecord{}
	for rows.Next() {
		r, err := readNoticeRecord(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, r)
	}
	return items, total, rows.Err()
}
