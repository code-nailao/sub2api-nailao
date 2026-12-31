package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
	hub "sources.local/modelhub"
)

const hubPending = `state IN ('reserved','sending','running','review')`

// Take locks before reading pending sums. In READ COMMITTED a SELECT that
// waited for another reservation would otherwise miss the newly committed row.
func (r *usageBillingRepository) HubReserve(ctx context.Context, t *service.HubTask) (*service.HubTask, bool, error) {
	if t == nil || !hub.ValidID(t.ID) || len(t.ID) > 54 || t.Fingerprint == "" || t.AccountRef == "" || t.Capability == "" || hub.Capability(t.Path) != t.Capability ||
		t.Model == "" || len(t.Model) > 100 || t.UserID <= 0 || t.GroupID <= 0 || t.KeyID <= 0 || t.AccountID <= 0 {
		return nil, false, service.ErrHubConflict
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, err
	}
	defer func() { _ = tx.Rollback() }()
	// Same user -> key order as ordinary balance billing.
	if _, _, err = lockRejectionOwner(ctx, tx, t.UserID, t.KeyID, true); err != nil {
		if errors.Is(err, service.ErrUserNotFound) || errors.Is(err, service.ErrAPIKeyNotFound) || errors.Is(err, service.ErrUpstreamRejectionState) {
			return nil, false, service.ErrHubConflict
		}
		return nil, false, err
	}
	saved, err := scanHubTask(tx.QueryRowContext(ctx, hubSelect+" WHERE id=$1", t.ID))
	if err == nil {
		if !hubSameRequest(t, saved) {
			return nil, false, service.ErrHubConflict
		}
		return saved, false, nil
	}
	if !errors.Is(err, service.ErrHubMissing) {
		return nil, false, err
	}
	hold, err := service.HubHold(t.MaxCost, t.Rate)
	// usage_logs has two fewer integer digits than users.balance.
	if err != nil || hold != t.Hold || hold >= 1e10 || (t.State != "" && t.State != "reserved") ||
		t.UpstreamID != "" || t.PollOrigin != "" || t.Cost != "" || t.Actual != 0 || t.Result != "" {
		return nil, false, service.ErrHubConflict
	}
	// Scope any smaller per-request ceiling to this admission, never a retry.
	draft := *t
	t = &draft
	account, err := admitHubAccount(ctx, tx, t)
	if err != nil {
		return nil, false, err
	}
	if err = admitHubGroup(ctx, tx, t, account); err != nil {
		return nil, false, err
	}
	hold = t.Hold
	accountHold, err := service.HubHold(t.MaxCost, t.AccountRate)
	if err != nil || accountHold >= 1e10 {
		return nil, false, service.ErrHubConflict
	}
	if err = admitHubCapacity(ctx, tx, t, accountHold); err != nil {
		return nil, false, err
	}

	// CheckPersonalEstimate also locks this user. Its outstanding estimates
	// have not moved into frozen_balance, so they still reduce headroom.
	var id int64
	err = tx.QueryRowContext(ctx, `UPDATE users SET balance=balance-$2,
        frozen_balance=COALESCE(frozen_balance,0)+$2,updated_at=NOW()
        WHERE id=$1 AND balance>=$2+(SELECT COALESCE(sum(estimate),0)
            FROM sources_personal_spends WHERE user_id=$1 AND estimate>0) RETURNING id`, t.UserID, hold).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, service.ErrHubFunds
	}
	if err != nil {
		return nil, false, err
	}
	saved, err = scanHubTask(tx.QueryRowContext(ctx, `INSERT INTO sources_model_hub_tasks
        (id,user_id,api_key_id,group_id,account_id,account_ref,capability,path,model,
        stream,fingerprint,rate,hold,max_cost,account_rate,account_default,account_concurrency,user_concurrency,
        account_hold,next_at,state)
        VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,'reserved')
        RETURNING `+hubColumns, t.ID, t.UserID, t.KeyID, t.GroupID, t.AccountID, t.AccountRef, t.Capability, t.Path, t.Model,
		t.Stream, t.Fingerprint, t.Rate, hold, t.MaxCost, t.AccountRate, t.AccountDefault, t.AccountConcurrency, t.UserConcurrency,
		accountHold, t.NextAt))
	if err != nil {
		return nil, false, err
	}
	if err = tx.Commit(); err != nil {
		return nil, false, err
	}
	return saved, true, nil
}

