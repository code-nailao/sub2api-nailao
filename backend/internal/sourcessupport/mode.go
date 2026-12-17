// Package sourcessupport checks support settings for authenticated user routes.
package sourcessupport

import (
	"context"
	"database/sql"
	"errors"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

func readMode(ctx context.Context, db *sql.DB, key string) (string, error) {
	var raw string
	// Route and input validation tests can register handlers without a database.
	// Never treat a failed lookup as a missing setting.
	if db != nil {
		err := db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = $1", key).Scan(&raw)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return "", err
		}
	}
	return service.ParseSupportMode(raw), nil
}

func CheckTicket(ctx context.Context, db *sql.DB, creating bool) error {
	mode, err := readMode(ctx, db, service.SettingKeyTicketMode)
	if err != nil {
		return err
	}
	if mode == service.SupportModeDisabled {
		return infraerrors.Forbidden("TICKET_DISABLED", "工单功能已关闭")
	}
	if creating && mode == service.SupportModePaused {
		return infraerrors.Forbidden("TICKET_PAUSED", "已暂停新建工单，已有工单可继续回复")
	}
	return nil
}

func CheckInvoice(ctx context.Context, db *sql.DB, writing bool) error {
	mode, err := readMode(ctx, db, service.SettingKeyInvoiceMode)
	if err != nil {
		return err
	}
	if mode == service.SupportModeDisabled {
		return infraerrors.Forbidden("INVOICE_DISABLED", "发票功能已关闭")
	}
	if writing && mode == service.SupportModePaused {
		return infraerrors.Forbidden("INVOICE_PAUSED", "已暂停开票申请和抬头变更")
	}
	return nil
}
