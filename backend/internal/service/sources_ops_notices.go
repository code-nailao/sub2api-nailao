package service

import (
	"context"
	"database/sql"
	"errors"
	"math/big"
	"net/mail"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/google/uuid"
	"github.com/lib/pq"
)

const (
	noticeMaxChannels = 100
	noticeMaxRules    = 400
	noticePageLimit   = 100
	noticeWallet      = "balance"
	noticeQuota5h     = "quota_5h"
	noticeQuota7d     = "quota_7d"
)

var (
	ErrNoticeInput       = infraerrors.BadRequest("NOTICE_INPUT", "Invalid notification configuration")
	ErrNoticeScope       = infraerrors.BadRequest("NOTICE_SCOPE", "The notification target or channel is unavailable")
	ErrNoticeDestination = infraerrors.BadRequest("NOTICE_DESTINATION", "Invalid notification destination")
	ErrNoticeConflict    = infraerrors.Conflict("NOTICE_CONFLICT", "Notification configuration changed or already exists")
	ErrNoticeMissing     = infraerrors.NotFound("NOTICE_NOT_FOUND", "Notification configuration was not found")
	ErrNoticeLimit       = infraerrors.Conflict("NOTICE_LIMIT", "Notification configuration limit reached")
	ErrNoticeUnavailable = infraerrors.ServiceUnavailable("NOTICE_UNAVAILABLE", "Notification service is unavailable")
	ErrNoticeTestWait    = infraerrors.New(429, "NOTICE_TEST_WAIT", "A recent test is already queued or was just attempted")
)

type NoticeConfig struct {
	Enabled   bool       `json:"enabled"`
	Revision  int64      `json:"revision"`
	EnabledAt *time.Time `json:"enabled_at,omitempty"`
}

type NoticeChannel struct {
	ID         int64     `json:"id"`
	Name       string    `json:"name"`
	Kind       string    `json:"kind"`
	Enabled    bool      `json:"enabled"`
	Configured bool      `json:"configured"`
	Signed     bool      `json:"signed"`
	Revision   int64     `json:"revision"`
	UpdatedAt  time.Time `json:"updated_at"`

	destinationCipher string
	secretCipher      string
}

type NoticeChannelInput struct {
	Revision    int64   `json:"revision"`
	Name        string  `json:"name"`
	Kind        string  `json:"kind"`
	Enabled     bool    `json:"enabled"`
	Destination *string `json:"destination_secret"`
	Secret      *string `json:"secret"`
}

type NoticeRule struct {
	ID             int64     `json:"id"`
	Scope          string    `json:"scope"`
	TargetID       int64     `json:"target_id"`
	TargetName     string    `json:"target_name,omitempty"`
	Metric         string    `json:"metric"`
	Threshold      string    `json:"threshold"`
	Unit           string    `json:"unit"`
	Enabled        bool      `json:"enabled"`
	NotifyRecovery bool      `json:"notify_recovery"`
	NotifyFailure  bool      `json:"notify_failure"`
	Cooldown       int       `json:"cooldown_minutes"`
	ChannelIDs     []int64   `json:"channel_ids"`
	Revision       int64     `json:"revision"`
	UpdatedAt      time.Time `json:"updated_at"`
}

type NoticeOverview struct {
	Config          NoticeConfig `json:"config"`
	Channels        int64        `json:"channels"`
	EnabledChannels int64        `json:"enabled_channels"`
	Rules           int64        `json:"rules"`
	EnabledRules    int64        `json:"enabled_rules"`
	ActiveIncidents int64        `json:"active_incidents"`
	Queued          int64        `json:"queued"`
	Uncertain       int64        `json:"uncertain"`
}

type NoticePage struct{ Page, Size int }

func (p NoticePage) bounds() (int, int, error) {
	if p.Page < 1 || p.Page > 1000000 || p.Size < 1 || p.Size > noticePageLimit {
		return 0, 0, ErrNoticeInput
	}
	return p.Size, (p.Page - 1) * p.Size, nil
}

type noticeQueryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func noticeConfig(ctx context.Context, db noticeQueryer, lock bool) (NoticeConfig, error) {
	var cfg NoticeConfig
	query := `SELECT enabled, revision, enabled_at FROM sources_ops_notice_config WHERE id=1`
	if lock {
		query += ` FOR UPDATE`
	}
	err := db.QueryRowContext(ctx, query).Scan(&cfg.Enabled, &cfg.Revision, &cfg.EnabledAt)
	return cfg, err
}

