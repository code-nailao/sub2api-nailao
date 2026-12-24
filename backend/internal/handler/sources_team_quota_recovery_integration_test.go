//go:build integration

package handler

import (
	"sync"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func TestSourcesTeamMemberCapRecoveryPostgres(t *testing.T) {
	db, restart := restartableTeamDatabase(t)
	f := teamKeyFixtureOn(t, db)
	tr := &teamTrial{db: db, h: f.h, team: f.team, root: f.admin, owner: f.owner}
	tr.want(t, f.owner, "edit", f.member, trialBody{"quota_limit": "0.00005", "quota_period": "none"}, 200)
	secret := f.create(t, f.member).Get("key").String()
	k := f.authenticate(t, secret)
	req, finish, err := k.ReserveTeamRequest(k.WithTeamRequest(t.Context(), "estimate"), 0.00004)
	require.NoError(t, err)
	tr.want(t, f.owner, "edit", f.member, trialBody{"quota_limit": 1}, 409)
	require.NoError(t, service.BeginTeamUpstream(req))
	service.ObserveTeamResponse(req, 200, "fixture")
	service.AcquireTeamUsage(req)
	finish()
	require.Error(t, f.bill(k, 10))
	var id string
	var receipt []byte
	require.NoError(t, db.QueryRow("SELECT id,evidence FROM sources_team_holds WHERE state='held' AND reason='budget_exceeded'").Scan(&id, &receipt))
	f.connect(t, restart())
	tr.db = f.db
	tr.h = f.h
	reconcile := func() int { status, _ := f.receipt(f.h.ReconcileHold, f.admin, f.team, id, "{}"); return status }
	require.Equal(t, 409, reconcile())
	tr.want(t, f.member, "edit", f.member, trialBody{"quota_limit": 1}, 403)
	tr.want(t, f.owner, "reset", f.member, nil, 409)
	for _, bad := range []trialBody{
		{"quota_limit": 0}, {"quota_limit": "0.000055"}, {"quota_limit": "0.00004"}, {"quota_limit": 1, "role": "admin"},
		{"quota_limit": 1, "quota_period": "daily"}, {"quota_limit": 1, "status": "suspended"},
	} {
		tr.want(t, f.owner, "edit", f.member, bad, 409)
	}
	f.exec(t, "UPDATE sources_team_holds SET phase='unknown' WHERE id=$1", id)
	tr.want(t, f.owner, "edit", f.member, trialBody{"quota_limit": 1}, 409)
	f.exec(t, "UPDATE sources_team_holds SET phase='failed', evidence='{}'::jsonb WHERE id=$1", id)
	tr.want(t, f.owner, "edit", f.member, trialBody{"quota_limit": 1}, 409)
	f.exec(t, "UPDATE sources_team_holds SET evidence=$2::jsonb WHERE id=$1", id, string(receipt))
	f.exec(t, "UPDATE sources_teams SET daily_limit_usd=0.00005 WHERE id=$1", f.team)
	tr.want(t, f.owner, "edit", f.member, trialBody{"quota_limit": 1}, 409)
	f.exec(t, "UPDATE sources_teams SET daily_limit_usd=0 WHERE id=$1", f.team)
	f.exec(t, "UPDATE api_keys SET quota=0.00005 WHERE id=$1", k.ID)
	tr.want(t, f.owner, "edit", f.member, trialBody{"quota_limit": 1}, 409)
	f.exec(t, "UPDATE api_keys SET quota=0 WHERE id=$1", k.ID)
	verifier := f.h.VerifyHold
	require.NotNil(t, verifier)
	f.h.VerifyHold = nil
	tr.want(t, f.owner, "edit", f.member, trialBody{"quota_limit": 1}, 409)
	require.Equal(t, 0.00004, f.number(t, "SELECT frozen_balance FROM users WHERE id=$1", f.wallet))
	require.Zero(t, f.number(t, "SELECT count(*) FROM sources_team_hold_events WHERE hold_id=$1 AND reason='member_cap_increased'", id))
	f.h.VerifyHold = verifier
	tr.want(t, f.owner, "edit", f.member, trialBody{"quota_limit": 1, "role": "member", "quota_period": "none"}, 200)
	require.Equal(t, 1., f.number(t, "SELECT count(*) FROM sources_team_hold_events WHERE hold_id=$1 AND actor_user_id=$2 AND reason='member_cap_increased'", id, f.owner))
	require.Equal(t, 0.00004, f.number(t, "SELECT frozen_balance FROM users WHERE id=$1", f.wallet))
	require.Zero(t, f.number(t, "SELECT count(*) FROM usage_logs"))
	tr.want(t, f.owner, "reset", f.member, nil, 409)
	tr.want(t, f.admin, "dissolve", 0, nil, 409)
	_, err = f.h.Keys.GetByKey(t.Context(), secret)
	require.Error(t, err)
	f.exec(t, "UPDATE groups SET rate_multiplier=99 WHERE id=$1", f.group)
	var wg sync.WaitGroup
	statuses := make([]int, 5)
	for i := range statuses {
		wg.Go(func() { statuses[i] = reconcile() })
	}
	wg.Wait()
	for _, status := range statuses {
		require.Equal(t, 200, status)
	}
	require.Equal(t, 1., f.number(t, "SELECT count(*) FROM sources_team_ledger WHERE action='usage'"))
	require.Equal(t, 1., f.number(t, "SELECT count(*) FROM usage_billing_dedup"))
	require.Equal(t, 0.00006, f.number(t, "SELECT actual_cost FROM usage_logs"))
	require.Equal(t, 9.99994, f.number(t, "SELECT balance FROM users WHERE id=$1", f.wallet))
	require.Zero(t, f.number(t, "SELECT frozen_balance FROM users WHERE id=$1", f.wallet))
	f.authenticate(t, secret)
}
