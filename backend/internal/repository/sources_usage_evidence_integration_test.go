//go:build integration

package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func readUsageEvidence(t *testing.T, key int64, id string) *service.UsageEvidence {
	t.Helper()
	var raw []byte
	var at time.Time
	err := integrationDB.QueryRow(`SELECT recorded_at, basis FROM sources_usage_evidence
		WHERE event_id=sha256(convert_to($1::bigint::text || ':' || $2, 'UTF8'))`, key, id).Scan(&at, &raw)
	if err == sql.ErrNoRows {
		return nil
	}
	require.NoError(t, err)
	require.False(t, at.IsZero())
	var e service.UsageEvidence
	require.NoError(t, json.Unmarshal(raw, &e))
	return &e
}

func TestSourcesUsageEvidenceClaims(t *testing.T) {
	ctx := context.Background()
	f := newRejectionBillingFixture(t, 10)
	repo := f.repo.(service.UsageBillingBatchRepository)
	prefix := uuid.NewString()
	at := time.Now().UTC().Add(-time.Hour)
	cmd := func(id string) *service.UsageBillingCommand {
		return &service.UsageBillingCommand{
			RequestID: prefix + id, APIKeyID: f.key.ID, UserID: f.user.ID, AccountID: f.account.ID, BalanceCost: 1,
			Evidence: &service.UsageEvidence{Version: 1, Kind: "usage", AccountID: f.account.ID, PricingAt: at, SentModel: "sent-" + id, ActualCost: 1},
		}
	}
	var applied atomic.Int32
	var group sync.WaitGroup
	for range 4 {
		group.Go(func() {
			result, err := repo.Apply(ctx, cmd("one"))
			if err != nil {
				t.Error(err)
			} else if result.Applied {
				applied.Add(1)
			}
		})
	}
	group.Wait()
	require.Equal(t, int32(1), applied.Load())
	replay := cmd("one")
	replay.Evidence.SentModel = "cannot-replace"
	legacy := cmd("legacy")
	legacy.Evidence = nil
	bad := cmd("bad")
	bad.Evidence.ActualCost = math.NaN()
	out, err := repo.ApplyBatch(ctx, []*service.UsageBillingCommand{cmd("z"), replay, legacy, bad, cmd("a")})
	require.NoError(t, err)
	for i, o := range out {
		require.NoError(t, o.Err)
		require.Equal(t, i != 1, o.Result.Applied)
	}
	assertRejectionMoney(t, f, "5", "0", "0")
	for _, suffix := range []string{"one", "z", "a"} {
		require.Equal(t, cmd(suffix).Evidence, readUsageEvidence(t, f.key.ID, prefix+suffix))
	}
	require.Nil(t, readUsageEvidence(t, f.key.ID, legacy.RequestID))
	require.Nil(t, readUsageEvidence(t, f.key.ID, bad.RequestID))
	conflict := cmd("one")
	conflict.BalanceCost = 2
	_, err = repo.Apply(ctx, conflict)
	require.ErrorIs(t, err, service.ErrUsageBillingRequestConflict)

	// Move just this fixture's keys to the cold archive. Replays cannot
	// backfill a legacy claim with today's price or replace original evidence.
	_, err = integrationDB.Exec(`WITH moved AS (DELETE FROM usage_billing_dedup WHERE api_key_id=$1 RETURNING *)
		INSERT INTO usage_billing_dedup_archive(request_id,api_key_id,request_fingerprint,created_at)
		SELECT request_id,api_key_id,request_fingerprint,created_at FROM moved`, f.key.ID)
	require.NoError(t, err)
	result, err := repo.Apply(ctx, replay)
	require.NoError(t, err)
	require.False(t, result.Applied)
	out, err = repo.ApplyBatch(ctx, []*service.UsageBillingCommand{cmd("legacy"), replay})
	require.NoError(t, err)
	require.False(t, out[0].Result.Applied || out[1].Result.Applied)
	require.Nil(t, readUsageEvidence(t, f.key.ID, legacy.RequestID))
	require.Equal(t, cmd("one").Evidence, readUsageEvidence(t, f.key.ID, replay.RequestID))

	missing := cmd("missing")
	missing.UserID = -1
	_, err = repo.Apply(ctx, missing)
	require.ErrorIs(t, err, service.ErrUserNotFound)
	require.Nil(t, readUsageEvidence(t, f.key.ID, missing.RequestID))
	other := cmd("rollback")
	other.UserID = missing.UserID
	_, err = repo.ApplyBatch(ctx, []*service.UsageBillingCommand{other, missing})
	require.ErrorIs(t, err, service.ErrUserNotFound)
	require.Nil(t, readUsageEvidence(t, f.key.ID, missing.RequestID))
	require.Nil(t, readUsageEvidence(t, f.key.ID, other.RequestID))
	assertRejectionMoney(t, f, "5", "0", "0")
}

