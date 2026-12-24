package service

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/lib/pq"
)

// A template never contains an "enabled" flag. In particular, adding an
// account or saving this form alone cannot authorize a paid operation.
type ProbeDefaults struct {
	BankIDs         []int64 `json:"bank_ids"`
	Model           string  `json:"model"`
	IntervalMinutes int     `json:"interval_minutes"`
	GuardEnabled    bool    `json:"guard_enabled"`
	Revision        int64   `json:"revision"`
}

func (s *AccountQualityService) Defaults(ctx context.Context) (*ProbeDefaults, error) {
	return readProbeDefaults(ctx, s.db)
}

func readProbeDefaults(ctx context.Context, db probeReader) (*ProbeDefaults, error) {
	var out ProbeDefaults
	err := db.QueryRowContext(ctx, `SELECT bank_ids,model,interval_minutes,guard_enabled,revision
		FROM sources_account_probe_defaults WHERE singleton`).
		Scan(pq.Array(&out.BankIDs), &out.Model, &out.IntervalMinutes, &out.GuardEnabled, &out.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return &ProbeDefaults{BankIDs: []int64{}, IntervalMinutes: 3}, nil
	}
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (s *AccountQualityService) SaveDefaults(ctx context.Context, in ProbeDefaults) (*ProbeDefaults, error) {
	in.Model = strings.TrimSpace(in.Model)
	pool, err := normalizeProbePool(0, in.BankIDs)
	if err != nil || !probeTextModel(in.Model) || in.IntervalMinutes < 3 || in.IntervalMinutes > 1440 || in.Revision < 0 {
		return nil, errProbeInvalid
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = probeBankVersions(ctx, tx, pool); err != nil {
		return nil, err
	}
	in.BankIDs = pool
	args := []any{pq.Array(pool), in.Model, in.IntervalMinutes, in.GuardEnabled}
	query := `INSERT INTO sources_account_probe_defaults (bank_ids,model,interval_minutes,guard_enabled)
		VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING RETURNING revision`
	if in.Revision > 0 {
		query = `UPDATE sources_account_probe_defaults SET bank_ids=$1,model=$2,interval_minutes=$3,
			guard_enabled=$4,revision=revision+1 WHERE singleton AND revision=$5 RETURNING revision`
		args = append(args, in.Revision)
	}
	err = tx.QueryRowContext(ctx, query, args...).Scan(&in.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errProbeConflict
	}
	if err != nil {
		return nil, err
	}
	return &in, tx.Commit()
}

func probeModelAvailable(a *Account, model string) bool {
	return a.IsModelSupported(model) && a.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityChatCompletions) &&
		probeTextModel(resolveOpenAIAccountUpstreamModelForRequest(a, model, false))
}
