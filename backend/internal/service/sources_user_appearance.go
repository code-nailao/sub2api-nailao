package service

import (
	"context"
	"errors"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// UserAppearance stores the account overrides. Empty values inherit the site defaults.
type UserAppearance struct {
	Color      string `json:"color"`
	Mode       string `json:"mode"`
	Configured bool   `json:"configured"` // True even when both overrides were explicitly cleared.
}

// UserAppearancePatch leaves an omitted (nil) field untouched, including on concurrent writes.
type UserAppearancePatch struct {
	Color *string
	Mode  *string
}

// UserAppearanceRepository keeps appearance off the profile and user list paths.
type UserAppearanceRepository interface {
	GetUserAppearance(ctx context.Context, userID int64) (UserAppearance, error)
	UpsertUserAppearance(ctx context.Context, userID int64, patch UserAppearancePatch) (UserAppearance, error)
}

func (s *UserService) GetAppearance(ctx context.Context, userID int64) (UserAppearance, error) {
	repo, ok := s.userRepo.(UserAppearanceRepository)
	if !ok {
		return UserAppearance{}, errors.New("user appearance repository unavailable")
	}
	return repo.GetUserAppearance(ctx, userID)
}

func (s *UserService) UpdateAppearance(ctx context.Context, userID int64, patch UserAppearancePatch) (UserAppearance, error) {
	if patch.Color == nil && patch.Mode == nil {
		return UserAppearance{}, infraerrors.BadRequest("EMPTY_USER_APPEARANCE", "Provide color or mode")
	}
	if patch.Color != nil && *patch.Color != "" && !ValidConsoleThemeColor(*patch.Color) {
		return UserAppearance{}, infraerrors.BadRequest("INVALID_USER_APPEARANCE_COLOR", "Invalid appearance color")
	}
	if patch.Mode != nil && *patch.Mode != "" && !ValidConsoleThemeMode(*patch.Mode) {
		return UserAppearance{}, infraerrors.BadRequest("INVALID_USER_APPEARANCE_MODE", "Invalid appearance mode")
	}
	repo, ok := s.userRepo.(UserAppearanceRepository)
	if !ok {
		return UserAppearance{}, errors.New("user appearance repository unavailable")
	}
	return repo.UpsertUserAppearance(ctx, userID, patch)
}
