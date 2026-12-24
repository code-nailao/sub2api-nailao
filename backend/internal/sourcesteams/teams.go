// Package sourcesteams manages collaboration inside the primary database.
// A team is a spending scope, never a login or a source of recharge credits.
package sourcesteams

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	app "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/shopspring/decimal"
	"golang.org/x/crypto/bcrypt"

	"github.com/Wei-Shaw/sub2api/internal/pkg/dbcleanup"
)

var (
	ErrForbidden = app.Forbidden("TEAM_FORBIDDEN", "没有权限，或团队及成员已暂停")
	ErrInvalid   = app.BadRequest("TEAM_INVALID", "请检查输入、额度和团队设置")
	ErrFunds     = app.Conflict("TEAM_FUNDS", "余额、可转出金额或可用额度不足")
	ErrBusy      = app.Conflict("TEAM_BUSY", "仍有冻结资金或待结算请求")
	ErrLimit     = app.Conflict("TEAM_LIMIT", "已达到团队、成员或邀请上限")
	ErrInvite    = app.Conflict("TEAM_INVITATION", "邀请已失效、已使用或不属于当前账号")
	ErrConflict  = app.Conflict("TEAM_CONFLICT", "当前状态不允许此操作，请刷新后重试")
)

const (
	Owner  = "owner"
	Admin  = "admin"
	Member = "member"
)

type Settings struct {
	Enabled    bool `json:"enabled"`
	MaxOwned   int  `json:"max_owned_teams"`
	MaxMembers int  `json:"default_max_members"`
	MaxKeys    int  `json:"default_max_api_keys"`
}

type Session struct {
	ctx                       context.Context
	tx                        *sql.Tx
	user, team, owner, wallet int64
	role                      string
	siteAdmin                 bool
	Settings                  Settings
	ChangedUsers              []int64
}

type Action func(*Session) (any, error)

// Run derives privileges from the authenticated actor on each transaction.
// A site administrator must explicitly use the separate admin endpoints.
func Run(ctx context.Context, db *sql.DB, user, team int64, siteAdmin, write bool, action Action) (_ any, _ []int64, retErr error) {
	opts := &sql.TxOptions{}
	if !write {
		opts.ReadOnly = true
		opts.Isolation = sql.LevelRepeatableRead
	}
	tx, err := db.BeginTx(ctx, opts)
	if err != nil {
		return nil, nil, err
	}
	defer dbcleanup.Rollback(tx, &retErr)
	s := &Session{ctx: ctx, tx: tx, user: user, team: team, siteAdmin: siteAdmin}
	lock := ""
	if write {
		lock = " FOR SHARE"
		if siteAdmin && team == 0 {
			lock = " FOR UPDATE"
		}
	}
	cfg := &s.Settings
	err = tx.QueryRowContext(ctx, `SELECT enabled,max_owned_teams,default_max_members,default_max_api_keys FROM sources_team_settings WHERE id=1`+lock).Scan(&cfg.Enabled, &cfg.MaxOwned, &cfg.MaxMembers, &cfg.MaxKeys)
	if err != nil {
		return nil, nil, err
	}
	var actor string
	err = tx.QueryRowContext(ctx, `SELECT role FROM users WHERE id=$1 AND deleted_at IS NULL AND status='active'`, user).Scan(&actor)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, nil, err
	}
	if err != nil || actor == "team_wallet" || siteAdmin && actor != "admin" {
		return nil, nil, ErrForbidden
	}
	if !siteAdmin && !cfg.Enabled && (write || team != 0) {
		return nil, nil, ErrForbidden
	}
	if team > 0 {
		if err = s.open(team, write); err != nil {
			return nil, nil, err
		}
	}
	data, err := action(s)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, ErrForbidden
	}
	if err != nil {
		return nil, nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, nil, err
	}
	return data, s.ChangedUsers, nil
}