func admitHubAccount(ctx context.Context, tx *sql.Tx, t *service.HubTask) (*service.Account, error) {
	a := &service.Account{ID: t.AccountID, Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey}
	var credentials, extra []byte
	err := tx.QueryRowContext(ctx, `SELECT jsonb_build_object(
            'base_url',credentials->'base_url','api_key',credentials->'api_key','model_mapping',credentials->'model_mapping'),
            extra,rate_multiplier
        FROM accounts WHERE id=$1 AND type=$2 AND platform=$3 AND status='active' AND deleted_at IS NULL
        AND schedulable AND parent_account_id IS NULL
        AND (NOT auto_pause_on_expired OR expires_at IS NULL OR expires_at>NOW())
        AND (rate_limit_reset_at IS NULL OR rate_limit_reset_at<=NOW())
        AND (overload_until IS NULL OR overload_until<=NOW())
        AND (temp_unschedulable_until IS NULL OR temp_unschedulable_until<=NOW())
        AND jsonb_typeof(credentials->'api_key')='string' AND jsonb_typeof(credentials->'base_url')='string'
        FOR UPDATE`, t.AccountID, service.AccountTypeAPIKey, service.PlatformOpenAI).Scan(&credentials, &extra, &a.RateMultiplier)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, service.ErrHubConflict
	}
	if err != nil {
		return nil, err
	}
	if json.Unmarshal(credentials, &a.Credentials) != nil || json.Unmarshal(extra, &a.Extra) != nil ||
		service.HubAccountRef(a) != t.AccountRef || a.BillingRateMultiplier() != t.AccountRate ||
		(a.RateMultiplier == nil || *a.RateMultiplier < 0) != t.AccountDefault || a.IsSyntheticUITest() ||
		!service.HubAccountAllows(a, t.Model) {
		return nil, service.ErrHubConflict
	}
	return a, nil
}