func (s *AccountOperationsService) NoticeOverview(ctx context.Context) (NoticeOverview, error) {
	var out NoticeOverview
	var err error
	out.Config, err = noticeConfig(ctx, s.db, false)
	if err != nil {
		return out, err
	}
	err = s.db.QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM sources_ops_notice_channels),
		(SELECT count(*) FROM sources_ops_notice_channels WHERE enabled),
		(SELECT count(*) FROM sources_ops_notice_rules),
		(SELECT count(*) FROM sources_ops_notice_rules WHERE enabled),
		(SELECT count(DISTINCT (subject_key, metric, unit)) FROM sources_ops_notice_episodes e
		 WHERE active AND enabled_at=$1 AND updated_at > now()-interval '1 day'
		 AND EXISTS (SELECT 1 FROM sources_ops_notice_channels c WHERE c.id=e.channel_id AND c.enabled)),
		(SELECT count(*) FROM sources_ops_notice_records WHERE status IN ('pending','retry','sending')),
		(SELECT count(*) FROM sources_ops_notice_records WHERE status='uncertain')`, out.Config.EnabledAt).
		Scan(&out.Channels, &out.EnabledChannels, &out.Rules, &out.EnabledRules, &out.ActiveIncidents, &out.Queued, &out.Uncertain)
	return out, err
}

func (s *AccountOperationsService) SaveNoticeConfig(ctx context.Context, revision, actor int64, enabled bool) (NoticeConfig, error) {
	var out NoticeConfig
	if revision < 1 || actor < 1 {
		return out, ErrNoticeInput
	}
	err := s.withNoticeConfig(ctx, func(tx *sql.Tx, cfg NoticeConfig) error {
		if cfg.Revision != revision {
			return ErrNoticeConflict
		}
		out = cfg
		if cfg.Enabled == enabled {
			return nil
		}
		var enabledAt *time.Time
		event := "notifications_disabled"
		if enabled {
			now := time.Now().UTC()
			enabledAt = &now
			event = "notifications_enabled"
		}
		if err := tx.QueryRowContext(ctx, `UPDATE sources_ops_notice_config SET enabled=$1, enabled_at=$2,
			revision=revision+1 WHERE id=1 RETURNING enabled, revision, enabled_at`, enabled, enabledAt).
			Scan(&out.Enabled, &out.Revision, &out.EnabledAt); err != nil {
			return err
		}
		if !enabled {
			if _, err := tx.ExecContext(ctx, `UPDATE sources_ops_notice_records
				SET status='cancelled', result_code='notifications_disabled', updated_at=now()
				WHERE event<>'test' AND status IN ('pending','retry')`); err != nil {
				return err
			}
		}
		return noticeAudit(ctx, tx, event, actor, 0, 0, "", 0)
	})
	return out, err
}

// Configuration changes and queue claims share this row lock. A mutation
// cancels any matching delivery that has not been claimed for dispatch.
func (s *AccountOperationsService) withNoticeConfig(ctx context.Context, fn func(*sql.Tx, NoticeConfig) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	cfg, err := noticeConfig(ctx, tx, true)
	if err != nil {
		return err
	}
	if err := fn(tx, cfg); err != nil {
		return err
	}
	return tx.Commit()
}

func noticeConfigChanged(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, `UPDATE sources_ops_notice_config SET revision=revision+1 WHERE id=1`)
	return err
}

func noticeAudit(ctx context.Context, tx *sql.Tx, event string, actor, channelID, ruleID int64, scope string, target int64) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO sources_ops_notice_records(event,status,actor_id,channel_id,rule_id,scope,target_id)
		VALUES ($1,'recorded',$2,NULLIF($3::bigint,0),NULLIF($4::bigint,0),NULLIF($5,''),NULLIF($6::bigint,0))`,
		event, actor, channelID, ruleID, scope, target)
	return err
}

type noticeScanner interface{ Scan(...any) error }

const noticeChannelColumns = `id, name, kind, enabled, destination_cipher, secret_cipher, revision, updated_at`

func readNoticeChannel(row noticeScanner) (NoticeChannel, error) {
	var c NoticeChannel
	err := row.Scan(&c.ID, &c.Name, &c.Kind, &c.Enabled, &c.destinationCipher, &c.secretCipher, &c.Revision, &c.UpdatedAt)
	c.Configured = c.destinationCipher != "" || c.Kind == "primary_email"
	c.Signed = c.secretCipher != ""
	return c, err
}

