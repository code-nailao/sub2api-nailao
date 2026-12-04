package repository

import (
	"context"
	"database/sql"
	"sync"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

func TestRechargeMethodPoliciesCAS(t *testing.T) {
	t.Parallel()
	db, err := sql.Open("sqlite", "file:"+t.Name()+"?mode=memory&cache=shared")
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`CREATE TABLE settings (id INTEGER PRIMARY KEY AUTOINCREMENT, key TEXT UNIQUE NOT NULL, value TEXT NOT NULL, updated_at DATETIME NOT NULL)`)
	require.NoError(t, err)
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.SQLite, db)))
	repo := NewSettingRepository(client)
	first, second := service.NewPaymentConfigService(nil, repo, nil), service.NewPaymentConfigService(nil, repo, nil)
	ctx := context.Background()
	require.NoError(t, repo.Set(ctx, service.SettingRechargeFeeRate, "2.5"))
	initial, err := first.GetRechargeMethodPolicies(ctx)
	require.NoError(t, err)
	require.Empty(t, initial.Methods)
	require.NotEmpty(t, initial.Revision)

	currentRevision := initial.Revision
	for round := 0; round < 2; round++ {
		start := make(chan struct{})
		errs := make(chan error, 2)
		var wg sync.WaitGroup
		for i, svc := range []*service.PaymentConfigService{first, second} {
			wg.Add(1)
			go func(i int, svc *service.PaymentConfigService) {
				defer wg.Done()
				<-start
				rate := float64(round*2 + i)
				_, err := svc.UpdateRechargeMethodPolicies(ctx, service.UpdateRechargeMethodPoliciesRequest{
					Revision: currentRevision,
					Methods: map[string]service.RechargeMethodPolicy{
						"alipay_direct": {FeeMode: "override", FeeRate: &rate},
					},
				})
				errs <- err
			}(i, svc)
		}
		close(start)
		wg.Wait()
		close(errs)
		winners := 0
		for err := range errs {
			if err == nil {
				winners++
			} else {
				require.Equal(t, "RECHARGE_METHOD_POLICIES_CONFLICT", infraerrors.Reason(err))
			}
		}
		require.Equal(t, 1, winners)
		cfg, err := second.GetPaymentConfig(ctx)
		require.NoError(t, err)
		require.Equal(t, 2.5, cfg.RechargeFeeRate, "updating overrides must not change the preexisting global fee")
		doc := cfg.RechargeMethodPolicies
		require.NotNil(t, doc)
		require.NotEqual(t, currentRevision, doc.Revision)
		require.Len(t, doc.Methods, 1)
		method := doc.Methods["alipay"]
		require.Equal(t, "override", method.FeeMode)
		require.NotNil(t, method.FeeRate)
		require.Contains(t, []float64{float64(round * 2), float64(round*2 + 1)}, *method.FeeRate)
		currentRevision = doc.Revision
	}
	reset, err := first.UpdateRechargeMethodPolicies(ctx, service.UpdateRechargeMethodPoliciesRequest{
		Revision: currentRevision, Methods: map[string]service.RechargeMethodPolicy{},
	})
	require.NoError(t, err)
	require.Empty(t, reset.Methods)
	require.NotEqual(t, initial.Revision, reset.Revision, "a previously missing document is not the same revision as a stored empty one")
}
