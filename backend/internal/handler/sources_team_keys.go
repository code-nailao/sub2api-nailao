package handler

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/pkg/dbcleanup"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/sourcesteamkeys"
	"github.com/Wei-Shaw/sub2api/internal/sourcesteams"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

type teamKeyAccess struct {
	team, actor, wallet int64
	role                string
	allowCreate         bool
	maxKeys             int
}

func (a teamKeyAccess) memberFilter() int64 {
	if a.role == sourcesteams.Owner || a.role == sourcesteams.Admin {
		return 0
	}
	return a.actor
}

// A manager pause must not be flattened to a self-service switch. The public
// status remains inactive. Platform-disabled keys cannot be reactivated here.
const managedPause = "managed_inactive"

func (a teamKeyAccess) permissions(creator int64, role, status string, active bool) (edit, remove bool) {
	if !active {
		return false, a.role == sourcesteams.Owner
	}
	allowed := a.role == sourcesteams.Owner ||
		(a.role == sourcesteams.Admin && (creator == a.actor || role == sourcesteams.Member)) ||
		(a.role == sourcesteams.Member && creator == a.actor && a.allowCreate)
	switch status {
	case service.StatusActive, "inactive", service.StatusAPIKeyQuotaExhausted:
		return allowed, allowed
	case managedPause:
		return allowed && creator != a.actor, allowed
	default:
		return false, allowed
	}
}

// Role checks and reads share one snapshot. Mutations serialize with membership,
// settings and wallet changes before enforcing the key cap or creator rights.
func (h *SourcesTeamsHandler) teamKeyTransaction(c *gin.Context, admin, write bool, fn func(context.Context, *sql.Tx, teamKeyAccess) (any, error)) {
	c.Header("Cache-Control", "no-store")
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	role, _ := middleware.GetUserRoleFromContext(c)
	if !ok || subject.UserID <= 0 || (admin && role != service.RoleAdmin) || (!admin && h.SimpleMode()) {
		response.Forbidden(c, "无权访问团队")
		return
	}
	team, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || team <= 0 {
		response.BadRequest(c, "团队编号无效")
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 12*time.Second)
	defer cancel()
	data, _, err := sourcesteams.Run(ctx, h.DB, subject.UserID, team, admin, write, func(s *sourcesteams.Session) (any, error) {
		tx, wallet, memberRole := s.KeyAccess()
		if admin {
			memberRole = sourcesteams.Admin
		}
		a := teamKeyAccess{team: team, actor: subject.UserID, wallet: wallet, role: memberRole}
		if !admin {
			if err := tx.QueryRowContext(ctx, "SELECT allow_member_key_creation,max_api_keys FROM sources_teams WHERE id=$1", team).Scan(&a.allowCreate, &a.maxKeys); err != nil {
				return nil, err
			}
		}
		return fn(ctx, tx, a)
	})
	switch {
	case err == nil:
		if _, blocked := data.(teamRecoveryBlocked); blocked {
			response.Error(c, http.StatusConflict, "暂无可用结算凭证或未能完成扣费，已保留冻结")
			return
		}
		response.Success(c, data)
	case errors.Is(err, sql.ErrNoRows), errors.Is(err, sourcesteams.ErrForbidden):
		response.Forbidden(c, "团队、成员、密钥或分组不可用")
	case errors.Is(err, sourcesteams.ErrInvalid):
		response.BadRequest(c, "请检查名称、额度、日期和筛选条件")
	case errors.Is(err, errTeamGroupChanged):
		response.ErrorWithDetails(c, http.StatusConflict, "分组选择已失效，请刷新后重新选择", "TEAM_GROUP_CHANGED", nil)
	case errors.Is(err, errTeamKeyConflict):
		response.Error(c, http.StatusConflict, "密钥数量已达上限或额度与在途请求冲突")
	case errors.Is(err, sourcesteams.ErrBusy):
		response.Error(c, http.StatusConflict, "没有足够的结算凭证，已保留冻结待核验")
	default:
		response.InternalError(c, "团队操作未完成")
	}
}

var errTeamKeyConflict = errors.New("team key limit or pending charge")
var errTeamGroupChanged = errors.New("team group selection changed")

// A selection identifies the displayed binding, not the row's edit time.
// Quote strings unambiguously and normalize the database decimal without a
// float conversion. Sorting and recommendation edits do not change a choice.
func teamGroupVersion(team, group int64, name, platform string, rate decimal.Decimal) string {
	selection := fmt.Sprintf("v1:%d:%d:%q:%q:%s", team, group, name, platform, rate.String())
	return fmt.Sprintf("%x", sha256.Sum256([]byte(selection)))
}