func (s *Session) open(team int64, write bool) error {
	lock := ""
	if write {
		lock = " FOR UPDATE"
	}
	var status string
	err := s.tx.QueryRowContext(s.ctx, `SELECT owner_user_id,wallet_user_id,status FROM sources_teams WHERE id=$1 AND deleted_at IS NULL`+lock, team).Scan(&s.owner, &s.wallet, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrForbidden
	}
	if err != nil {
		return err
	}
	s.team = team
	if s.siteAdmin {
		return nil
	}
	if status != "active" || !s.Settings.Enabled {
		return ErrForbidden
	}
	err = s.tx.QueryRowContext(s.ctx, `SELECT role FROM sources_team_members WHERE team_id=$1 AND user_id=$2 AND status='active'`, team, s.user).Scan(&s.role)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrForbidden
	}
	return err
}

func (s *Session) manager() bool { return s.role == Owner || s.role == Admin || s.siteAdmin }

func (s *Session) exec(query string, args ...any) error {
	_, err := s.tx.ExecContext(s.ctx, query, args...)
	return err
}

func (s *Session) one(query string, args ...any) (json.RawMessage, error) {
	var data json.RawMessage
	err := s.tx.QueryRowContext(s.ctx, query, args...).Scan(&data)
	return data, err
}

func (s *Session) list(query string, args ...any) (json.RawMessage, error) {
	return s.one(`SELECT coalesce(json_agg(records),'[]'::json) FROM (`+query+`) records`, args...)
}

func (s *Session) verify(password string) error {
	var hash string
	err := s.tx.QueryRowContext(s.ctx, `SELECT password_hash FROM users WHERE id=$1 AND status='active' AND deleted_at IS NULL`, s.user).Scan(&hash)
	if err != nil {
		return err
	}
	if password == "" || len(password) > 72 || bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
		return app.Forbidden("TEAM_PASSWORD", "请用当前账号的登录密码确认")
	}
	return nil
}

func validText(v string, n int) bool {
	return utf8.RuneCountInString(v) <= n && strings.IndexFunc(v, unicode.IsControl) == -1
}

func validLimit(n int) bool { return n > 0 && n <= 10000 }

func validAmount(d decimal.Decimal) bool {
	return d.Exponent() >= -8 && d.Exponent() <= 10 && !d.IsNegative() && d.LessThanOrEqual(decimal.NewFromInt(1000000000))
}

func (s *Session) UpdateSettings(in Settings) (any, error) {
	if !s.siteAdmin {
		return nil, ErrForbidden
	}
	if !validLimit(in.MaxOwned) || !validLimit(in.MaxMembers) || !validLimit(in.MaxKeys) {
		return nil, ErrInvalid
	}
	return in, s.exec(`UPDATE sources_team_settings SET enabled=$1,max_owned_teams=$2,default_max_members=$3,default_max_api_keys=$4 WHERE id=1`, in.Enabled, in.MaxOwned, in.MaxMembers, in.MaxKeys)
}

type TeamInput struct {
	Name        *string          `json:"name"`
	Description *string          `json:"description"`
	AllowKeys   *bool            `json:"allow_member_key_creation"`
	Daily       *decimal.Decimal `json:"daily_limit_usd"`
	Monthly     *decimal.Decimal `json:"monthly_limit_usd"`
	Status      *string          `json:"status"`
	MaxMembers  *int             `json:"max_members"`
	MaxKeys     *int             `json:"max_api_keys"`
}

func (s *Session) validate(in TeamInput) error {
	if in.Name != nil {
		*in.Name = strings.TrimSpace(*in.Name)
		if *in.Name == "" || !validText(*in.Name, 80) {
			return ErrInvalid
		}
	}
	if in.Description != nil && (!validText(*in.Description, 500)) || in.Daily != nil && !validAmount(*in.Daily) || in.Monthly != nil && !validAmount(*in.Monthly) {
		return ErrInvalid
	}
	if !s.siteAdmin && (in.Status != nil || in.MaxMembers != nil || in.MaxKeys != nil) {
		return ErrForbidden
	}
	if in.Status != nil && *in.Status != "active" && *in.Status != "disabled" || in.MaxMembers != nil && !validLimit(*in.MaxMembers) || in.MaxKeys != nil && !validLimit(*in.MaxKeys) {
		return ErrInvalid
	}
	return nil
}

