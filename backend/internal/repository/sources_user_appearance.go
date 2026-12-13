package repository

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

var _ service.UserAppearanceRepository = (*userRepository)(nil)

func (r *userRepository) GetUserAppearance(ctx context.Context, userID int64) (service.UserAppearance, error) {
	out, err := r.queryUserAppearance(ctx, `SELECT color, mode FROM sources_user_appearance WHERE user_id = $1`, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return service.UserAppearance{}, nil
	}
	return out, err
}

func (r *userRepository) UpsertUserAppearance(ctx context.Context, userID int64, patch service.UserAppearancePatch) (service.UserAppearance, error) {
	// Only SQL NULL means omitted. Merge against the locked row so disjoint updates cannot overwrite each other.
	return r.queryUserAppearance(ctx, `
INSERT INTO sources_user_appearance (user_id, color, mode)
VALUES ($1, COALESCE($2, ''), COALESCE($3, ''))
ON CONFLICT (user_id) DO UPDATE SET
    color = COALESCE($2, sources_user_appearance.color),
    mode = COALESCE($3, sources_user_appearance.mode)
RETURNING color, mode`, userID, patch.Color, patch.Mode)
}

func (r *userRepository) queryUserAppearance(ctx context.Context, query string, args ...any) (service.UserAppearance, error) {
	exec, err := r.userProfileIdentitySQL(ctx)
	if err != nil {
		return service.UserAppearance{}, err
	}
	var out service.UserAppearance
	if err := scanSingleRow(ctx, exec, query, args, &out.Color, &out.Mode); err != nil {
		return service.UserAppearance{}, err
	}
	out.Configured = true
	return out, nil
}