func (h *SourcesTeamsHandler) AvailableGroups(c *gin.Context) {
	h.teamKeyTransaction(c, false, false, func(ctx context.Context, tx *sql.Tx, a teamKeyAccess) (_ any, retErr error) {
		if a.memberFilter() != 0 && !a.allowCreate {
			return nil, sourcesteams.ErrForbidden
		}
		rows, err := tx.QueryContext(ctx, "SELECT g.id,g.name,g.platform,g.rate_multiplier "+sourcesteamkeys.GroupScope+" ORDER BY g.sort_order,g.id", a.team, a.actor)
		if err != nil {
			return nil, err
		}
		defer dbcleanup.Close(rows, &retErr)
		items := make([]gin.H, 0)
		for rows.Next() {
			var id int64
			var name, platform string
			var rate decimal.Decimal
			if err := rows.Scan(&id, &name, &platform, &rate); err != nil {
				return nil, err
			}
			if _, dedicated := service.HubGroup(id); dedicated {
				continue
			}
			items = append(items, gin.H{
				"id": id, "name": name, "platform": platform, "rate_multiplier": json.Number(rate.String()),
				"group_version": teamGroupVersion(a.team, id, name, platform, rate),
			})
		}
		return items, rows.Err()
	})
}

type teamKeyItem struct {
	ID        int64     `json:"id"`
	Name      string    `json:"name"`
	UserID    int64     `json:"user_id"`
	Username  string    `json:"username"`
	GroupID   int64     `json:"group_id"`
	Status    string    `json:"status"`
	Quota     float64   `json:"quota"`
	Used      float64   `json:"quota_used"`
	CreatedAt time.Time `json:"created_at"`
	Key       string    `json:"key,omitempty"`
	Prefix    string    `json:"key_prefix"`
	CanEdit   bool      `json:"can_edit"`
	CanDelete bool      `json:"can_delete"`
	CanRotate bool      `json:"can_rotate"`
}

func teamKeyPage(c *gin.Context) (int, int) {
	page, size := response.ParsePagination(c)
	return page, min(100, size)
}

func teamPageData(items any, total int64, page, size int) response.PaginatedData {
	return response.PaginatedData{Items: items, Total: total, Page: page, PageSize: size, Pages: max(1, int((total+int64(size)-1)/int64(size)))}
}

const teamKeysFrom = ` FROM sources_team_keys k JOIN api_keys a ON a.id=k.api_key_id
 JOIN users u ON u.id=k.user_id
 JOIN sources_team_members m ON m.user_id=k.user_id AND m.team_id=k.team_id
 WHERE k.team_id=$1 AND a.user_id=$2 AND a.deleted_at IS NULL AND ($3::bigint=0 OR k.user_id=$3)`

const keyCreator = `m.role,m.status='active' AND u.status='active' AND u.deleted_at IS NULL`

func (h *SourcesTeamsHandler) ListKeys(c *gin.Context) {
	h.teamKeyTransaction(c, false, false, func(ctx context.Context, tx *sql.Tx, a teamKeyAccess) (_ any, retErr error) {
		page, size := teamKeyPage(c)
		var total int64
		if err := tx.QueryRowContext(ctx, "SELECT count(*)"+teamKeysFrom, a.team, a.wallet, a.memberFilter()).Scan(&total); err != nil {
			return nil, err
		}
		rows, err := tx.QueryContext(ctx, `SELECT a.id,a.name,k.user_id,coalesce(u.username,''),coalesce(a.group_id,0),a.status,a.quota,a.quota_used,a.created_at,split_part(a.key,':',3),`+keyCreator+teamKeysFrom+" ORDER BY a.id DESC LIMIT $4 OFFSET $5", a.team, a.wallet, a.memberFilter(), size, (page-1)*size)
		if err != nil {
			return nil, err
		}
		defer dbcleanup.Close(rows, &retErr)
		items := make([]teamKeyItem, 0, size)
		for rows.Next() {
			var item teamKeyItem
			var role string
			var active bool
			if err = rows.Scan(&item.ID, &item.Name, &item.UserID, &item.Username, &item.GroupID, &item.Status, &item.Quota, &item.Used, &item.CreatedAt, &item.Prefix, &role, &active); err != nil {
				return nil, err
			}
			item.CanEdit, item.CanDelete = a.permissions(item.UserID, role, item.Status, active)
			item.CanRotate = item.CanEdit && item.UserID == a.actor
			if item.Status == managedPause {
				item.Status = "inactive"
			}
			items = append(items, item)
		}
		return teamPageData(items, total, page, size), rows.Err()
	})
}

