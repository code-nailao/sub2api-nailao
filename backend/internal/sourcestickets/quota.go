package sourcestickets

import (
	"database/sql"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

type ticketQuota struct {
	Limit    int64     `json:"limit"`
	Used     int64     `json:"used"`
	ResetsAt time.Time `json:"resets_at"`
}

// Both queries use the database clock and the same half-open Beijing day.
// Count creations independently of list filters, including when the limit is zero.
const dayStart = `date_trunc('day', statement_timestamp(), 'Asia/Shanghai')`
const quotaFields = `COALESCE((SELECT value FROM settings WHERE key = 'ticket_daily_limit'), ''),
	(SELECT count(*) FROM sources_tickets
		WHERE user_id = $1 AND created_at >= ` + dayStart + `
		AND created_at < ` + dayStart + ` + interval '24 hours'),
	` + dayStart + ` + interval '24 hours'`

var beijing = time.FixedZone("Asia/Shanghai", 8*60*60)

func (q *ticketQuota) scan(row *sql.Row, preceding ...any) error {
	var raw string
	if err := row.Scan(append(preceding, &raw, &q.Used, &q.ResetsAt)...); err != nil {
		return err
	}
	q.Limit = int64(service.ParseTicketDailyLimit(raw))
	q.ResetsAt = q.ResetsAt.In(beijing)
	return nil
}
