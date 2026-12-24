package repository

import (
	"context"
	"maps"
	"slices"

	"entgo.io/ent/dialect"
	"github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/setting"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// CommitLoginSettings serializes the condition check and the write, including
// when an older database inherits OIDC enablement and has no switch row yet.
func (r *settingRepository) CommitLoginSettings(ctx context.Context, updates map[string]string, requireOIDC, oidcDefault bool) ([]string, error) {
	tx, err := r.client.Tx(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	client := tx.Client()
	keys := slices.Sorted(maps.Keys(updates))
	if requireOIDC {
		keys = append(keys, service.SettingKeyOIDCConnectEnabled)
	}
	query := client.Setting.Query().Where(setting.KeyIn(keys...)).Order(ent.Asc(setting.FieldKey))
	if client.Driver().Dialect() == dialect.Postgres {
		// Row locks alone cannot serialize first inserts into a sparse database.
		if _, err = client.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('sources_login_settings', 0))"); err != nil {
			return nil, err
		}
		query.ForUpdate()
	}
	rows, err := query.All(ctx)
	if err != nil {
		return nil, err
	}
	changed := maps.Clone(updates)
	enabled := oidcDefault
	for _, row := range rows {
		if row.Key == service.SettingKeyOIDCConnectEnabled {
			enabled = row.Value == "true"
		}
		if row.Value == updates[row.Key] {
			delete(changed, row.Key)
		}
	}
	if requireOIDC && !enabled {
		return nil, service.ErrOIDCSettingsChanged
	}
	writer := settingRepository{client: client}
	if err = writer.SetMultiple(ctx, changed); err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return slices.Sorted(maps.Keys(changed)), nil
}