func noticeChannel(ctx context.Context, db noticeQueryer, id int64) (NoticeChannel, error) {
	c, err := readNoticeChannel(db.QueryRowContext(ctx, `SELECT `+noticeChannelColumns+`
		FROM sources_ops_notice_channels WHERE id=$1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNoticeMissing
	}
	return c, err
}

func validNoticeChannelKind(kind string) bool {
	return slices.Contains([]string{"primary_email", "email", "webhook", "wecom", "dingtalk", "feishu", "bark"}, kind)
}

func (s *AccountOperationsService) ListNoticeChannels(ctx context.Context, page NoticePage, kind, query, enabled string) ([]NoticeChannel, int64, error) {
	limit, offset, err := page.bounds()
	if err != nil || (kind != "" && !validNoticeChannelKind(kind)) || len(query) > 200 || !validNoticeEnabled(enabled) {
		return nil, 0, ErrNoticeInput
	}
	const from = ` FROM sources_ops_notice_channels
		WHERE ($1='' OR kind=$1) AND ($2='' OR strpos(lower(name),lower($2))>0)
			AND ($3='' OR enabled::text=$3)`
	var total int64
	if err := s.db.QueryRowContext(ctx, `SELECT count(*)`+from, kind, query, enabled).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+noticeChannelColumns+from+` ORDER BY id DESC LIMIT $4 OFFSET $5`,
		kind, query, enabled, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	items := []NoticeChannel{}
	for rows.Next() {
		item, err := readNoticeChannel(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, item)
	}
	return items, total, rows.Err()
}

func validNoticeEnabled(enabled string) bool {
	return enabled == "" || enabled == "true" || enabled == "false"
}

func noticeEmail(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	address, err := mail.ParseAddress(raw)
	if err != nil || len(raw) > 254 || address.Address != raw || address.Name != "" || strings.ContainsAny(raw, "\r\n") {
		return "", ErrNoticeDestination
	}
	return strings.ToLower(raw), nil
}

func noticeLabel(raw string) (string, bool) {
	name := strings.TrimSpace(raw)
	return name, name != "" && utf8.RuneCountInString(name) <= 80 &&
		!strings.Contains(name, "://") && !strings.Contains(name, "@") && strings.IndexFunc(name, unicode.IsControl) < 0
}

func (s *AccountOperationsService) makeNoticeChannel(input NoticeChannelInput, previous NoticeChannel) (NoticeChannel, string, error) {
	c := previous
	var valid bool
	c.Name, valid = noticeLabel(input.Name)
	if !valid || !validNoticeChannelKind(input.Kind) || (c.ID != 0 && c.Kind != input.Kind) {
		return c, "", ErrNoticeInput
	}
	c.Kind, c.Enabled = input.Kind, input.Enabled
	supportsSecret := c.Kind == "webhook" || c.Kind == "dingtalk" || c.Kind == "feishu"
	if (!supportsSecret && input.Secret != nil) || (c.Kind == "primary_email" && input.Destination != nil) {
		return c, "", ErrNoticeInput
	}
	if c.Kind == "primary_email" {
		return c, "", nil
	}
	if s.encryptor == nil {
		return c, "", ErrNoticeUnavailable
	}
	var value string
	var err error
	switch {
	case input.Destination != nil:
		value = strings.TrimSpace(*input.Destination)
	case c.destinationCipher != "":
		value, err = s.encryptor.Decrypt(c.destinationCipher)
		if err != nil {
			return c, "", ErrNoticeUnavailable
		}
	}
	if c.Kind == "email" {
		value, err = noticeEmail(value)
	} else {
		_, _, err = noticeWebhookURL(c.Kind, value)
	}
	if err != nil {
		return c, "", err
	}
	if input.Destination != nil || c.destinationCipher == "" {
		c.destinationCipher, err = s.encryptor.Encrypt(value)
		if err != nil {
			return c, "", ErrNoticeUnavailable
		}
	}
	if input.Secret != nil {
		secret := strings.TrimSpace(*input.Secret)
		if len(secret) > 512 || strings.IndexFunc(secret, unicode.IsControl) >= 0 {
			return c, "", ErrNoticeInput
		}
		c.secretCipher = ""
		if secret != "" {
			c.secretCipher, err = s.encryptor.Encrypt(secret)
			if err != nil {
				return c, "", ErrNoticeUnavailable
			}
		}
	}
	return c, value, nil
}

func (s *AccountOperationsService) uniqueNoticeDestination(ctx context.Context, tx *sql.Tx, c NoticeChannel, raw string) error {
	rows, err := tx.QueryContext(ctx, `SELECT kind,destination_cipher FROM sources_ops_notice_channels WHERE id<>$1`, c.ID)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	key := noticeDestinationKey(c.Kind, raw)
	for rows.Next() {
		var kind, cipher string
		if err := rows.Scan(&kind, &cipher); err != nil {
			return err
		}
		if (kind == "primary_email" || c.Kind == "primary_email") && kind != c.Kind {
			continue
		}
		var destination string
		if cipher != "" {
			destination, err = s.encryptor.Decrypt(cipher)
			if err != nil {
				return ErrNoticeUnavailable
			}
		}
		if noticeDestinationKey(kind, destination) == key {
			return ErrNoticeConflict
		}
	}
	return rows.Err()
}

func (s *AccountOperationsService) SaveNoticeChannel(ctx context.Context, id, actor int64, input NoticeChannelInput) (NoticeChannel, error) {
	var out NoticeChannel
	if actor < 1 || id < 0 || (id == 0 && input.Revision != 0) || (id > 0 && input.Revision < 1) {
		return out, ErrNoticeInput
	}
	err := s.withNoticeConfig(ctx, func(tx *sql.Tx, _ NoticeConfig) error {
		var previous NoticeChannel
		if id > 0 {
			var err error
			previous, err = noticeChannel(ctx, tx, id)
			if err != nil {
				return err
			}
			if previous.Revision != input.Revision {
				return ErrNoticeConflict
			}
		} else if err := noticeLimit(ctx, tx, true); err != nil {
			return err
		}
		c, destination, err := s.makeNoticeChannel(input, previous)
		if err != nil {
			return err
		}
		if err := s.uniqueNoticeDestination(ctx, tx, c, destination); err != nil {
			return err
		}
		event := "channel_created"
		if id == 0 {
			out, err = readNoticeChannel(tx.QueryRowContext(ctx, `INSERT INTO sources_ops_notice_channels
				(name,kind,enabled,destination_cipher,secret_cipher) VALUES($1,$2,$3,$4,$5) RETURNING `+noticeChannelColumns,
				c.Name, c.Kind, c.Enabled, c.destinationCipher, c.secretCipher))
		} else {
			event = "channel_updated"
			out, err = readNoticeChannel(tx.QueryRowContext(ctx, `UPDATE sources_ops_notice_channels
				SET name=$1,enabled=$2,destination_cipher=$3,secret_cipher=$4,revision=revision+1,updated_at=now()
				WHERE id=$5 RETURNING `+noticeChannelColumns, c.Name, c.Enabled, c.destinationCipher, c.secretCipher, id))
			if err == nil {
				err = cancelNoticeDeliveries(ctx, tx, "channel", id)
			}
		}
		if err != nil {
			return err
		}
		if err := noticeConfigChanged(ctx, tx); err != nil {
			return err
		}
		return noticeAudit(ctx, tx, event, actor, out.ID, 0, "", 0)
	})
	return out, err
}

func noticeLimit(ctx context.Context, tx *sql.Tx, channels bool) error {
	query, maxRows := `SELECT count(*) FROM sources_ops_notice_rules`, noticeMaxRules
	if channels {
		query, maxRows = `SELECT count(*) FROM sources_ops_notice_channels`, noticeMaxChannels
	}
	var count int
	if err := tx.QueryRowContext(ctx, query).Scan(&count); err != nil {
		return err
	}
	if count >= maxRows {
		return ErrNoticeLimit
	}
	return nil
}

func cancelNoticeDeliveries(ctx context.Context, tx *sql.Tx, field string, id int64) error {
	query := `UPDATE sources_ops_notice_records SET status='cancelled',result_code='configuration_changed',updated_at=now()
		WHERE status IN ('pending','retry') AND rule_id=$1`
	if field == "channel" {
		query = `UPDATE sources_ops_notice_records SET status='cancelled',result_code='configuration_changed',updated_at=now()
			WHERE status IN ('pending','retry') AND channel_id=$1`
	}
	_, err := tx.ExecContext(ctx, query, id)
	return err
}

func (s *AccountOperationsService) DeleteNoticeChannel(ctx context.Context, id, revision, actor int64) error {
	if id < 1 || revision < 1 || actor < 1 {
		return ErrNoticeInput
	}
	return s.withNoticeConfig(ctx, func(tx *sql.Tx, _ NoticeConfig) error {
		channel, err := noticeChannel(ctx, tx, id)
		if err != nil {
			return err
		}
		if channel.Revision != revision {
			return ErrNoticeConflict
		}
		var inUse bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sources_ops_notice_rules WHERE $1=ANY(channel_ids))`, id).Scan(&inUse); err != nil {
			return err
		}
		if inUse {
			return ErrNoticeScope
		}
		if err := cancelNoticeDeliveries(ctx, tx, "channel", id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM sources_ops_notice_channels WHERE id=$1`, id); err != nil {
			return err
		}
		if err := noticeConfigChanged(ctx, tx); err != nil {
			return err
		}
		return noticeAudit(ctx, tx, "channel_deleted", actor, id, 0, "", 0)
	})
}

var noticeDecimal = regexp.MustCompile(`^[0-9]{1,18}(\.[0-9]{1,12})?$`)
var noticeBalanceUnit = regexp.MustCompile(`^[\p{L}\p{N}$€£¥₩₹._-]{1,16}$`)

func validNoticeMetric(metric string) bool {
	return metric == noticeWallet || metric == noticeQuota5h || metric == noticeQuota7d
}

func validateNoticeRule(input *NoticeRule) error {
	input.Unit, input.Threshold = strings.TrimSpace(input.Unit), strings.TrimSpace(input.Threshold)
	if (input.Scope != "account" && input.Scope != "group") || input.TargetID < 1 || !validNoticeMetric(input.Metric) ||
		!noticeDecimal.MatchString(input.Threshold) || input.Cooldown < 5 || input.Cooldown > 10080 ||
		len(input.ChannelIDs) < 1 || len(input.ChannelIDs) > 12 {
		return ErrNoticeInput
	}
	threshold, ok := new(big.Rat).SetString(input.Threshold)
	if !ok {
		return ErrNoticeInput
	}
	if input.Metric == noticeWallet {
		if !noticeBalanceUnit.MatchString(input.Unit) {
			return ErrNoticeInput
		}
	} else if input.Unit != "" || threshold.Sign() <= 0 || threshold.Cmp(big.NewRat(100, 1)) > 0 ||
		(input.NotifyFailure && input.Metric != noticeQuota7d) {
		return ErrNoticeInput
	}
	ids := slices.Clone(input.ChannelIDs)
	slices.Sort(ids)
	if ids[0] <= 0 || len(slices.Compact(slices.Clone(ids))) != len(ids) {
		return ErrNoticeInput
	}
	input.ChannelIDs = ids
	return nil
}

const noticeRuleColumns = `r.id,r.scope,r.target_id,r.metric,r.threshold,r.unit,r.enabled,
	r.notify_recovery,r.notify_failure,r.cooldown_minutes,r.channel_ids,r.revision,r.updated_at`

func readNoticeRule(row noticeScanner, name bool) (NoticeRule, error) {
	var r NoticeRule
	dest := []any{&r.ID, &r.Scope, &r.TargetID, &r.Metric, &r.Threshold, &r.Unit, &r.Enabled,
		&r.NotifyRecovery, &r.NotifyFailure, &r.Cooldown, pq.Array(&r.ChannelIDs), &r.Revision, &r.UpdatedAt}
	if name {
		dest = append(dest, &r.TargetName)
	}
	err := row.Scan(dest...)
	return r, err
}

func (s *AccountOperationsService) ListNoticeRules(ctx context.Context, page NoticePage, scope, metric, query, enabled string) ([]NoticeRule, int64, error) {
	limit, offset, err := page.bounds()
	if err != nil || (scope != "" && scope != "account" && scope != "group") ||
		(metric != "" && !validNoticeMetric(metric)) || len(query) > 200 || !validNoticeEnabled(enabled) {
		return nil, 0, ErrNoticeInput
	}
	const from = ` FROM sources_ops_notice_rules r
		LEFT JOIN accounts a ON r.scope='account' AND a.id=r.target_id AND a.deleted_at IS NULL
		LEFT JOIN groups g ON r.scope='group' AND g.id=r.target_id AND g.deleted_at IS NULL
		WHERE ($1='' OR r.scope=$1) AND ($2='' OR r.metric=$2)
		AND ($3='' OR r.target_id::text=$3 OR strpos(lower(coalesce(a.name,g.name,'')),lower($3))>0)
		AND ($4='' OR r.enabled::text=$4)`
	var total int64
	if err := s.db.QueryRowContext(ctx, `SELECT count(*)`+from, scope, metric, query, enabled).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+noticeRuleColumns+`,coalesce(a.name,g.name,'')`+from+
		` ORDER BY r.id DESC LIMIT $5 OFFSET $6`, scope, metric, query, enabled, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	items := []NoticeRule{}
	for rows.Next() {
		item, err := readNoticeRule(rows, true)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, item)
	}
	return items, total, rows.Err()
}

func (s *AccountOperationsService) SaveNoticeRule(ctx context.Context, id, actor int64, input NoticeRule) (NoticeRule, error) {
	var out NoticeRule
	if actor < 1 || id < 0 || (id == 0 && input.Revision != 0) || (id > 0 && input.Revision < 1) {
		return out, ErrNoticeInput
	}
	if err := validateNoticeRule(&input); err != nil {
		return out, err
	}
	err := s.withNoticeConfig(ctx, func(tx *sql.Tx, _ NoticeConfig) error {
		if id > 0 {
			if _, err := checkedNoticeRule(ctx, tx, id, input.Revision); err != nil {
				return err
			}
		} else if err := noticeLimit(ctx, tx, false); err != nil {
			return err
		}
		if err := validateNoticeReferences(ctx, tx, input); err != nil {
			return err
		}
		args := []any{input.Scope, input.TargetID, input.Metric, input.Threshold, input.Unit, input.Enabled,
			input.NotifyRecovery, input.NotifyFailure, input.Cooldown, pq.Array(input.ChannelIDs)}
		event := "rule_created"
		var err error
		if id == 0 {
			out, err = readNoticeRule(tx.QueryRowContext(ctx, `INSERT INTO sources_ops_notice_rules AS r
				(scope,target_id,metric,threshold,unit,enabled,notify_recovery,notify_failure,cooldown_minutes,channel_ids)
				VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING `+noticeRuleColumns, args...), false)
		} else {
			event = "rule_updated"
			out, err = readNoticeRule(tx.QueryRowContext(ctx, `UPDATE sources_ops_notice_rules r SET
				scope=$1,target_id=$2,metric=$3,threshold=$4,unit=$5,enabled=$6,notify_recovery=$7,notify_failure=$8,
				cooldown_minutes=$9,channel_ids=$10,revision=revision+1,updated_at=now()
				WHERE id=$11 RETURNING `+noticeRuleColumns, append(args, id)...), false)
			if err == nil {
				err = cancelNoticeDeliveries(ctx, tx, "rule", id)
			}
		}
		var pgErr *pq.Error
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return ErrNoticeConflict
		}
		if err != nil {
			return err
		}
		if err := noticeConfigChanged(ctx, tx); err != nil {
			return err
		}
		return noticeAudit(ctx, tx, event, actor, 0, out.ID, out.Scope, out.TargetID)
	})
	return out, err
}

func validateNoticeReferences(ctx context.Context, tx *sql.Tx, input NoticeRule) error {
	var exists bool
	query := `SELECT EXISTS(SELECT 1 FROM ` + noticeTargetTable(input.Scope, input.Metric) + ` AND id=$1)`
	if err := tx.QueryRowContext(ctx, query, input.TargetID).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return ErrNoticeScope
	}
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM sources_ops_notice_channels WHERE id=ANY($1)`,
		pq.Array(input.ChannelIDs)).Scan(&n); err != nil {
		return err
	}
	if n != len(input.ChannelIDs) {
		return ErrNoticeScope
	}
	return nil
}

func checkedNoticeRule(ctx context.Context, tx *sql.Tx, id, revision int64) (NoticeRule, error) {
	r, err := readNoticeRule(tx.QueryRowContext(ctx, `SELECT `+noticeRuleColumns+` FROM sources_ops_notice_rules r WHERE id=$1`, id), false)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNoticeMissing
	}
	if err == nil && r.Revision != revision {
		return r, ErrNoticeConflict
	}
	return r, err
}

