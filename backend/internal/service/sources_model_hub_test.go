//go:build unit

package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/typesafe"
	"github.com/stretchr/testify/require"
	hub "sources.local/modelhub"
)

func TestModelHubRegistry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "registry.json")
	write := func(raw string) ([]HubBinding, error) {
		require.NoError(t, os.WriteFile(path, []byte(raw), 0600))
		return readHubBindings(path)
	}
	rows, err := readHubBindings("")
	require.NoError(t, err)
	require.Nil(t, rows)
	rows, err = write("[]")
	require.NoError(t, err)
	require.NotNil(t, rows)
	for _, raw := range []string{
		`null`, `{}[]`, `[{"group_id":1,"account_ids":[]}]`,
		`[{"group_id":1,"group_id":2,"account_ids":[2]}]`,
		`[{"group_id":1,"account_ids":[2,2]}]`,
		`[{"group_id":1,"account_ids":[2]},{"group_id":1,"account_ids":[3]}]`,
		`[{"group_id":1,"account_ids":[2]},{"group_id":3,"account_ids":[2]}]`,
		`[{"group_id":1,"account_ids":[2],"unknown":1}]`,
		`[{"group_id":1,"account_ids":[2],"icon":"/ops-assets/../../logo.svg"}]`,
		`[{"group_id":1,"account_ids":[2],"poll_origins":["https://fixture.invalid/path"]}]`,
	} {
		_, err = write(raw)
		require.Error(t, err, raw)
	}
	rows, err = write(`[{"group_id":1,"account_ids":[2],"icon":"/ops-assets/demo.svg"}]`)
	require.NoError(t, err)
	restore := SetHubBindings(rows)
	defer restore()
	rows[0].AccountIDs[0] = 3
	require.True(t, HubAccount(2))
	require.False(t, HubAccount(3))
	g, ok := HubGroup(1)
	require.True(t, ok)
	require.Equal(t, []int64{2}, g.AccountIDs)
}

func TestModelHubTaskAccess(t *testing.T) {
	m, f := newHubWorkerFixture()
	g := f.current.GroupID
	key := &APIKey{ID: f.current.KeyID, UserID: f.current.UserID, User: &User{ID: f.current.UserID}, GroupID: &g,
		Group: &Group{ID: g, Platform: PlatformOpenAI, SubscriptionType: SubscriptionTypeStandard}, Status: StatusAPIKeyQuotaExhausted}
	op := "original"
	f.current.ID = hubID(key, op)
	got, err := m.VideoTask(t.Context(), key, "lookup", op)
	require.NoError(t, err)
	require.Equal(t, f.current.ID, got.ID)
	_, err = m.VideoTask(t.Context(), key, f.current.ID, "")
	require.NoError(t, err)
	_, err = m.VideoTask(t.Context(), key, "lookup", op+"-other")
	require.ErrorIs(t, err, ErrHubMissing)
	for _, change := range []func(*APIKey){
		func(k *APIKey) { k.ID++ }, func(k *APIKey) { k.UserID++; k.User = &User{ID: k.UserID} },
		func(k *APIKey) { k.Status = StatusAPIKeyDisabled }, func(k *APIKey) { k.Status = StatusAPIKeyExpired },
		func(k *APIKey) {
			id := g + 1
			k.GroupID = &id
			k.Group = &Group{ID: id, Platform: PlatformOpenAI, SubscriptionType: SubscriptionTypeStandard}
		},
		func(k *APIKey) { k.SmartRoutePrimaryID = g },
	} {
		copy := *key
		change(&copy)
		_, err = m.VideoTask(t.Context(), &copy, f.current.ID, "")
		require.ErrorIs(t, err, ErrHubMissing)
	}
	f.current.Capability = hub.Speech
	_, err = m.VideoTask(t.Context(), key, f.current.ID, "")
	require.ErrorIs(t, err, ErrHubMissing)
}

type hubTemporaryFailure struct {
	*hubWorkerFixture
	remaining int
}

func (f *hubTemporaryFailure) HubFinish(ctx context.Context, t *HubTask, cmd *UsageBillingCommand, l *UsageLog, release bool) (bool, error) {
	if f.remaining > 0 {
		f.remaining--
		return false, errors.New("storage not ready")
	}
	return f.hubWorkerFixture.HubFinish(ctx, t, cmd, l, release)
}
func TestModelHubZeroCostStorageRetry(t *testing.T) {
	zero := strings.Replace(hubWorkerInvoice, `"total_cost":1`, `"total_cost":0`, 1)
	m, f := newHubWorkerFixture(hubWorkerFailed, zero, hubWorkerFailed, zero)
	m.ledger = &hubTemporaryFailure{f, 1}
	m.scanHub(t.Context())
	require.Equal(t, "settlement_pending", f.current.Reason)
	require.Equal(t, "running", f.current.State)
	m.scanHub(t.Context())
	require.Equal(t, "released", f.current.State)
	require.Equal(t, 1, f.finishes)
}
func TestModelHubSystemOneNoAmbiguousShortName(t *testing.T) {
	short := strings.TrimSuffix(typesafe.JevLatestModel, "latest") + "fixture"
	models := []hub.Model{{ID: "sample/" + short, Capability: hub.Decisions}}
	_, ok := hubSelectModel(models, "/systemone", short)
	require.True(t, ok)
	_, ok = hubSelectModel(models, "/decisions", short)
	require.False(t, ok)
	models = append(models, hub.Model{ID: "second/" + short, Capability: hub.Decisions})
	_, ok = hubSelectModel(models, "/systemone", short)
	require.False(t, ok)
}

func TestModelHubInvoiceStillProcessing(t *testing.T) {
	running := strings.Replace(hubWorkerInvoice, `"total_cost":1`, `"total_cost":0,"status":"running"`, 1)
	m, f := newHubWorkerFixture(hubWorkerFailed, running, hubWorkerFailed, hubWorkerInvoice)
	m.scanHub(t.Context())
	require.Equal(t, "running", f.current.State)
	require.Empty(t, f.current.Cost)
	require.Zero(t, f.finishes)
	m.scanHub(t.Context())
	require.Equal(t, "settled", f.current.State)
	require.Equal(t, "1", f.current.Cost)
	require.Equal(t, 1, f.finishes)
}
