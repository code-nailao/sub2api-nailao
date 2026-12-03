package repository

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/ent/setting"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// CompareAndSwapRechargeMethodPolicies replaces the full policy document only
// if the row is unchanged. Nil means the row must not already exist.
func (r *settingRepository) CompareAndSwapRechargeMethodPolicies(ctx context.Context, expected *string, value string) (bool, error) {
	key := service.SettingRechargeMethodPolicies
	if expected == nil {
		_, err := r.client.Setting.Create().SetKey(key).SetValue(value).SetUpdatedAt(time.Now()).
			OnConflictColumns(setting.FieldKey).DoNothing().ID(ctx)
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return err == nil, err
	}
	n, err := r.client.Setting.Update().Where(setting.KeyEQ(key), setting.ValueEQ(*expected)).
		SetValue(value).SetUpdatedAt(time.Now()).Save(ctx)
	return n == 1, err
}