func admitHubGroup(ctx context.Context, tx *sql.Tx, t *service.HubTask, account *service.Account) error {
	// Writers may lock the group before the owner. Do not wait on the
	// group or grant while holding the owner lock in the reverse order.
	var platformLimit bool
	var group service.Group
	var allowlist []byte
	var accounts pq.Int64Array
	err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM user_platform_quotas
            WHERE user_id=u.id AND platform=g.platform AND deleted_at IS NULL
            AND (daily_limit_usd IS NOT NULL OR weekly_limit_usd IS NOT NULL OR monthly_limit_usd IS NOT NULL)),
            g.model_allowlist,g.allow_image_generation,g.disable_non_streaming,g.require_privacy_set,b.account_ids
        FROM users u JOIN api_keys k ON k.user_id=u.id JOIN groups g ON g.id=k.group_id
        JOIN account_groups ag ON ag.group_id=g.id
        JOIN sources_model_hub_bindings b ON b.group_id=g.id AND ag.account_id=ANY(b.account_ids)
        WHERE u.id=$1 AND k.id=$2 AND g.id=$3 AND ag.account_id=$4 AND u.role IN ('user','admin')
        AND NOT EXISTS (SELECT 1 FROM sources_team_keys WHERE api_key_id=k.id)
        AND NOT EXISTS (SELECT 1 FROM sources_api_key_routes WHERE api_key_id=k.id)
        AND (k.expires_at IS NULL OR k.expires_at>clock_timestamp())
        AND g.fallback_group_id IS NULL AND g.fallback_group_id_on_invalid_request IS NULL
        AND NOT EXISTS (SELECT 1 FROM channel_groups c WHERE c.group_id=g.id)
        AND NOT EXISTS (SELECT 1 FROM account_groups other WHERE other.account_id=ag.account_id AND other.group_id<>g.id)
        AND g.platform=$5 AND g.deleted_at IS NULL AND g.status='active' AND g.subscription_type='standard' AND NOT g.require_oauth_only AND NOT g.request_speed_selection_enabled
        AND ((NOT g.is_exclusive AND NOT u.restrict_public_groups) OR EXISTS (
            SELECT 1 FROM user_allowed_groups ug WHERE ug.user_id=u.id AND ug.group_id=g.id FOR SHARE SKIP LOCKED))
        AND $6=COALESCE((SELECT rate_multiplier FROM user_group_rate_multipliers
            WHERE user_id=u.id AND group_id=g.id),g.rate_multiplier)
        FOR SHARE OF g,ag,b SKIP LOCKED`, t.UserID, t.KeyID, t.GroupID, t.AccountID, service.PlatformOpenAI, t.Rate).Scan(
		&platformLimit, &allowlist, &group.AllowImageGeneration, &group.DisableNonStreaming, &group.RequirePrivacySet, &accounts)
	if errors.Is(err, sql.ErrNoRows) {
		return service.ErrHubConflict
	}
	if err != nil {
		return err
	}
	// The platform quota flusher writes Redis snapshots. Pending SQL holds
	// cannot be safely merged into those snapshots.
	if platformLimit {
		return service.ErrHubPlatformQuota
	}
	if json.Unmarshal(allowlist, &group.ModelAllowlist) != nil || !group.ModelAllowlist.Allows(t.Model) ||
		(group.RequirePrivacySet && !account.IsPrivacySet()) ||
		((t.Capability == hub.Image || t.Capability == hub.Video) && !group.AllowImageGeneration) ||
		((t.Capability == hub.Text || t.Capability == hub.Decisions) && !t.Stream &&
			(group.DisableNonStreaming || !account.SupportsNonStreaming())) {
		return service.ErrHubConflict
	}
	return admitHubCatalog(ctx, tx, t, accounts)
}

// A queued submission may outlive its review or publication. Pin the exact
// revision until commit, refusing admission during a concurrent catalog edit.
func admitHubCatalog(ctx context.Context, tx *sql.Tx, t *service.HubTask, accounts pq.Int64Array) error {
	if t.CatalogRevision <= 0 || t.CatalogDigest == "" {
		return service.ErrHubConflict
	}
	var revision int64
	var offer []byte
	err := tx.QueryRowContext(ctx, `SELECT revision,
        CASE WHEN $7::boolean THEN (SELECT item FROM jsonb_array_elements(models) item
            WHERE item->>'id'=$4::text AND item->>'capability'=$5::text) END
        FROM sources_model_hub_catalog
        WHERE group_id=$1 AND revision=$2 AND binding_digest=$3 AND NOT paused
        AND synced_at<=clock_timestamp() AND synced_at>clock_timestamp()-interval '24 hours'
        AND models @> jsonb_build_array(jsonb_build_object('id',$4::text,'capability',$5::text,
            'max_cost',$6::text,'enabled',true,'verified',true,'available',true))
        FOR SHARE SKIP LOCKED`, t.GroupID, t.CatalogRevision, t.CatalogDigest, t.Model, t.Capability, t.MaxCost,
		t.Capability == hub.Video && t.VideoSpec != nil).Scan(&revision, &offer)
	if errors.Is(err, sql.ErrNoRows) {
		return service.ErrHubConflict
	}
	if err != nil {
		return err
	}

	// Derive a tighter ceiling only from the same locked, reviewed offer.
	// Both holds and every later receipt check use this immutable snapshot.
	if len(offer) > 0 {
		var model hub.Model
		if json.Unmarshal(offer, &model) != nil || model.ID != t.Model || model.MaxCost != t.MaxCost {
			return service.ErrHubConflict
		}
		t.MaxCost = hub.VideoCeiling(model, t.VideoSpec)
		t.Hold, err = service.HubHold(t.MaxCost, t.Rate)
		if err != nil {
			return service.ErrHubConflict
		}
	}

	// The selected account is already locked and its fingerprint verified.
	// Read peers without account locks to avoid cycles between two selections.
	refs := []string{t.AccountRef}
	if len(accounts) > 1 {
		rows, err := tx.QueryContext(ctx, `SELECT a.id,a.credentials->>'base_url',a.credentials->>'api_key'
            FROM accounts a JOIN account_groups ag ON ag.account_id=a.id
            WHERE ag.group_id=$1 AND a.id=ANY($2::bigint[]) AND a.id<>$3 AND a.deleted_at IS NULL
            AND jsonb_typeof(a.credentials->'api_key')='string' AND jsonb_typeof(a.credentials->'base_url')='string'
            AND NOT EXISTS (SELECT 1 FROM account_groups other WHERE other.account_id=a.id AND other.group_id<>ag.group_id)`,
			t.GroupID, accounts, t.AccountID)
		if err != nil {
			return err
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var a service.Account
			var base, key string
			if err := rows.Scan(&a.ID, &base, &key); err != nil {
				return err
			}
			a.Credentials = map[string]any{"base_url": base, "api_key": key}
			refs = append(refs, service.HubAccountRef(&a))
		}
		if err := rows.Err(); err != nil {
			return err
		}
	}
	if len(refs) != len(accounts) || service.HubBindingDigest(refs) != t.CatalogDigest {
		return service.ErrHubConflict
	}
	return nil
}

// A pending receipt could settle in the current window, even if it was
// submitted in a previous one. Include review holds until explicitly resolved.
func admitHubCapacity(ctx context.Context, tx *sql.Tx, t *service.HubTask, accountHold float64) error {
	var capacity, keyOK, accountOK bool
	err := tx.QueryRowContext(ctx, `WITH personal AS (
        SELECT count(*) AS active, COALESCE(sum(hold) FILTER (WHERE api_key_id=$2),0)+$4+
            (SELECT COALESCE(sum(price),0) FROM upstream_rejection_reservations
                WHERE api_key_id=$2 AND state IN ('reserved','sent','unknown')) AS needed
        FROM sources_model_hub_tasks WHERE user_id=$1 AND `+hubPending+`
    ), upstream AS (
        SELECT count(*) AS active, COALESCE(sum(account_hold),0)+$5 AS needed
        FROM sources_model_hub_tasks WHERE account_id=$3 AND `+hubPending+`
    ) SELECT
        (u.concurrency<=0 OR p.active<u.concurrency) AND ($6::int<=0 OR p.active<$6)
        AND (a.concurrency<=0 OR s.active<a.concurrency) AND ($7::int<=0 OR s.active<$7),
        (k.quota<=0 OR k.quota_used+p.needed<=k.quota)
        AND (k.rate_limit_5h<=0 OR (CASE WHEN window_5h_start+INTERVAL '5 hours'<=NOW() THEN 0 ELSE usage_5h END)+p.needed<=rate_limit_5h)
        AND (k.rate_limit_1d<=0 OR (CASE WHEN window_1d_start+INTERVAL '24 hours'<=NOW() THEN 0 ELSE usage_1d END)+p.needed<=rate_limit_1d)
        AND (k.rate_limit_7d<=0 OR (CASE WHEN window_7d_start+INTERVAL '7 days'<=NOW() THEN 0 ELSE usage_7d END)+p.needed<=rate_limit_7d),
        (COALESCE((extra->>'quota_limit')::numeric,0)<=0 OR
            COALESCE((extra->>'quota_used')::numeric,0)+s.needed<=(extra->>'quota_limit')::numeric)
        AND (COALESCE((extra->>'quota_daily_limit')::numeric,0)<=0 OR
            (CASE WHEN `+dailyExpiredExpr+` THEN 0 ELSE COALESCE((extra->>'quota_daily_used')::numeric,0) END)+s.needed<=(extra->>'quota_daily_limit')::numeric)
        AND (COALESCE((extra->>'quota_weekly_limit')::numeric,0)<=0 OR
            (CASE WHEN `+weeklyExpiredExpr+` THEN 0 ELSE COALESCE((extra->>'quota_weekly_used')::numeric,0) END)+s.needed<=(extra->>'quota_weekly_limit')::numeric)
        FROM personal p,upstream s,users u,api_keys k,accounts a WHERE u.id=$1 AND k.id=$2 AND a.id=$3`,
		t.UserID, t.KeyID, t.AccountID, t.Hold, accountHold, t.UserConcurrency, t.AccountConcurrency).Scan(&capacity, &keyOK, &accountOK)
	if err != nil {
		return err
	}
	if !keyOK {
		return service.ErrHubFunds
	}
	if !capacity || !accountOK {
		return service.ErrHubBusy
	}
	return nil
}