func (s *AccountOperationsService) DeleteNoticeRule(ctx context.Context, id, revision, actor int64) error {
	if id < 1 || revision < 1 || actor < 1 {
		return ErrNoticeInput
	}
	return s.withNoticeConfig(ctx, func(tx *sql.Tx, _ NoticeConfig) error {
		r, err := checkedNoticeRule(ctx, tx, id, revision)
		if err != nil {
			return err
		}
		if err := cancelNoticeDeliveries(ctx, tx, "rule", id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM sources_ops_notice_rules WHERE id=$1`, id); err != nil {
			return err
		}
		if err := noticeConfigChanged(ctx, tx); err != nil {
			return err
		}
		return noticeAudit(ctx, tx, "rule_deleted", actor, 0, id, r.Scope, r.TargetID)
	})
}

func (s *AccountOperationsService) QueueNoticeTest(ctx context.Context, id, revision, actor int64, requestID string) (NoticeRecord, error) {
	var record NoticeRecord
	request, err := uuid.Parse(requestID)
	if id < 1 || revision < 1 || actor < 1 || err != nil || request == uuid.Nil || request.String() != requestID {
		return record, ErrNoticeInput
	}
	err = s.withNoticeConfig(ctx, func(tx *sql.Tx, _ NoticeConfig) error {
		previous, err := readNoticeRecord(tx.QueryRowContext(ctx, `SELECT `+noticeRecordProjection+
			` FROM sources_ops_notice_records WHERE request_id=$1`, requestID))
		if err == nil {
			if previous.ChannelID != id || previous.ActorID != actor {
				return ErrNoticeConflict
			}
			record = previous
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		channel, err := noticeChannel(ctx, tx, id)
		if err != nil {
			return err
		}
		if channel.Revision != revision {
			return ErrNoticeConflict
		}
		var recent bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sources_ops_notice_records
			WHERE channel_id=$1 AND event='test' AND (status IN ('pending','sending') OR created_at>now()-interval '1 minute'))`, id).Scan(&recent); err != nil {
			return err
		}
		if recent {
			return ErrNoticeTestWait
		}
		emailCipher := ""
		if channel.Kind == "primary_email" {
			emailCipher, err = s.pinNoticePrimaryEmail(ctx)
			if err != nil {
				return err
			}
		}
		record, err = readNoticeRecord(tx.QueryRowContext(ctx, `INSERT INTO sources_ops_notice_records
			(event,status,actor_id,channel_id,channel_revision,primary_email_cipher,request_id,next_attempt_at)
			VALUES ('test','pending',$1,$2,$3,NULLIF($4,''),$5,now()) RETURNING `+noticeRecordProjection,
			actor, id, revision, emailCipher, requestID))
		return err
	})
	return record, err
}

