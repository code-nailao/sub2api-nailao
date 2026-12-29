package service

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// Manual one-turn checks share a global rolling budget across all serving
// instances. Missing storage is never a reason to send without a claim.
var errRetestDown = infraerrors.ServiceUnavailable("RETEST_UNAVAILABLE", "Cannot verify the shared retest budget")

type healthAdmission interface {
	preview(context.Context, int64, int64, *AccountCapabilityReport) error
	claim(context.Context, int64, AccountCapabilityRequest) error
	finish(string, accountCapabilityResult) error
}
type healthStore struct{ db *sql.DB }

func (s *AccountTestService) SetHealthRetestDatabase(db *sql.DB) {
	if db != nil {
		s.healthGate = healthStore{db}
	}
}

func (m *accountCapabilityChecks) release(id int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.active, id)
}

func (s *AccountTestService) HealthRetestPreview(ctx context.Context, id int64, model string, operator int64) (*AccountCapabilityReport, error) {
	if operator <= 0 || s.healthGate == nil {
		return nil, errRetestDown
	}
	r, err := s.capabilityRoute(ctx, id, model)
	if err != nil {
		return nil, err
	}
	if r.id == "" || r.restriction("health") != "" || healthRetestModel(r.account) != model {
		return nil, infraerrors.Conflict("RETEST_UNAVAILABLE", "Account status or model changed")
	}
	report := s.capabilityChecks.report(r)
	if err = s.healthGate.preview(ctx, id, operator, report); err != nil {
		return nil, err
	}
	return report, nil
}

type lastAttempt struct {
	ticket    string
	uncertain bool
	retry     time.Time
}

func lastHealth(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, id int64) (lastAttempt, error) {
	var last lastAttempt
	err := q.QueryRowContext(ctx, `SELECT ticket,uncertain,
 COALESCE(finished_at,started_at+interval '30 seconds')+interval '5 minutes'
 FROM sources_health_retests WHERE account_id=$1 ORDER BY started_at DESC LIMIT 1`, id).
		Scan(&last.ticket, &last.uncertain, &last.retry)
	if err == sql.ErrNoRows {
		return last, nil
	}
	return last, err
}

// Preview is read-only. Bind a short-lived single-use consent to the
// operator, account, exact route and last known attempt, including across
// credential changes. A different process will require its own preview.
func signedHealthTicket(prefix string, id, operator int64, route string, last lastAttempt) string {
	mac := hmac.New(sha256.New, []byte(capabilityRouteSecret))
	_, _ = fmt.Fprintf(mac, "health/v1|%s|%d|%d|%s|%s|%t", prefix, id, operator, route, last.ticket, last.uncertain)
	return prefix + "." + hex.EncodeToString(mac.Sum(nil))
}

func (g healthStore) preview(ctx context.Context, id, operator int64, out *AccountCapabilityReport) error {
	last, err := lastHealth(ctx, g.db, id)
	if err != nil {
		return errRetestDown
	}
	out.PreviousUnknown = last.uncertain
	if !last.retry.IsZero() {
		out.RetryAfter = &last.retry
	}
	prefix := strconv.FormatInt(time.Now().Unix(), 10) + "." + rand.Text()
	out.Ticket = signedHealthTicket(prefix, id, operator, out.RouteID, last)
	return nil
}

func (g healthStore) claim(parent context.Context, id int64, in AccountCapabilityRequest) error {
	parts := strings.Split(in.Ticket, ".")
	invalid := infraerrors.Conflict("RETEST_PREVIEW", "Review this account and confirm a new one-turn check")
	if in.OperatorID <= 0 || len(parts) != 3 || len(in.Ticket) > 160 {
		return invalid
	}
	ts, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return invalid
	}
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	tx, err := g.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return errRetestDown
	}
	defer func() { _ = tx.Rollback() }()
	// Serialize the admission decision, never the HTTP call. A committed but
	// unfinished row defaults to uncertain even if the owning process exits.
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(736451, 302)"); err != nil {
		return errRetestDown
	}
	last, err := lastHealth(ctx, tx, id)
	if err != nil {
		return errRetestDown
	}
	var active, used int
	var now time.Time
	err = tx.QueryRowContext(ctx, `SELECT clock_timestamp(),
 count(*) FILTER(WHERE finished_at IS NULL AND started_at > clock_timestamp()-interval '30 seconds'),
 count(*) FROM sources_health_retests WHERE started_at>now()-interval '5 minutes'`).Scan(&now, &active, &used)
	if err != nil {
		return errRetestDown
	}
	if now.Before(last.retry) || active >= 2 || used >= 5 {
		return infraerrors.TooManyRequests("RETEST_LIMIT", "Shared retest concurrency, budget or account cooldown reached")
	}
	if ts > now.Unix()+5 || now.Unix()-ts > 120 ||
		!hmac.Equal([]byte(in.Ticket), []byte(signedHealthTicket(parts[0]+"."+parts[1], id, in.OperatorID, in.RouteID, last))) {
		return invalid
	}
	if last.uncertain && !in.Reviewed {
		return infraerrors.Conflict("RETEST_REVIEW_REQUIRED", "Verify the previous result. Cost may apply")
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO sources_health_retests(ticket,account_id,operator_id) VALUES($1,$2,$3)`, in.Ticket, id, in.OperatorID); err != nil {
		return errRetestDown
	}
	// Retain the latest unresolved receipt for every account until it has
	// been explicitly reviewed. Older tickets cannot be valid after two minutes.
	if _, err = tx.ExecContext(ctx, `DELETE FROM sources_health_retests old WHERE old.started_at<now()-interval '1 day'
 AND (NOT old.uncertain OR EXISTS (SELECT 1 FROM sources_health_retests recent WHERE recent.account_id=old.account_id AND recent.started_at>old.started_at))`); err != nil {
		return errRetestDown
	}
	if err = tx.Commit(); err != nil {
		return errRetestDown
	}
	return nil
}

func (g healthStore) finish(ticket string, result accountCapabilityResult) error {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	r, err := g.db.ExecContext(ctx, `UPDATE sources_health_retests SET finished_at=clock_timestamp(),uncertain=$2,http_status=$3,timed_out=$4
 WHERE ticket=$1 AND finished_at IS NULL`, ticket, result.Status == "unknown" || result.TimedOut, result.HTTPStatus, result.TimedOut)
	if err != nil {
		return errRetestDown
	}
	if n, err := r.RowsAffected(); err != nil || n != 1 {
		return errRetestDown
	}
	return nil
}
