//go:build integration

package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type noticeFixtureAccounts struct {
	AccountRepository
	list []Account
}

func (r *noticeFixtureAccounts) ListAllWithFilters(context.Context, string, string, string, string, int64, string) ([]Account, error) {
	return r.list, nil
}

type noticeFixtureWallets struct {
	WalletRegistryRepository
	registry WalletRegistry
	reads    int
}

func (r *noticeFixtureWallets) Read(context.Context) (WalletRegistry, error) {
	r.reads++
	return r.registry, nil
}

type noticeFixtureSnapshots struct {
	AccountWalletSnapshotRepository
	latest []AccountWalletSnapshot
	reads  int
}

func (r *noticeFixtureSnapshots) List(context.Context) ([]AccountWalletSnapshot, error) {
	r.reads++
	return r.latest, nil
}

func noticeFixtureExec(t *testing.T, db *sql.DB, statement string, args ...any) {
	t.Helper()
	_, err := db.ExecContext(t.Context(), statement, args...)
	require.NoError(t, err)
}

func noticeFixtureMigration(t *testing.T, db *sql.DB, name string) {
	t.Helper()
	raw, err := migrations.FS.ReadFile(name)
	require.NoError(t, err)
	tx, err := db.BeginTx(t.Context(), nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	_, err = tx.ExecContext(t.Context(), string(raw))
	require.NoError(t, err, name)
	require.NoError(t, tx.Commit())
}

func noticePostgres(t *testing.T) *AccountOperationsService {
	t.Helper()
	db := imageBufferPostgres(t)
	for _, name := range []string{
		"001_init.sql", "005_schema_parity.sql", "033_ops_monitoring_vnext.sql", "036_ops_error_logs_add_is_count_tokens.sql",
		"154_account_spark_shadow.sql", "250_sources_account_wallet_snapshots.sql", "251_sources_wallet_management.sql",
	} {
		noticeFixtureMigration(t, db, name)
	}
	noticeFixtureExec(t, db, `INSERT INTO accounts(id,name,platform,type) VALUES
		(1,'fixture-a','fixture','apikey'),(2,'fixture-b','fixture','apikey'),(3,'fixture-c','fixture','apikey');
		INSERT INTO groups(id,name) VALUES (1,'fixture-group');
		INSERT INTO account_groups(account_id,group_id) VALUES(1,1),(2,1),(3,1);
		UPDATE sources_wallet_management SET value=value || '{
			"members":{"1":{"wallet_id":"fixture-wallet"}},
			"deliveries":{"fixture-delivery":{"wallet_id":"fixture-wallet","kind":"low","status":"uncertain","attempts":1,
			"recipient":"person@example.test","html":"fixture-sensitive-html","error":"fixture-sensitive-error",
			"created_at":"2026-01-01T00:00:00Z","updated_at":"2026-01-01T00:01:00Z"}}
		}'::jsonb WHERE id=1`)
	var legacy string
	require.NoError(t, db.QueryRow(`SELECT value::text FROM sources_wallet_management WHERE id=1`).Scan(&legacy))
	for range 2 {
		noticeFixtureMigration(t, db, "312_sources_ops_notices.sql")
	}
	var retained string
	require.NoError(t, db.QueryRow(`SELECT value::text FROM sources_wallet_management WHERE id=1`).Scan(&retained))
	require.Equal(t, legacy, retained)
	return &AccountOperationsService{db: db, encryptor: imageBufferTestCipher(t)}
}

func TestSourcesNoticePostgresExplicitQueueAndAudit(t *testing.T) {
	s := noticePostgres(t)
	ctx := t.Context()
	initial, err := s.NoticeOverview(ctx)
	require.NoError(t, err)
	require.False(t, initial.Config.Enabled)
	outbound := 0
	never := func(context.Context, NoticeChannel, string, string, NoticeRecord) noticeDeliveryResult {
		outbound++
		return noticeDeliveryResult{status: "sent"}
	}
	require.NoError(t, s.tickNotices(ctx, time.Now, never))
	require.Zero(t, outbound)

	dest := "https://fixture.example/write-only-token"
	secret := "fixture-signing-secret"
	channel, err := s.SaveNoticeChannel(ctx, 0, 1, NoticeChannelInput{Name: "fixture-webhook",
		Kind: "webhook", Destination: &dest, Secret: &secret})
	require.NoError(t, err)
	require.True(t, channel.Configured)
	require.True(t, channel.Signed)
	require.False(t, channel.Enabled)
	var stored string
	require.NoError(t, s.db.QueryRowContext(ctx, `SELECT destination_cipher || secret_cipher FROM sources_ops_notice_channels WHERE id=$1`, channel.ID).Scan(&stored))
	for _, raw := range []string{dest, secret} {
		payload, err := json.Marshal(channel)
		require.NoError(t, err)
		require.NotContains(t, stored, raw)
		require.NotContains(t, string(payload), raw)
	}
	duplicate := "https://FIXTURE.example:443/write-only-token"
	_, err = s.SaveNoticeChannel(ctx, 0, 1, NoticeChannelInput{Name: "duplicate", Kind: "wecom", Destination: &duplicate})
	require.ErrorIs(t, err, ErrNoticeConflict)
	_, err = s.SaveNoticeRule(ctx, 0, 1, NoticeRule{Scope: "group", TargetID: 999, Metric: noticeWallet,
		Threshold: "5", Unit: "TEST", Cooldown: 10, ChannelIDs: []int64{channel.ID}})
	require.ErrorIs(t, err, ErrNoticeScope)

	requestID := uuid.NewString()
	record, err := s.QueueNoticeTest(ctx, channel.ID, channel.Revision, 1, requestID)
	require.NoError(t, err)
	require.Equal(t, "pending", record.Status)
	repeated, err := s.QueueNoticeTest(ctx, channel.ID, channel.Revision, 1, requestID)
	require.NoError(t, err)
	require.Equal(t, record.ID, repeated.ID)
	_, err = s.QueueNoticeTest(ctx, channel.ID, channel.Revision, 2, requestID)
	require.ErrorIs(t, err, ErrNoticeConflict)
	_, err = s.QueueNoticeTest(ctx, channel.ID, channel.Revision, 1, uuid.NewString())
	require.ErrorIs(t, err, ErrNoticeTestWait)
	require.Zero(t, outbound)

	done := make(chan error, 2)
	sent := make(chan bool, 2)
	mock := func(_ context.Context, current NoticeChannel, endpoint, sign string, r NoticeRecord) noticeDeliveryResult {
		sent <- current.ID == channel.ID && endpoint == dest && sign == secret && r.Event == "test"
		return noticeDeliveryResult{status: "uncertain", code: "result_unknown"}
	}
	for range 2 {
		go func() { done <- s.tickNotices(ctx, time.Now, mock) }()
	}
	for range 2 {
		require.NoError(t, <-done)
	}
	require.Len(t, sent, 1)
	require.True(t, <-sent)
	require.NoError(t, s.tickNotices(ctx, time.Now, never))
	require.Zero(t, outbound)
	searched, n, err := s.ListNoticeRecords(ctx, NoticePage{Page: 1, Size: 1},
		NoticeRecordFilters{ChannelID: channel.ID, Status: "uncertain"})
	require.NoError(t, err)
	require.EqualValues(t, 1, n)
	require.Len(t, searched, 1)
	require.Equal(t, record.ID, searched[0].ID)
	require.Equal(t, "result_unknown", searched[0].ResultCode)

	// A process that disappears after claiming a send never gets a second try.
	noticeFixtureExec(t, s.db, `UPDATE sources_ops_notice_records SET status='sending',lease_until=now()-interval '1 minute'
		WHERE id=$1`, record.ID)
	require.NoError(t, s.tickNotices(ctx, time.Now, never))
	require.Zero(t, outbound)
	var status string
	require.NoError(t, s.db.QueryRowContext(ctx, `SELECT status FROM sources_ops_notice_records WHERE id=$1`, record.ID).Scan(&status))
	require.Equal(t, "uncertain", status)

	// The old wallet mail view uses the same original records, with protected
	// fields removed even if requested by a full administrator.
	legacy, n, err := s.ListNoticeRecords(ctx, NoticePage{Page: 1, Size: 20},
		NoticeRecordFilters{Source: "wallet", WalletID: "fixture-wallet", AccountID: 1})
	require.NoError(t, err)
	require.EqualValues(t, 1, n)
	require.Len(t, legacy, 1)
	payload, err := json.Marshal(legacy)
	require.NoError(t, err)
	for _, raw := range []string{"person@example.test", "fixture-sensitive-html", "fixture-sensitive-error"} {
		require.NotContains(t, string(payload), raw)
	}

	noticeFixtureExec(t, s.db, `UPDATE sources_ops_notice_records SET created_at=now()-interval '2 minutes' WHERE id=$1`, record.ID)
	pending, err := s.QueueNoticeTest(ctx, channel.ID, channel.Revision, 1, uuid.NewString())
	require.NoError(t, err)
	cleared := ""
	edited, err := s.SaveNoticeChannel(ctx, channel.ID, 1, NoticeChannelInput{
		Revision: channel.Revision, Name: "fixture-edited", Kind: "webhook", Secret: &cleared,
	})
	require.NoError(t, err)
	require.False(t, edited.Signed)
	require.True(t, edited.Configured)
	require.ErrorIs(t, s.DeleteNoticeChannel(ctx, channel.ID, channel.Revision, 1), ErrNoticeConflict)
	require.NoError(t, s.tickNotices(ctx, time.Now, never))
	require.Zero(t, outbound)
	require.NoError(t, s.db.QueryRowContext(ctx, `SELECT status FROM sources_ops_notice_records WHERE id=$1`, pending.ID).Scan(&status))
	require.Equal(t, "cancelled", status)
	require.NoError(t, s.DeleteNoticeChannel(ctx, edited.ID, edited.Revision, 1))
}

func TestSourcesNoticePostgresWalletLifecycle(t *testing.T) {
	for _, offset := range []time.Duration{100 * time.Nanosecond, 800 * time.Nanosecond} {
		t.Run(offset.String(), func(t *testing.T) { noticeWalletLifecycle(t, offset) })
	}
}

func noticeWalletLifecycle(t *testing.T, offset time.Duration) {
	s := noticePostgres(t)
	ctx := t.Context()
	dest := "https://fixture.example/wallet-test"
	channel, err := s.SaveNoticeChannel(ctx, 0, 1, NoticeChannelInput{
		Name: "fixture-wallet-channel", Kind: "webhook", Destination: &dest, Enabled: true,
	})
	require.NoError(t, err)
	input := NoticeRule{Scope: "group", TargetID: 1, Metric: noticeWallet,
		Threshold: "5.000000000001", Unit: "TEST", Enabled: true, NotifyFailure: true, NotifyRecovery: true,
		Cooldown: 5, ChannelIDs: []int64{channel.ID}}
	groupRule, err := s.SaveNoticeRule(ctx, 0, 1, input)
	require.NoError(t, err)
	require.Equal(t, []int64{channel.ID}, groupRule.ChannelIDs)
	input.Scope = "account"
	accountRule, err := s.SaveNoticeRule(ctx, 0, 1, input)
	require.NoError(t, err)
	require.ErrorIs(t, s.DeleteNoticeChannel(ctx, channel.ID, channel.Revision, 1), ErrNoticeScope)

	targets, count, err := s.ListNoticeTargets(ctx, NoticePage{1, 1}, "account", noticeWallet, "fixture")
	require.NoError(t, err)
	require.EqualValues(t, 3, count)
	require.Len(t, targets, 1)

	a := Account{ID: 1, Type: AccountTypeAPIKey, GroupIDs: []int64{1}, Credentials: map[string]any{"api_key": "fixture-1"}}
	b := Account{ID: 2, Type: AccountTypeAPIKey, GroupIDs: []int64{1}, Credentials: map[string]any{"api_key": "fixture-2"}}
	s.accounts = &noticeFixtureAccounts{list: []Account{a, b}}
	registry := &noticeFixtureWallets{registry: WalletRegistry{
		Profiles: map[string]ManagedWallet{"fixture-wallet": {ID: "fixture-wallet", Provider: "sub", RepresentativeID: 1}},
		Members: map[int64]WalletMember{
			1: {WalletID: "fixture-wallet", Identity: AccountWalletIdentity(&a)},
			2: {WalletID: "fixture-wallet", Identity: AccountWalletIdentity(&b)},
		},
	}}
	snapshots := &noticeFixtureSnapshots{}
	s.noticeWalletRegistry, s.noticeWalletSnapshots = registry, snapshots
	now := time.Now().Add(time.Second).UTC().Truncate(time.Microsecond).Add(offset)
	// Keep a copy of the observed instant. The test clock advances independently.
	snapshot := func(amount, unit string, at time.Time) {
		snapshots.latest = []AccountWalletSnapshot{{AccountID: a.ID, Identity: AccountWalletIdentity(&a),
			Value: AccountWallet{Status: "ready", Unit: unit, Remaining: amount, CheckedAt: &at}}}
	}
	snapshot("5.000000000001", "TEST", now)
	var delivered []NoticeRecord
	mock := func(_ context.Context, _ NoticeChannel, endpoint, _ string, r NoticeRecord) noticeDeliveryResult {
		require.Equal(t, dest, endpoint)
		delivered = append(delivered, r)
		if len(delivered) == 1 {
			return noticeDeliveryResult{status: "retry", code: "rate_limited", retry: time.Minute}
		}
		return noticeDeliveryResult{status: "sent", code: "accepted"}
	}
	tick := func() { t.Helper(); require.NoError(t, s.tickNotices(ctx, func() time.Time { return now }, mock)) }
	tick()
	require.Empty(t, delivered)
	require.Zero(t, snapshots.reads)
	cfg, err := s.NoticeOverview(ctx)
	require.NoError(t, err)
	_, err = s.SaveNoticeConfig(ctx, cfg.Config.Revision, 1, true)
	require.NoError(t, err)
	tick()
	tick()
	require.Len(t, delivered, 1)
	require.Equal(t, accountRule.ID, delivered[0].RuleID)
	require.Equal(t, []int64{1, 2}, delivered[0].AccountIDs)
	require.Equal(t, delivered[0].Value, input.Threshold)
	require.Equal(t, 2, snapshots.reads)
	require.Equal(t, snapshots.reads, registry.reads)

	now = now.Add(time.Minute)
	tick()
	require.Len(t, delivered, 2)
	require.Equal(t, delivered[0].ID, delivered[1].ID)
	require.Equal(t, 2, delivered[1].Attempts)
	now = now.Add(time.Minute)
	snapshot("99", "OTHER", now)
	tick()
	require.Len(t, delivered, 2)
	now = now.Add(time.Minute)
	snapshot("99", "TEST", now)
	tick()
	tick()
	require.Len(t, delivered, 2)
	now = now.Add(time.Minute)
	snapshot("99", "TEST", now)
	tick()
	require.Len(t, delivered, 3)
	require.Equal(t, "recovery", delivered[2].Event)

	// A provider-owned failure can arrive via the existing sanitized ops text.
	// A client-owned copy and an earlier healthy reading never open a duplicate.
	now = now.Add(time.Minute)
	noticeFixtureExec(t, s.db, `INSERT INTO ops_error_logs(account_id,error_phase,error_type,error_owner,status_code,
		upstream_status_code,upstream_error_message,created_at) VALUES (2,'upstream','fixture','provider',502,402,$1,$2),
		(1,'upstream','fixture','client',502,402,$1,$2)`, "insufficient balance; fixture payload must remain private", now)
	// A rounded-up database timestamp must not count as a present failure.
	var persisted time.Time
	require.NoError(t, s.db.QueryRowContext(ctx, "SELECT max(created_at) FROM ops_error_logs").Scan(&persisted))
	if persisted.After(now) {
		tick()
		require.Len(t, delivered, 3)
		now = persisted
	}
	tick()
	require.Len(t, delivered, 4)
	require.Equal(t, "failure", delivered[3].Event)
	require.Empty(t, delivered[3].Value)
	now = now.Add(time.Minute)
	noticeFixtureExec(t, s.db, `INSERT INTO ops_error_logs(account_id,error_phase,error_type,error_owner,status_code,
		upstream_status_code,provider_error_code,created_at) VALUES (1,'upstream','fixture','provider',502,402,'insufficient_balance',$1)`, now)
	tick()
	require.Len(t, delivered, 4)
	records, total, err := s.ListNoticeRecords(ctx, NoticePage{1, 20}, NoticeRecordFilters{
		Event: "failure", GroupID: 1, Metric: noticeWallet, Source: "account_ops",
	})
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	require.Len(t, records, 1)
	raw, err := json.Marshal(records)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "fixture payload")
}