type NoticeTarget struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

func noticeTargetTable(scope, metric string) string {
	if scope == "group" {
		return `groups WHERE deleted_at IS NULL`
	}
	if scope != "account" {
		return ""
	}
	if metric == noticeWallet {
		return `accounts WHERE deleted_at IS NULL AND parent_account_id IS NULL AND type='apikey'`
	}
	return `accounts WHERE deleted_at IS NULL AND parent_account_id IS NULL AND type IN ('oauth','setup-token')`
}

// Target pickers get the minimum metadata needed for a rule. They do not fetch
// the native account configuration or any wallet destination.
func (s *AccountOperationsService) ListNoticeTargets(ctx context.Context, p NoticePage, scope, metric, query string) ([]NoticeTarget, int64, error) {
	limit, offset, err := p.bounds()
	table := noticeTargetTable(scope, metric)
	if err != nil || table == "" || !validNoticeMetric(metric) || len(query) > 200 {
		return nil, 0, ErrNoticeInput
	}
	from := ` FROM ` + table + ` AND ($1='' OR strpos(lower(name),lower($1))>0 OR id::text=$1)`
	var total int64
	if err := s.db.QueryRowContext(ctx, `SELECT count(*)`+from, query).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id,name`+from+` ORDER BY lower(name),id LIMIT $2 OFFSET $3`, query, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()
	items := []NoticeTarget{}
	for rows.Next() {
		var item NoticeTarget
		if err := rows.Scan(&item.ID, &item.Name); err != nil {
			return nil, 0, err
		}
		items = append(items, item)
	}
	return items, total, rows.Err()
}