func (s *Session) checkOwned(user int64) error {
	var count int
	// Serialize concurrent creation and ownership transfers with user deletion.
	if err := s.tx.QueryRowContext(s.ctx, `SELECT 1 FROM users WHERE id=$1 AND status='active' AND deleted_at IS NULL AND role<>'team_wallet' FOR UPDATE`, user).Scan(&count); err != nil {
		return err
	}
	if err := s.tx.QueryRowContext(s.ctx, `SELECT count(*) FROM sources_teams WHERE owner_user_id=$1 AND deleted_at IS NULL`, user).Scan(&count); err != nil {
		return err
	}
	if count >= s.Settings.MaxOwned {
		return ErrLimit
	}
	return nil
}

func randomID() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

func (s *Session) Create(in TeamInput) (any, error) {
	if in.Name == nil || s.siteAdmin {
		return nil, ErrInvalid
	}
	if err := s.validate(in); err != nil {
		return nil, err
	}
	if err := s.checkOwned(s.user); err != nil {
		return nil, err
	}
	walletID, err := randomID()
	if err != nil {
		return nil, err
	}
	err = s.tx.QueryRowContext(s.ctx, `INSERT INTO users(email,password_hash,role,status,balance_notify_enabled,username)
 VALUES ($1,'!','team_wallet','disabled',false,$2) RETURNING id`, "team-"+walletID+"@wallet.invalid", *in.Name).Scan(&s.wallet)
	if err != nil {
		return nil, err
	}
	err = s.tx.QueryRowContext(s.ctx, `INSERT INTO sources_teams(name,description,owner_user_id,wallet_user_id,
 max_members,max_api_keys,allow_member_key_creation,daily_limit_usd,monthly_limit_usd)
 VALUES ($1,coalesce($2,''),$3,$4,$5,$6,coalesce($7,false),coalesce($8,0),coalesce($9,0)) RETURNING id`,
		*in.Name, in.Description, s.user, s.wallet, s.Settings.MaxMembers, s.Settings.MaxKeys, in.AllowKeys, in.Daily, in.Monthly).Scan(&s.team)
	if err != nil {
		return nil, err
	}
	if err = s.exec(`INSERT INTO sources_team_members(team_id,user_id,role) VALUES ($1,$2,'owner')`, s.team, s.user); err != nil {
		return nil, err
	}
	s.owner, s.role = s.user, Owner
	return s.Detail()
}

func (s *Session) Update(in TeamInput) (any, error) {
	if s.role != Owner && !s.siteAdmin {
		return nil, ErrForbidden
	}
	if err := s.validate(in); err != nil {
		return nil, err
	}
	if in.Daily != nil || in.Monthly != nil {
		if err := s.noHolds(0); err != nil {
			return nil, err
		}
	}
	if in.MaxMembers != nil || in.MaxKeys != nil {
		var ok bool
		err := s.tx.QueryRowContext(s.ctx, `SELECT ($2::int IS NULL OR $2 >= (SELECT count(*) FROM sources_team_members WHERE team_id=$1 AND status<>'removed'))
 AND ($3::int IS NULL OR $3 >= (SELECT count(*) FROM sources_team_keys k JOIN api_keys a ON a.id=k.api_key_id WHERE k.team_id=$1 AND a.deleted_at IS NULL))`, s.team, in.MaxMembers, in.MaxKeys).Scan(&ok)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, ErrLimit
		}
	}
	err := s.exec(`UPDATE sources_teams SET name=coalesce($2,name),description=coalesce($3,description),
 allow_member_key_creation=coalesce($4,allow_member_key_creation),daily_limit_usd=coalesce($5,daily_limit_usd),
 monthly_limit_usd=coalesce($6,monthly_limit_usd),status=coalesce($7,status),max_members=coalesce($8,max_members),
 max_api_keys=coalesce($9,max_api_keys) WHERE id=$1`, s.team, in.Name, in.Description, in.AllowKeys, in.Daily, in.Monthly, in.Status, in.MaxMembers, in.MaxKeys)
	if err != nil {
		return nil, err
	}
	if in.Status != nil && *in.Status == "disabled" {
		if err = s.revoke(0); err != nil {
			return nil, err
		}
	}
	return s.Detail()
}

// KeyAccess shares this request's authorization snapshot with scoped key and
// usage handlers. The administrator route deliberately has no membership role.
func (s *Session) KeyAccess() (tx *sql.Tx, wallet int64, role string) {
	return s.tx, s.wallet, s.role
}
