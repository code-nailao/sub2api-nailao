package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	hub "sources.local/modelhub"
)

// Review acts only on a frozen task. The admin endpoint authenticates the
// actor and checks step-up. Its free-form justification may contain private
// data, so the ledger stores only a digest alongside the action and actor.
func (m *ModelHub) Review(ctx context.Context, id, action, upstreamID, reason string, adminID int64) error {
	reason = strings.TrimSpace(reason)
	if m == nil || m.ledger == nil || adminID <= 0 || id == "" || len(id) > 128 ||
		reason == "" || !utf8.ValidString(reason) || utf8.RuneCountInString(reason) > 500 ||
		(action != "bind" && upstreamID != "") {
		return ErrHubConflict
	}
	t, err := m.ledger.HubGet(ctx, id)
	if err != nil {
		return err
	}
	if t == nil || t.ID != id || t.State != "review" {
		return ErrHubConflict
	}
	t.ReviewAudit = fmt.Sprintf("admin:%s:%d:%x", action, adminID, sha256.Sum256([]byte(reason)))
	switch action {
	case "query":
		if !hub.ValidID(t.UpstreamID) {
			return ErrHubConflict
		}
		return m.pollHub(ctx, t)
	case "bind":
		if t.UpstreamID != "" || !hub.ValidID(upstreamID) {
			return ErrHubConflict
		}
		// An operator-provided ID is a candidate, not settlement evidence.
		// The original account must return a generation with the same ID,
		// model and API type. The ledger also enforces global uniqueness.
		candidate := *t
		candidate.UpstreamID = upstreamID
		if _, err := m.hubReadReceipt(ctx, &candidate, true); err != nil {
			return ErrHubConflict
		}
		// Require a separate query before any balance or output transition.
		return m.ledger.HubUpdate(ctx, &candidate, "review")
	case "release":
		return m.hubReviewRelease(ctx, t)
	default:
		return ErrHubConflict
	}
}

func (m *ModelHub) hubReviewRelease(ctx context.Context, t *HubTask) error {
	if t.Reason == "cost_conflict" || !HubCostMatches(t.Cost, "0") ||
		t.Actual != 0 || t.Result == "completed" {
		return ErrHubConflict
	}
	var receipt HubReceipt
	if t.UpstreamID == "" {
		// With no ID there is nothing to poll. Only an explicit, audited
		// non-charge confirmation can release an unknown submission.
		if t.Reason == "invalid_receipt" {
			return ErrHubConflict
		}
	} else {
		var err error
		receipt, err = m.hubLookup(ctx, t)
		if err != nil || receipt.Cost != "0" || receipt.Status == "running" || receipt.Status == "completed" {
			// Keep conflicting evidence even when an earlier read claimed zero.
			if errors.Is(err, ErrHubConflict) || !HubCostMatches(t.Cost, "0") {
				if saveErr := m.hubPending(ctx, t, "cost_conflict", false); saveErr != nil {
					return saveErr
				}
			}
			return ErrHubConflict
		}
	}
	t.Reason = "confirmed_free"
	return m.finish(ctx, t, receipt, true)
}
