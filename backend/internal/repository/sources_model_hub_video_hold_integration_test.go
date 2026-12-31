//go:build integration

package repository

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	hub "sources.local/modelhub"
)

func videoHoldFixture(t *testing.T) hubLedgerFixture {
	t.Helper()
	f := newHubLedgerFixture(t)
	_, err := integrationDB.ExecContext(t.Context(), `UPDATE sources_model_hub_catalog
		SET models=jsonb_set(models,'{0}',(models->0) || '{
			"max_cost":"8",
			"params":{"durations":[4,5,15],"resolutions":["720p"],"sizes":["1280x720","720x1280","1680x720"],
				"aspect_ratios":["16:9","9:16","21:9"],"inputs":["text"],"generate_audio":true},
			"pricing":{"video_tokens":"0.00001","video_tokens_without_audio":"0.00001","video_tokens_with_video_input":"0.000006"}
		}'::jsonb) WHERE group_id=$1`, f.base.GroupID)
	require.NoError(t, err)
	f.base.MaxCost, f.base.Hold = "8", 16
	f.base.VideoSpec = hub.PreparedVideoSpec([]byte(`{"model":"fixture-video","prompt":"synthetic","duration":4,"resolution":"720p","aspect_ratio":"16:9","generate_audio":false}`))
	require.NotNil(t, f.base.VideoSpec)
	return f
}

func TestSourcesModelHubVideoHoldSnapshot(t *testing.T) {
	ctx := t.Context()
	f := videoHoldFixture(t)
	_, err := integrationDB.ExecContext(ctx, "UPDATE users SET balance=3 WHERE id=$1", f.base.UserID)
	require.NoError(t, err)
	draft := f.task()
	original := draft
	task, created, err := f.HubReserve(ctx, &draft)
	require.NoError(t, err)
	require.True(t, created)
	// The widest approved frame at this resolution covers every aspect ratio.
	require.Equal(t, "1.3608", task.MaxCost)
	require.Equal(t, 2.7216, task.Hold)
	require.Nil(t, task.VideoSpec)
	var upstream float64
	require.NoError(t, integrationDB.QueryRowContext(ctx,
		"SELECT account_hold FROM sources_model_hub_tasks WHERE id=$1", task.ID).Scan(&upstream))
	require.Equal(t, 1.3608, upstream)
	f.checkMoney(t, 0.2784, 2.7216, 0)

	// An already accepted operation keeps its quote across a price revision.
	_, err = integrationDB.ExecContext(ctx, `UPDATE sources_model_hub_catalog SET revision=revision+1,
		models=jsonb_set(models,'{0,pricing}', '{"video_tokens":"0.00002","video_tokens_without_audio":"0.00002","video_tokens_with_video_input":"0.000012"}')
		WHERE group_id=$1`, draft.GroupID)
	require.NoError(t, err)
	retry, created, err := f.HubReserve(ctx, &original)
	require.NoError(t, err)
	require.False(t, created)
	require.Equal(t, task, retry)
	queued := f.task()
	_, _, err = f.HubReserve(ctx, &queued)
	require.ErrorIs(t, err, service.ErrHubConflict)
	f.checkMoney(t, 0.2784, 2.7216, 0)

	task.State = "sending"
	require.NoError(t, f.HubUpdate(ctx, task, "reserved"))
	task.State, task.UpstreamID = "running", uuid.NewString()
	require.NoError(t, f.HubUpdate(ctx, task, "sending"))
	over := *task
	_, _, err = service.HubBilling(&over, service.HubReceipt{ID: task.UpstreamID, Status: "completed", Cost: "1.5"})
	require.Error(t, err)
	cmd, log := hubTestBill(t, task)
	duplicate := *task
	first, err := f.HubFinish(ctx, task, cmd, log, false)
	require.NoError(t, err)
	require.True(t, first)
	first, err = f.HubFinish(ctx, &duplicate, cmd, log, false)
	require.NoError(t, err)
	require.False(t, first)
	f.checkMoney(t, 0.5, 0, 2.5)
	require.Equal(t, cmd.Evidence, readUsageEvidence(t, task.KeyID, cmd.RequestID))

	// A new request uses the new SKU and cannot spend beyond its balance.
	_, err = integrationDB.ExecContext(ctx, "UPDATE users SET balance=4 WHERE id=$1", f.base.UserID)
	require.NoError(t, err)
	queued.CatalogRevision++
	_, _, err = f.HubReserve(ctx, &queued)
	require.ErrorIs(t, err, service.ErrHubFunds)
	f.checkMoney(t, 4, 0, 2.5)

	_, err = integrationDB.ExecContext(ctx, "UPDATE users SET balance=6 WHERE id=$1", f.base.UserID)
	require.NoError(t, err)
	newPrice := f.task()
	newPrice.CatalogRevision++
	updated, created, err := f.HubReserve(ctx, &newPrice)
	require.NoError(t, err)
	require.True(t, created)
	require.Equal(t, "2.7216", updated.MaxCost)
	f.checkMoney(t, 0.5568, 5.4432, 2.5)
}

func TestSourcesModelHubVideoHoldAdmission(t *testing.T) {
	ctx := t.Context()
	f := videoHoldFixture(t)
	forged := f.task()
	forged.MaxCost, forged.Hold = "1.3608", 2.7216
	_, _, err := f.HubReserve(ctx, &forged)
	require.ErrorIs(t, err, service.ErrHubConflict)
	f.checkMoney(t, 20, 0, 0)

	legacy := f.task()
	legacy.VideoSpec = nil
	full, created, err := f.HubReserve(ctx, &legacy)
	require.NoError(t, err)
	require.True(t, created)
	require.Equal(t, f.base.MaxCost, full.MaxCost)
	f.checkMoney(t, 4, 16, 0)
	full.Result = "cancelled"
	_, err = f.HubFinish(ctx, full, nil, nil, true)
	require.NoError(t, err)
	f.checkMoney(t, 20, 0, 0)

	// Both limits admit one request, but not a second active hold.
	_, err = integrationDB.ExecContext(ctx, "UPDATE api_keys SET quota=3 WHERE id=$1", f.base.KeyID)
	require.NoError(t, err)
	_, err = integrationDB.ExecContext(ctx, `UPDATE accounts SET extra=extra||'{"quota_limit":2}'::jsonb WHERE id=$1`, f.base.AccountID)
	require.NoError(t, err)
	first := f.task()
	_, created, err = f.HubReserve(ctx, &first)
	require.NoError(t, err)
	require.True(t, created)
	next := f.task()
	_, _, err = f.HubReserve(ctx, &next)
	require.ErrorIs(t, err, service.ErrHubFunds)
	_, err = integrationDB.ExecContext(ctx, "UPDATE api_keys SET quota=20 WHERE id=$1", f.base.KeyID)
	require.NoError(t, err)
	next = f.task()
	_, _, err = f.HubReserve(ctx, &next)
	require.ErrorIs(t, err, service.ErrHubBusy)
	f.checkMoney(t, 17.2784, 2.7216, 0)
}
