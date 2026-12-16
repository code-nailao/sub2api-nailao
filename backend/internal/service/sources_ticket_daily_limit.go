package service

import (
	"strconv"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	SettingKeyTicketDailyLimit = "ticket_daily_limit"
	defaultTicketDailyLimit    = 1
)

// ParseTicketDailyLimit reads the same policy for settings and ticket creation.
// Zero explicitly removes the limit. Missing or invalid settings must not do so.
func ParseTicketDailyLimit(raw string) int {
	limit, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || ValidateTicketDailyLimit(limit) != nil {
		return defaultTicketDailyLimit
	}
	return limit
}

func ValidateTicketDailyLimit(limit int) error {
	if limit < 0 || limit > 100 {
		return infraerrors.BadRequest("INVALID_TICKET_DAILY_LIMIT", "ticket_daily_limit must be an integer between 0 and 100")
	}
	return nil
}