func TestSourcesNoticePostgresFailureRecheckPrecision(t *testing.T) {
	s := noticePostgres(t)
	ctx := t.Context()
	dest := "https://fixture.example/recheck"
	channel, err := s.SaveNoticeChannel(ctx, 0, 1, NoticeChannelInput{
		Name: "fixture-recheck", Kind: "webhook", Destination: &dest, Enabled: true,
	})
	require.NoError(t, err)
	tx, err := s.db.BeginTx(ctx, nil)
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	at := time.Now().UTC().Truncate(time.Microsecond)
	route := noticeRoute{
		key:     noticeRouteKey{subject: "fixture", metric: noticeWallet, unit: "TEST", channelID: channel.ID},
		channel: channel, failureRule: NoticeRule{ID: 1, Revision: 1, Threshold: "5"},
		observation: noticeObservation{metric: noticeWallet, value: "8"},
	}
	state := noticeEpisode{active: true, episode: uuid.NewString(), fingerprint: route.fingerprint()}
	require.NoError(t, saveNoticeEpisode(ctx, tx, route, state, at, at))
	record := NoticeRecord{SubjectKey: route.key.subject, ChannelID: channel.ID, Metric: noticeWallet,
		Unit: "TEST", RuleID: 1, Event: "failure", ObservedAt: &at}
	for _, delta := range []time.Duration{100 * time.Nanosecond, 800 * time.Nanosecond, time.Microsecond} {
		route.observation.sampledAt = at.Add(delta)
		reason, err := noticeStillCurrent(ctx, tx, route, record, 1, state.episode, at.Add(time.Second))
		require.NoError(t, err)
		if delta < time.Microsecond {
			require.Empty(t, reason)
		} else {
			require.Equal(t, "signal_changed", reason)
		}
	}
}
