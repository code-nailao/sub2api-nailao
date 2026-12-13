package service

import (
	"context"
	"strconv"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	// SettingKeyConsoleCornerRadius stores the large console card radius in CSS pixels. Zero means square corners.
	SettingKeyConsoleCornerRadius = "console_corner_radius"
	defaultConsoleCornerRadius    = 8
)

// ValidateConsoleCornerRadius checks an explicit write. Only reads may fall back to the default.
func ValidateConsoleCornerRadius(radius int) error {
	if radius < 0 || radius > 16 {
		return infraerrors.BadRequest("INVALID_CONSOLE_CORNER_RADIUS", "console_corner_radius must be an integer between 0 and 16")
	}
	return nil
}

func parseConsoleCornerRadius(raw string) int {
	radius, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || ValidateConsoleCornerRadius(radius) != nil {
		return defaultConsoleCornerRadius
	}
	return radius
}

func addConsoleCornerRadiusUpdate(updates map[string]string, radius int) error {
	if err := ValidateConsoleCornerRadius(radius); err != nil {
		return err
	}
	updates[SettingKeyConsoleCornerRadius] = strconv.Itoa(radius)
	return nil
}

// UpdateConsoleCornerRadius avoids normalizing unrelated legacy settings on a radius-only save.
func (s *SettingService) UpdateConsoleCornerRadius(ctx context.Context, radius int) error {
	updates := make(map[string]string, 1)
	if err := addConsoleCornerRadiusUpdate(updates, radius); err != nil {
		return err
	}
	if err := s.settingRepo.SetMultiple(ctx, updates); err != nil {
		return err
	}
	s.invalidatePublicSettingsCache()
	return nil
}
