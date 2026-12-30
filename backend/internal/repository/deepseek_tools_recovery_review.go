package repository

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

// Use the same event key as sources_usage_evidence. Scheduling metadata
// carries neither raw journal identifiers nor a copy of the billing payload.
const deepSeekReviewEvent = `sha256(convert_to(j.api_key_id::text || ':' || j.request_id, 'UTF8'))`

// Preserve the public error and errors.Is contract. The private stage is a
// fixed reason code, never a database message or a serialized checkpoint.
type deepSeekReviewError struct {
	reason string
	cause  error
}

func (e deepSeekReviewError) Error() string { return e.cause.Error() }
func (e deepSeekReviewError) Unwrap() error { return e.cause }

func deepSeekFailureReason(err error) (reason string, review bool) {
	var conflict deepSeekReviewError
	var pg *pq.Error
	switch {
	case errors.As(err, &conflict):
		return conflict.reason, true
	case errors.Is(err, service.ErrUsageBillingRequestConflict):
		return "evidence_conflict", true
	case errors.Is(err, service.ErrUserNotFound), errors.Is(err, service.ErrSubscriptionNotFound):
		return "missing_owner", true
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout", false
	case errors.As(err, &pg):
		switch pg.Code {
		case "55P03", "57014":
			return "timeout", false
		}
		if pg.Code.Class() == "22" || pg.Code.Class() == "23" {
			return "invalid_data", true
		}
	}
	return "storage", false
}

// The failed settlement has rolled back. A plain snapshot read lets us defer
// even a locked journal entry. Never attach a stale failure to a new revision,
// turn a manual hold into a timer, or count the same concurrent failure twice.
func (r *usageBillingRepository) RecordDeepSeekUsageFailure(ctx context.Context, item service.DeepSeekUsageCursor, cause error) (service.DeepSeekUsageDeferral, error) {
	if cause == nil || errors.Is(cause, context.Canceled) {
		return "", nil
	}
	reason, review := deepSeekFailureReason(cause)
	var held bool
	err := r.db.QueryRowContext(ctx, `
		INSERT INTO sources_deepseek_usage_review AS prior (event_id, revision, reason, failed_at, retry_at)
		SELECT `+deepSeekReviewEvent+`, j.revision, $4, NOW(), CASE WHEN NOT $5::boolean THEN NOW() + INTERVAL '1 minute' END
		FROM deepseek_usage_journal j
		WHERE j.request_id=$1 AND j.api_key_id=$2 AND j.revision=$3
		  AND (j.state='ready' OR (j.state='pending' AND j.deadline<=NOW()))
		ON CONFLICT (event_id) DO UPDATE SET
			revision=EXCLUDED.revision, reason=EXCLUDED.reason, failed_at=EXCLUDED.failed_at,
			attempts=CASE WHEN prior.revision<>EXCLUDED.revision THEN 1 ELSE LEAST(prior.attempts, 2147483646)+1 END,
			recheck_requested=FALSE,
			retry_at=CASE
				WHEN EXCLUDED.retry_at IS NULL THEN NULL
				WHEN prior.revision<>EXCLUDED.revision THEN EXCLUDED.retry_at
				WHEN prior.retry_at IS NULL THEN NULL
				ELSE NOW() + INTERVAL '1 minute' * LEAST(15, 1 << LEAST(4, prior.attempts))
			END
		WHERE prior.revision < EXCLUDED.revision OR
			(prior.revision=EXCLUDED.revision AND (prior.recheck_requested OR prior.retry_at<=NOW()
				OR (prior.retry_at IS NOT NULL AND EXCLUDED.retry_at IS NULL)))
		RETURNING retry_at IS NULL`, item.RequestID, item.APIKeyID, item.Revision, reason, review).Scan(&held)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if held {
		return service.DeepSeekUsageReview, nil
	}
	return service.DeepSeekUsageRetry, nil
}
