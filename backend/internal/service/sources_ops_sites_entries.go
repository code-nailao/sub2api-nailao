package service

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

type SourcesOpsSiteActivity struct {
	ID         int64     `json:"id"`
	Action     string    `json:"action"`
	OccurredAt time.Time `json:"occurred_at"`
}

type SourcesOpsSiteNotice struct {
	ID        int64     `json:"id"`
	Title     string    `json:"title"`
	Body      string    `json:"body"`
	Revision  int64     `json:"revision"`
	UpdatedAt time.Time `json:"updated_at"`
}

type SourcesOpsSiteNoticeInput struct {
	Title    string `json:"title"`
	Body     string `json:"body"`
	Revision int64  `json:"revision,omitempty"`
}

func readSourcesOpsSiteEntries[T any](ctx context.Context, s *AccountOperationsService, id int64, page SourcesOpsSitePagination,
	countSQL, pageSQL string, scan func(*sql.Rows) (T, error)) (SourcesOpsSitePage[T], error) {
	var empty SourcesOpsSitePage[T]
	if id <= 0 || !page.valid() {
		return empty, ErrSourcesOpsSiteInvalid
	}
	db, err := s.sourcesOpsSitesDB()
	if err != nil {
		return empty, err
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return empty, err
	}
	defer func() { _ = tx.Rollback() }()
	var total int
	if err := tx.QueryRowContext(ctx, countSQL, id).Scan(&total); errors.Is(err, sql.ErrNoRows) {
		return empty, ErrSourcesOpsSiteNotFound
	} else if err != nil {
		return empty, err
	}
	rows, err := tx.QueryContext(ctx, pageSQL, id, page.Size, page.offset())
	if err != nil {
		return empty, err
	}
	defer func() { _ = rows.Close() }()
	items := make([]T, 0, page.Size)
	for rows.Next() {
		item, err := scan(rows)
		if err != nil {
			return empty, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return empty, err
	}
	return sourcesOpsSitePersistedPage(items, total, page), tx.Commit()
}

func (s *AccountOperationsService) ListSourcesOpsSiteActivity(ctx context.Context, id int64, page SourcesOpsSitePagination) (SourcesOpsSitePage[SourcesOpsSiteActivity], error) {
	return readSourcesOpsSiteEntries(ctx, s, id, page,
		`SELECT (SELECT count(*) FROM sources_ops_site_activity WHERE site_id=$1) FROM sources_ops_sites WHERE id=$1`,
		`SELECT id, action, occurred_at FROM sources_ops_site_activity WHERE site_id=$1 ORDER BY id DESC LIMIT $2 OFFSET $3`,
		func(rows *sql.Rows) (SourcesOpsSiteActivity, error) {
			var item SourcesOpsSiteActivity
			err := rows.Scan(&item.ID, &item.Action, &item.OccurredAt)
			return item, err
		})
}

func (s *AccountOperationsService) ListSourcesOpsSiteNotices(ctx context.Context, id int64, page SourcesOpsSitePagination) (SourcesOpsSitePage[SourcesOpsSiteNotice], error) {
	return readSourcesOpsSiteEntries(ctx, s, id, page,
		`SELECT (SELECT count(*) FROM sources_ops_site_notices WHERE site_id=$1) FROM sources_ops_sites WHERE id=$1`,
		`SELECT id, title, body, revision, updated_at FROM sources_ops_site_notices WHERE site_id=$1
		ORDER BY updated_at DESC, id DESC LIMIT $2 OFFSET $3`,
		func(rows *sql.Rows) (SourcesOpsSiteNotice, error) { return scanSourcesOpsSiteNotice(rows) })
}

const sourcesOpsSiteNoticeColumns = "id, title, body, revision, updated_at"

func scanSourcesOpsSiteNotice(row interface{ Scan(...any) error }) (SourcesOpsSiteNotice, error) {
	var notice SourcesOpsSiteNotice
	err := row.Scan(&notice.ID, &notice.Title, &notice.Body, &notice.Revision, &notice.UpdatedAt)
	return notice, err
}

func (s *AccountOperationsService) SaveSourcesOpsSiteNotice(ctx context.Context, siteID, noticeID int64, in SourcesOpsSiteNoticeInput) (SourcesOpsSiteNotice, error) {
	title, titleOK := sourcesOpsSiteText(in.Title, 160, true, false)
	body, bodyOK := sourcesOpsSiteText(in.Body, 4000, true, true)
	if siteID <= 0 || noticeID < 0 || noticeID == 0 && in.Revision != 0 ||
		noticeID > 0 && in.Revision <= 0 || !titleOK || !bodyOK {
		return SourcesOpsSiteNotice{}, ErrSourcesOpsSiteInvalid
	}
	var notice SourcesOpsSiteNotice
	err := s.sourcesOpsSitesTransaction(ctx, func(tx *sql.Tx) error {
		if _, err := lockSourcesOpsSite(ctx, tx, siteID); err != nil {
			return err
		}
		var err error
		action := "notice_added"
		if noticeID == 0 {
			notice, err = scanSourcesOpsSiteNotice(tx.QueryRowContext(ctx,
				`INSERT INTO sources_ops_site_notices (site_id,title,body) VALUES ($1,$2,$3) RETURNING `+sourcesOpsSiteNoticeColumns,
				siteID, title, body))
		} else {
			action = "notice_updated"
			var current SourcesOpsSiteNotice
			current, err = getSourcesOpsSiteNoticeForChange(ctx, tx, siteID, noticeID, in.Revision)
			if err != nil {
				return err
			}
			if current.Title == title && current.Body == body {
				notice = current
				return nil
			}
			notice, err = scanSourcesOpsSiteNotice(tx.QueryRowContext(ctx, `
				UPDATE sources_ops_site_notices SET title=$3, body=$4, revision=revision+1, updated_at=now()
				WHERE site_id=$1 AND id=$2 RETURNING `+sourcesOpsSiteNoticeColumns, siteID, noticeID, title, body))
		}
		if err != nil {
			return err
		}
		return sourcesOpsSiteActivity(ctx, tx, siteID, action)
	})
	return notice, err
}

func getSourcesOpsSiteNoticeForChange(ctx context.Context, tx *sql.Tx, siteID, noticeID, revision int64) (SourcesOpsSiteNotice, error) {
	notice, err := scanSourcesOpsSiteNotice(tx.QueryRowContext(ctx,
		"SELECT "+sourcesOpsSiteNoticeColumns+" FROM sources_ops_site_notices WHERE site_id=$1 AND id=$2 FOR UPDATE", siteID, noticeID))
	if errors.Is(err, sql.ErrNoRows) {
		return SourcesOpsSiteNotice{}, ErrSourcesOpsSiteNotFound
	}
	if err != nil {
		return SourcesOpsSiteNotice{}, err
	}
	if notice.Revision != revision {
		return SourcesOpsSiteNotice{}, ErrSourcesOpsSiteVersion
	}
	return notice, nil
}

func (s *AccountOperationsService) DeleteSourcesOpsSiteNotice(ctx context.Context, siteID, noticeID, revision int64) error {
	if siteID <= 0 || noticeID <= 0 || revision <= 0 {
		return ErrSourcesOpsSiteInvalid
	}
	return s.sourcesOpsSitesTransaction(ctx, func(tx *sql.Tx) error {
		if _, err := lockSourcesOpsSite(ctx, tx, siteID); err != nil {
			return err
		}
		if _, err := getSourcesOpsSiteNoticeForChange(ctx, tx, siteID, noticeID, revision); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM sources_ops_site_notices WHERE site_id=$1 AND id=$2", siteID, noticeID); err != nil {
			return err
		}
		return sourcesOpsSiteActivity(ctx, tx, siteID, "notice_deleted")
	})
}
