//go:build unit

package repository

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/sourcesteams"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestTeamBillingRejectsUnpricedMeteredUsage(t *testing.T) {
	group := int64(1)
	hold := &service.TeamHold{
		TeamKeyBinding: service.TeamKeyBinding{TeamID: 1, MemberID: 2, WalletID: 3, KeyID: 4, GroupID: group},
		ID:             "fixture", RequestID: "fixture",
	}
	log := &service.UsageLog{GroupID: &group, UserID: hold.WalletID, APIKeyID: hold.KeyID, RequestID: hold.RequestID, AccountID: 5, InputTokens: 1}
	cmd := &service.UsageBillingCommand{TeamHold: hold, TeamUsage: log, UserID: hold.WalletID, APIKeyID: hold.KeyID, RequestID: hold.RequestID, AccountID: log.AccountID}
	require.ErrorIs(t, validateTeamBill(cmd), service.ErrBillingServiceUnavailable)
	log.InputTokens = 0
	require.ErrorIs(t, validateTeamBill(cmd), service.ErrBillingServiceUnavailable)
	hold.ExplicitZero = true
	require.NoError(t, validateTeamBill(cmd))
	hold.ExplicitZero = false
	log.InputTokens = 1
	log.ActualCost, log.TotalCost, cmd.BalanceCost = 1, 1, 1
	require.NoError(t, validateTeamBill(cmd))
	secret := "must-not-be-persisted"
	hold.CredentialDigest = secret
	log.APIKey = &service.APIKey{Key: secret}
	log.UserAgent, log.IPAddress, log.SessionID = &secret, &secret, &secret
	cmd.Normalize()
	raw, err := teamReceipt(cmd)
	require.NoError(t, err)
	require.False(t, bytes.Contains(raw, []byte(secret)))
	reloaded, err := decodeTeamReceipt(raw, *hold)
	require.NoError(t, err)
	require.Equal(t, cmd.BalanceCost, reloaded.BalanceCost)
	tampered := bytes.Replace(raw, []byte(`"BalanceCost":1`), []byte(`"BalanceCost":2`), 1)
	_, err = decodeTeamReceipt(tampered, *hold)
	require.ErrorIs(t, err, service.ErrUsageBillingRequestConflict)
	wrong := *hold
	wrong.TeamID++
	_, err = decodeTeamReceipt(raw, wrong)
	require.ErrorIs(t, err, service.ErrUsageBillingRequestConflict)
	cmd.UserID = hold.MemberID
	require.ErrorIs(t, validateTeamBill(cmd), service.ErrUsageBillingRequestConflict)
}

func TestTeamDepositFence(t *testing.T) {
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr(), MaxRetries: -1})
	cache := NewBillingCache(client)
	rc := cache.(service.InflightBalanceReservationCache)
	svc := service.NewBillingCacheService(cache, nil, nil, nil, nil, nil, &config.Config{}, nil)
	t.Cleanup(svc.Stop)
	ctx := t.Context()
	const actor = 1
	reserve := func() bool {
		ok, _, err := rc.ReserveInflightBalance(ctx, actor, "personal", 1, 10, time.Minute)
		require.NoError(t, err)
		return ok
	}
	require.True(t, reserve())
	_, err := svc.AcquireTeamDepositFence(ctx, actor)
	require.ErrorIs(t, err, sourcesteams.ErrBusy)
	require.NoError(t, rc.ReleaseInflightBalance(ctx, actor, "personal"))
	req, cancel := context.WithCancel(ctx)
	release, err := svc.AcquireTeamDepositFence(req, actor)
	require.NoError(t, err)
	cancel()
	require.False(t, reserve())
	_, err = svc.AcquireTeamDepositFence(ctx, actor)
	require.ErrorIs(t, err, sourcesteams.ErrBusy)
	other, err := svc.AcquireTeamDepositFence(ctx, actor+1)
	require.NoError(t, err)
	other()
	release()
	release()
	require.True(t, reserve())
	require.NoError(t, client.Close())
	_, err = svc.AcquireTeamDepositFence(ctx, actor)
	require.ErrorIs(t, err, service.ErrBillingServiceUnavailable)
}
