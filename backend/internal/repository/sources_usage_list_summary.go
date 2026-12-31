package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sync/atomic"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
)

// Both projections use only distinct IDs from the finished page. Neither
// missing labels nor a concurrent soft deletion can remove a usage record.
// Only administrators resolve historical users, including soft deletions.
const adminUsageListLabelsSQL = `
SELECT 'key', id, name, '', NULL::timestamptz, NULL::jsonb
FROM api_keys WHERE id = ANY($1::bigint[]) AND deleted_at IS NULL
UNION ALL
SELECT 'group', id, name, '', NULL, NULL
FROM groups WHERE id = ANY($2::bigint[]) AND deleted_at IS NULL
UNION ALL
SELECT 'user', id, username, email, deleted_at, NULL
FROM users WHERE id = ANY($3::bigint[])
UNION ALL
SELECT 'account', id, name, '', NULL, NULL
FROM accounts WHERE id = ANY($4::bigint[]) AND deleted_at IS NULL`

const personalUsageListLabelsSQL = `
SELECT 'key', id, name, '', NULL::timestamptz, NULL::jsonb
FROM api_keys WHERE id = ANY($1::bigint[]) AND deleted_at IS NULL AND user_id = $3
UNION ALL
SELECT 'group', id, name, '', NULL, i18n
FROM groups WHERE id = ANY($2::bigint[]) AND deleted_at IS NULL`

// The label maps double as ID sets. Missing references keep a nil value,
// which omits just that association in the list response.
func usageLabelIDs[T any](labels map[int64]*T) pq.Int64Array {
	ids := make(pq.Int64Array, 0, len(labels))
	for id := range labels {
		ids = append(ids, id)
	}
	return ids
}

func (r *usageLogRepository) loadUsageListSummary(ctx context.Context, logs []service.UsageLog, owner int64, view *usagestats.UsageListSummary) (err error) {
	if !view.Admin && owner <= 0 {
		return errors.New("usage summary requires an owner")
	}
	view.Keys = make(map[int64]*usagestats.UsageListName)
	view.Groups = make(map[int64]*usagestats.UsageListName)
	if view.Admin {
		view.Users = make(map[int64]*usagestats.UsageListUser)
		view.Accounts = make(map[int64]*usagestats.UsageListName)
	}
	for i := range logs {
		row := &logs[i]
		view.Keys[row.APIKeyID] = nil
		if row.GroupID != nil {
			view.Groups[*row.GroupID] = nil
		}
		if view.Admin {
			view.Users[row.UserID] = nil
			view.Accounts[row.AccountID] = nil
		}
	}
	args := make([]any, 0, 4)
	args = append(args, usageLabelIDs(view.Keys), usageLabelIDs(view.Groups))
	if view.Admin {
		args = append(args, usageLabelIDs(view.Users), usageLabelIDs(view.Accounts))
	} else {
		args = append(args, owner)
	}

	rows, err := r.queryUsageListLabels(ctx, view.Admin, args...)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := rows.Close(); err == nil {
			err = closeErr
		}
	}()
	var kind, name, email string
	var id int64
	var deleted sql.NullTime
	var translations sql.RawBytes
	for rows.Next() {
		if err := rows.Scan(&kind, &id, &name, &email, &deleted, &translations); err != nil {
			return err
		}
		switch kind {
		case "user":
			u := &usagestats.UsageListUser{ID: id, Email: email, Username: name}
			if deleted.Valid {
				u.DeletedAt = new(deleted.Time)
			}
			view.Users[id] = u
		case "key":
			view.Keys[id] = &usagestats.UsageListName{ID: id, Name: name}
		case "account":
			view.Accounts[id] = &usagestats.UsageListName{ID: id, Name: name}
		case "group":
			if len(translations) != 0 && view.Language != "" {
				var labels domain.GroupI18n
				if err := json.Unmarshal(translations, &labels); err != nil {
					return err
				}
				name = labels.LocalizeName(view.Language, name)
			}
			view.Groups[id] = &usagestats.UsageListName{ID: id, Name: name}
		}
	}
	return rows.Err()
}

// The application repository and its two fixed statements share the pool's
// lifetime. database/sql releases driver statements with their connections,
// including on Ent shutdown. No request data or context is retained.
type usageListLabelStatements struct {
	personal, admin atomic.Pointer[sql.Stmt]
}

func (r *usageLogRepository) queryUsageListLabels(ctx context.Context, admin bool, args ...any) (*sql.Rows, error) {
	query, slot := personalUsageListLabelsSQL, &r.listLabels.personal
	if admin {
		query, slot = adminUsageListLabelsSQL, &r.listLabels.admin
	}
	// Use exactly the page executor. A transaction or wrapper (even one
	// embedding *sql.DB) must keep its scope, permissions and instrumentation.
	if r.db == nil || r.sql != r.db {
		return r.sql.QueryContext(ctx, query, args...)
	}
	stmt := slot.Load()
	if stmt == nil {
		next, err := r.db.PrepareContext(ctx, query)
		if err != nil {
			return nil, err
		}
		if err := ctx.Err(); err != nil {
			_ = next.Close()
			return nil, err
		}
		// Cold readers can race without waiting on another caller's context.
		// Once published the slot is immutable, even during pool shutdown.
		if slot.CompareAndSwap(nil, next) {
			stmt = next
		} else {
			_ = next.Close()
			stmt = slot.Load()
		}
	}
	return stmt.QueryContext(ctx, args...)
}