type teamKeyInput struct {
	Name    *string  `json:"name"`
	GroupID int64    `json:"group_id"`
	Quota   *float64 `json:"quota"`
	Status  *string  `json:"status"`
}

func (p *teamKeyInput) decode(c *gin.Context, create bool) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(c.Writer, c.Request.Body, 16<<10))
	decoder.DisallowUnknownFields()
	if decoder.Decode(p) != nil || decoder.Decode(new(any)) != io.EOF {
		return false
	}
	if create && (p.Name == nil || p.GroupID <= 0 || p.Status != nil) {
		return false
	}
	if !create && (p.GroupID != 0 || (p.Name == nil && p.Status == nil && p.Quota == nil)) {
		return false
	}
	if p.Name != nil {
		*p.Name = strings.TrimSpace(*p.Name)
		if *p.Name == "" || utf8.RuneCountInString(*p.Name) > 100 || strings.ContainsAny(*p.Name, "\x00\r\n") {
			return false
		}
	}
	if p.Quota != nil {
		v := *p.Quota
		if v < 0 || v >= 1e12 || v != service.QuantizeUsageBillingAmount(v) {
			return false
		}
	}
	return p.Status == nil || *p.Status == "active" || *p.Status == "inactive"
}

// Run already holds the team row. Pin just the selected group, then the
// principals and their required grants in user ID order through both inserts.
// A fresh statement after each lock wait sees revocations committed meanwhile.
func (a teamKeyAccess) checkSelection(ctx context.Context, tx *sql.Tx, group int64, versions []string) (retErr error) {
	var name, platform string
	var rate decimal.Decimal
	if err := tx.QueryRowContext(ctx, `SELECT name,platform,rate_multiplier FROM groups
 WHERE id=$1 AND deleted_at IS NULL FOR SHARE`, group).Scan(&name, &platform, &rate); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT id,restrict_public_groups FROM users
 WHERE id IN ($1,(SELECT owner_user_id FROM sources_teams WHERE id=$2)) ORDER BY id FOR SHARE`, a.actor, a.team)
	if err != nil {
		return err
	}
	defer dbcleanup.Close(rows, &retErr)
	var restricted []int64
	for rows.Next() {
		var id int64
		var required bool
		if err := rows.Scan(&id, &required); err != nil {
			return err
		}
		if required {
			restricted = append(restricted, id)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range restricted {
		var granted int
		if err := tx.QueryRowContext(ctx, `SELECT 1 FROM user_allowed_groups
 WHERE user_id=$1 AND group_id=$2 FOR SHARE`, id, group).Scan(&granted); err != nil {
			return err
		}
	}
	// The same eligibility rule as discovery and dispatch remains authoritative.
	// Never reveal a version conflict when the binding itself is forbidden.
	if err := sourcesteamkeys.CheckGroup(ctx, tx, a.team, a.actor, group); err != nil {
		return err
	}
	if len(versions) != 1 || versions[0] != teamGroupVersion(a.team, group, name, platform, rate) {
		return errTeamGroupChanged
	}
	return nil
}

func (h *SourcesTeamsHandler) CreateKey(c *gin.Context) {
	var in teamKeyInput
	if !in.decode(c, true) {
		response.BadRequest(c, "密钥参数无效")
		return
	}
	h.teamKeyTransaction(c, false, true, func(ctx context.Context, tx *sql.Tx, a teamKeyAccess) (any, error) {
		if a.memberFilter() != 0 && !a.allowCreate {
			return nil, sourcesteams.ErrForbidden
		}
		if err := a.checkSelection(ctx, tx, in.GroupID, c.Request.Header.Values("X-Team-Group-Version")); err != nil {
			return nil, err
		}
		var count int
		if err := tx.QueryRowContext(ctx, "SELECT count(*)"+teamKeysFrom, a.team, a.wallet, 0).Scan(&count); err != nil {
			return nil, err
		}
		if a.maxKeys > 0 && count >= a.maxKeys {
			return nil, errTeamKeyConflict
		}
		plain, digest, prefix, err := service.NewTeamCredential()
		if err != nil {
			return nil, err
		}
		item := teamKeyItem{UserID: a.actor, Name: *in.Name, GroupID: in.GroupID, Key: plain, Prefix: prefix, Status: service.StatusActive, CanEdit: true, CanDelete: true, CanRotate: true}
		if in.Quota != nil {
			item.Quota = *in.Quota
		}
		err = tx.QueryRowContext(ctx, `INSERT INTO api_keys(user_id,name,key,group_id,quota,deepseek_tool_mode)
 VALUES ($1,$2,$3,$4,$5,'disabled') RETURNING id,created_at,(SELECT coalesce(username,'') FROM users WHERE id=$6)`,
			a.wallet, item.Name, digest, item.GroupID, item.Quota, a.actor).Scan(&item.ID, &item.CreatedAt, &item.Username)
		if err != nil {
			return nil, err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO sources_team_keys(api_key_id,team_id,user_id) VALUES($1,$2,$3)`, item.ID, a.team, a.actor)
		return item, err
	})
}