func TestSourcesUsageEvidenceRejection(t *testing.T) {
	ctx := context.Background()
	f := newRejectionBillingFixture(t, 10)
	c := f.command()
	c.UpstreamCost = 0
	reserveAndSendRejection(t, f, c)
	require.Nil(t, readUsageEvidence(t, c.APIKeyID, c.RequestID))
	final := rejectedBillingCommand(c)
	final.Evidence.XRequestID = "direct-id"
	final.Evidence.InputTokens = 7
	for range 2 {
		_, err := f.ledger.FinalizeUpstreamRejection(ctx, final)
		require.NoError(t, err)
	}
	e := readUsageEvidence(t, c.APIKeyID, c.RequestID)
	require.NotNil(t, e)
	require.Equal(t, "rejection", e.Kind)
	require.Equal(t, "direct-id", e.UpstreamRequestID)
	require.Equal(t, "per_request", e.BillingMode)
	require.Equal(t, 7, e.InputTokens)
	require.Equal(t, c.Price, e.ActualCost)
	require.Equal(t, &c.UpstreamCost, e.FixedUpstreamCost)
	require.Nil(t, e.AccountRateMultiplier)
	require.False(t, e.PricingAt.IsZero())
	require.True(t, e.UsageCreatedAt.IsZero())
	require.NotContains(t, e.JSON(), final.Evidence.ResponseDigest)
}

func TestSourcesUsageEvidenceImage(t *testing.T) {
	ctx := context.Background()
	f := newRejectionBillingFixture(t, 10)
	ledger := f.repo.(service.SourcesImageLedger)
	id := "mediatask_" + uuid.NewString()
	hold := &service.BatchImageBalanceHoldCommand{BatchID: id, RequestID: service.BatchImageHoldRequestID(id), APIKeyID: f.key.ID, UserID: f.user.ID, HoldAmount: 1, RequestPayloadHash: "fixture"}
	_, err := f.repo.ReserveBatchImageBalance(ctx, hold)
	require.NoError(t, err)
	require.Nil(t, readUsageEvidence(t, f.key.ID, hold.RequestID))
	capture := *hold
	capture.RequestID = service.BatchImageCaptureRequestID(id)
	capture.ActualAmount, capture.RequestFingerprint = hold.HoldAmount, ""
	bill := &service.UsageBillingCommand{RequestID: "media-engine-image:" + id, APIKeyID: f.key.ID, UserID: f.user.ID, AccountID: f.account.ID,
		Evidence: &service.UsageEvidence{Kind: "image", AccountID: f.account.ID, ImageCount: 1, ActualCost: 1}}
	for i := range 2 {
		out, err := ledger.SettleSourcesImage(ctx, &capture, bill)
		require.NoError(t, err)
		require.Equal(t, i == 0, out.Applied)
	}
	require.Nil(t, readUsageEvidence(t, f.key.ID, capture.RequestID))
	require.Equal(t, bill.Evidence, readUsageEvidence(t, f.key.ID, bill.RequestID))
	assertRejectionMoney(t, f, "9", "0", "0")
}

func TestSourcesUsageEvidenceJournal(t *testing.T) {
	ctx := context.Background()
	repo, cp, _ := deepSeekJournalFixture(t)
	cp.Ready = true
	require.NoError(t, repo.SaveDeepSeekUsage(ctx, cp))
	require.Nil(t, readUsageEvidence(t, cp.Command.APIKeyID, cp.Command.RequestID))
	_, err := repo.SettleDeepSeekUsage(ctx, cp.Command.RequestID, cp.Command.APIKeyID)
	require.NoError(t, err)
	e := readUsageEvidence(t, cp.Command.APIKeyID, cp.Command.RequestID)
	require.NotNil(t, e)
	require.Equal(t, "journal", e.Kind)
	require.True(t, e.PricingAt.IsZero())
	require.Equal(t, cp.Usage.ActualCost, e.ActualCost)
}

func TestSourcesUsageEvidenceWriteFailureIsIsolated(t *testing.T) {
	ctx := context.Background()
	tx := testTx(t)
	// Shadow the evidence table only on this connection. A failed insert
	// must not abort the transaction or lose the already claimed key.
	_, err := tx.ExecContext(ctx, `CREATE TEMP TABLE sources_usage_evidence (invalid int) ON COMMIT DROP`)
	require.NoError(t, err)
	req := uuid.NewString()
	applied, err := (&usageBillingRepository{}).claimUsageBillingWithEvidence(ctx, tx, req, 1, "fixture", &service.UsageEvidence{Kind: "usage"})
	require.NoError(t, err)
	require.True(t, applied)
	var fp string
	require.NoError(t, tx.QueryRowContext(ctx, "SELECT request_fingerprint FROM usage_billing_dedup WHERE request_id=$1", req).Scan(&fp))
	require.Equal(t, "fixture", fp)
}

func TestSourcesUsageEvidenceUnknownAndRelease(t *testing.T) {
	ctx := context.Background()
	f := newRejectionBillingFixture(t, 10)
	c := f.command()
	reserveAndSendRejection(t, f, c)
	final := &service.UpstreamRejectionFinalizeCommand{RequestID: c.RequestID, APIKeyID: c.APIKeyID, Outcome: service.UpstreamRejectionUnknown}
	_, err := f.ledger.FinalizeUpstreamRejection(ctx, final)
	require.NoError(t, err)
	require.Nil(t, readUsageEvidence(t, c.APIKeyID, c.RequestID))
	final.Outcome, final.ConfirmedNoCharge = service.UpstreamRejectionReleased, true
	_, err = f.ledger.FinalizeUpstreamRejection(ctx, final)
	require.NoError(t, err)
	require.Nil(t, readUsageEvidence(t, c.APIKeyID, c.RequestID))
	assertRejectionMoney(t, f, "10", "0", "0")
}
