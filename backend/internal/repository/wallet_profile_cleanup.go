package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

// CleanupHistoricalProfile takes account locks before the registry lock, the
// same order used when editing an account's wallet identity. Missing accounts
// are not proof of deletion: there is no account row to lock against insertion.
func (r *walletRegistryRepository) CleanupHistoricalProfile(ctx context.Context, in service.WalletProfileCleanupInput) (err error) {
	defer func() {
		var pgErr *pq.Error
		if errors.As(err, &pgErr) && pgErr.Code == "55P03" {
			err = service.ErrWalletCleanupBusy
		}
	}()
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.ExecContext(ctx, `SET LOCAL lock_timeout='2s'; SET LOCAL statement_timeout='5s'`); err != nil {
		return err
	}
	read := func(query string) (service.WalletRegistry, error) {
		var raw []byte
		if err := tx.QueryRowContext(ctx, query).Scan(&raw); err != nil {
			return service.WalletRegistry{}, err
		}
		return decodeWalletCleanupRegistry(raw)
	}
	const readRegistry = `SELECT value FROM sources_wallet_management WHERE id=1`
	state, err := read(readRegistry)
	if err != nil {
		return err
	}
	representative, err := checkHistoricalWalletProfile(state, in)
	if err != nil {
		return err
	}
	members := make([]string, 0, len(in.MemberRevisions))
	ids := make([]int64, 0, len(in.MemberRevisions)+1)
	ids = append(ids, representative)
	for id := range in.MemberRevisions {
		members = append(members, strconv.FormatInt(id, 10))
		if id != representative {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	if err = lockHistoricalWalletAccounts(ctx, tx, ids); err != nil {
		return err
	}
	state, err = read(readRegistry + ` FOR UPDATE`)
	if err != nil {
		return err
	}
	if currentRepresentative, err := checkHistoricalWalletProfile(state, in); err != nil {
		return err
	} else if representative != currentRepresentative {
		return service.ErrWalletRegistryConflict
	}

	// New Sub leases require the same account row lock and a non-deleted
	// account. Existing leases may finish, but are never cleared by cleanup.
	var leased bool
	if err = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM sources_account_wallet_snapshots
		WHERE account_id = ANY($1) AND lease_until > clock_timestamp())`, pq.Array(ids)).Scan(&leased); err != nil {
		return err
	}
	if leased {
		return service.ErrWalletCleanupActivity
	}
	for _, delivery := range state.Deliveries {
		if delivery.WalletID == in.ID && delivery.Status != "sent" && delivery.Status != "cancelled" {
			return service.ErrWalletCleanupActivity
		}
	}

	// Patch JSON paths in place so unrelated fields, including fields newer
	// than this binary, remain exactly as they were. Do not reconcile schedules.
	const removeProfile = `value #- ARRAY['profiles',$1::text] #- ARRAY['display_names',$1::text]`
	patch, args := removeProfile, []any{in.ID}
	if len(members) != 0 {
		patch = `jsonb_set(` + removeProfile + `, '{members}', (value->'members') - $2::text[], false)`
		args = append(args, pq.Array(members))
	}
	if _, err = tx.ExecContext(ctx, `UPDATE sources_wallet_management SET value=`+patch+`, updated_at=NOW() WHERE id=1`, args...); err != nil {
		return err
	}
	return tx.Commit()
}

// The typed registry can fold distinct JSON keys like "7" and "07" into one
// integer. Cleanup deletes literal JSONB keys, so verify the exact stored keys
// before using the decoded member map to decide what to remove.
func decodeWalletCleanupRegistry(raw []byte) (service.WalletRegistry, error) {
	state, err := decodeWalletRegistry(raw)
	if err != nil {
		return service.WalletRegistry{}, err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return service.WalletRegistry{}, err
	}
	// The typed decoder can also match field names case-insensitively. Do
	// not read or validate a field with a spelling the SQL paths won't use.
	for key := range fields {
		for _, canonical := range [...]string{"profiles", "members", "deliveries", "display_names", "sources"} {
			if key != canonical && strings.EqualFold(key, canonical) {
				return service.WalletRegistry{}, service.ErrWalletCleanupReferenced
			}
		}
	}
	if rawMembers, exists := fields["members"]; exists {
		var members map[string]json.RawMessage
		if err := json.Unmarshal(rawMembers, &members); err != nil {
			return service.WalletRegistry{}, err
		}
		for key := range members {
			id, err := strconv.ParseInt(key, 10, 64)
			if err != nil || id <= 0 || strconv.FormatInt(id, 10) != key {
				return service.WalletRegistry{}, service.ErrWalletCleanupReferenced
			}
		}
	}
	return state, nil
}

func checkHistoricalWalletProfile(state service.WalletRegistry, in service.WalletProfileCleanupInput) (int64, error) {
	profile, found := state.Profiles[in.ID]
	if !found {
		return 0, service.ErrWalletProfileNotFound
	}
	if in.ExpectedName == nil || profile.ID != in.ID || profile.Revision != in.Revision || profile.Name != *in.ExpectedName {
		return 0, service.ErrWalletRegistryConflict
	}
	if profile.Provider != "sub" || !strings.HasPrefix(in.ID, "sub:") || profile.SourceID != "" || profile.RepresentativeID <= 0 {
		return 0, service.ErrWalletCleanupReferenced
	}
	count := 0
	for id, member := range state.Members {
		if member.WalletID == in.ID {
			count++
			if revision, exists := in.MemberRevisions[id]; !exists || revision != member.Revision {
				return 0, service.ErrWalletRegistryConflict
			}
		}
	}
	if count != len(in.MemberRevisions) {
		return 0, service.ErrWalletRegistryConflict
	}
	// A formerly unlinked representative can still appear in the profile.
	// Never remove an account reference shared with another managed profile.
	// Portal source account IDs belong to the upstream account namespace;
	// Main account bindings are in Members, not in Sources.
	isReferenced := func(id int64) bool {
		_, member := in.MemberRevisions[id]
		return member || id == profile.RepresentativeID
	}
	if representativeLink := state.Members[profile.RepresentativeID].WalletID; representativeLink != "" && representativeLink != in.ID {
		return 0, service.ErrWalletCleanupReferenced
	}
	for id, other := range state.Profiles {
		if id != in.ID && isReferenced(other.RepresentativeID) {
			return 0, service.ErrWalletCleanupReferenced
		}
	}
	return profile.RepresentativeID, nil
}

func lockHistoricalWalletAccounts(ctx context.Context, tx *sql.Tx, ids []int64) error {
	rows, err := tx.QueryContext(ctx, `SELECT deleted_at IS NOT NULL FROM accounts
		WHERE id = ANY($1) ORDER BY id FOR NO KEY UPDATE NOWAIT`, pq.Array(ids))
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	count := 0
	for rows.Next() {
		var deleted bool
		if err := rows.Scan(&deleted); err != nil {
			return err
		}
		if !deleted {
			return service.ErrWalletCleanupReferenced
		}
		count++
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if count != len(ids) {
		return service.ErrWalletCleanupReferenced
	}
	return nil
}
