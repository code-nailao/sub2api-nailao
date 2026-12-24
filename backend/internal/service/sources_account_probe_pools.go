package service

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/lib/pq"
)

// Existing single-bank clients only send bank_id. A pool is a set: changing
// checkbox order must not change the rotation, receipt or guard identity.
func normalizeProbePool(primary int64, ids []int64) ([]int64, error) {
	if ids == nil {
		ids = []int64{primary}
	}
	if len(ids) == 0 || len(ids) > probeBankLimit || (primary != 0 && primary != ids[0]) {
		return nil, errProbeInvalid
	}
	pool := slices.Clone(ids)
	slices.Sort(pool)
	if pool[0] <= 0 || len(slices.Compact(pool)) != len(ids) {
		return nil, errProbeInvalid
	}
	return pool, nil
}

// Lock all members in stable order before reading the plan. Never hold a
// transaction during transport. Only fetch the questions for the chosen bank.
func probeBankVersions(ctx context.Context, tx *sql.Tx, pool []int64) ([]int64, error) {
	rows, err := tx.QueryContext(ctx, `SELECT revision FROM sources_probe_banks
		WHERE id = ANY($1) ORDER BY id FOR SHARE`, pq.Array(pool))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	versions := make([]int64, 0, len(pool))
	for rows.Next() {
		var v int64
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		versions = append(versions, v)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if len(versions) != len(pool) {
		return nil, errProbeBankMissing
	}
	return versions, nil
}

// One draw per operation, rotating banks independently per account/model/set.
// A larger bank does not get more turns. An interrupted draw still counts:
// never repeat an earlier purchase to fill a gap.
func nextProbeBank(ctx context.Context, tx *sql.Tx, id int64, model string, pool []int64) (int64, error) {
	if len(pool) == 1 {
		return pool[0], nil
	}
	var previous int64
	err := tx.QueryRowContext(ctx, `SELECT bank_id FROM sources_account_probe_runs
        WHERE account_id=$1 AND model=$2 AND bank_ids=$3 ORDER BY id DESC LIMIT 1`,
		id, model, pq.Array(pool)).Scan(&previous)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	return pool[(slices.Index(pool, previous)+1)%len(pool)], nil
}