func (h *SourcesTeamsHandler) UpdateKey(c *gin.Context) { h.mutateTeamKey(c, "update") }
func (h *SourcesTeamsHandler) DeleteKey(c *gin.Context) { h.mutateTeamKey(c, "delete") }
func (h *SourcesTeamsHandler) RotateKey(c *gin.Context) { h.mutateTeamKey(c, "rotate") }

func (h *SourcesTeamsHandler) mutateTeamKey(c *gin.Context, action string) {
	id, err := strconv.ParseInt(c.Param("key_id"), 10, 64)
	var in teamKeyInput
	if err != nil || id <= 0 || (action == "update" && !in.decode(c, false)) {
		response.BadRequest(c, "密钥参数无效")
		return
	}
	h.teamKeyTransaction(c, false, true, func(ctx context.Context, tx *sql.Tx, a teamKeyAccess) (any, error) {
		var creator int64
		var status, creatorRole string
		var quota, used decimal.Decimal
		var active bool
		err := tx.QueryRowContext(ctx, `SELECT k.user_id,a.status,a.quota,a.quota_used,`+keyCreator+teamKeysFrom+
			" AND a.id=$4 FOR UPDATE OF a", a.team, a.wallet, a.memberFilter(), id).Scan(&creator, &status, &quota, &used, &creatorRole, &active)
		if err != nil {
			return nil, err
		}
		canEdit, canDelete := a.permissions(creator, creatorRole, status, active)
		if (action == "delete" && !canDelete) || (action != "delete" && !canEdit) {
			return nil, sourcesteams.ErrForbidden
		}
		if action == "rotate" {
			if creator != a.actor {
				return nil, sourcesteams.ErrForbidden
			}
			plain, digest, prefix, err := service.NewTeamCredential()
			if err != nil {
				return nil, err
			}
			_, err = tx.ExecContext(ctx, "UPDATE api_keys SET key=$2,updated_at=now() WHERE id=$1", id, digest)
			return gin.H{"id": id, "key": plain, "key_prefix": prefix}, err
		}
		if action == "delete" {
			_, err = tx.ExecContext(ctx, `UPDATE api_keys SET status='disabled',deleted_at=now(),updated_at=now() WHERE id=$1`, id)
			return gin.H{"id": id}, err
		}
		if in.Quota != nil {
			next := decimal.NewFromFloat(*in.Quota)
			if a.memberFilter() != 0 && quota.IsPositive() && (next.IsZero() || next.GreaterThan(quota)) {
				return nil, sourcesteams.ErrForbidden
			}
			var held decimal.Decimal
			if err = tx.QueryRowContext(ctx, "SELECT coalesce(sum(amount),0) FROM sources_team_holds WHERE team_id=$1 AND api_key_id=$2 AND state='held'", a.team, id).Scan(&held); err != nil {
				return nil, err
			}
			if next.IsPositive() && next.LessThan(used.Add(held)) {
				return nil, errTeamKeyConflict
			}
			quota = next
		}
		if in.Status != nil {
			status = *in.Status
			if status == "inactive" && creator != a.actor {
				status = managedPause
			}
		}
		if status == "active" && quota.IsPositive() && !used.LessThan(quota) {
			return nil, errTeamKeyConflict
		}
		_, err = tx.ExecContext(ctx, `UPDATE api_keys SET name=coalesce($2,name),quota=$3,status=$4,updated_at=now() WHERE id=$1`, id, in.Name, quota, status)
		return gin.H{"id": id}, err
	})
}
