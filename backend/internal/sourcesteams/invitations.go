package sourcesteams

import (
	"crypto/sha256"
	"database/sql"
	"errors"
	"strings"
)

type InviteInput struct {
	Type  string `json:"invite_type"`
	Email string `json:"invitee_email"`
	Role  string `json:"role"`
	Uses  *int   `json:"max_uses"`
	Hours *int   `json:"expires_in_hours"`
}

const inviteSQL = `SELECT i.id,i.team_id,t.name team_name,u.username inviter_name,i.invite_type,
 target.email invitee_email,i.role,i.max_uses,i.used_count,i.expires_at,i.created_at,
 CASE WHEN i.status='pending' AND i.expires_at<=clock_timestamp() THEN 'expired' ELSE i.status END status
 FROM sources_team_invitations i JOIN sources_teams t ON t.id=i.team_id
 JOIN users u ON u.id=i.inviter_user_id LEFT JOIN users target ON target.id=i.invitee_user_id `

func (s *Session) Invitations() (any, error) {
	if !s.manager() {
		return nil, ErrForbidden
	}
	return s.list(inviteSQL+`WHERE i.team_id=$1 ORDER BY (i.status='pending' AND i.expires_at>now()) DESC,i.id DESC LIMIT 200`, s.team)
}

func (s *Session) Inbox() (any, error) {
	if !s.Settings.Enabled {
		return []any{}, nil
	}
	return s.list(inviteSQL+`WHERE i.invitee_user_id=$1 AND i.status='pending' AND i.expires_at>now()
 AND t.status='active' AND t.deleted_at IS NULL AND u.status='active' AND u.deleted_at IS NULL ORDER BY i.id DESC`, s.user)
}

func (s *Session) Invite(in InviteInput) (any, error) {
	if in.Role == "" {
		in.Role = Member
	}
	if !s.manager() || in.Role == Admin && s.role != Owner {
		return nil, ErrForbidden
	}
	if in.Role != Admin && in.Role != Member {
		return nil, ErrInvalid
	}
	uses, hours := 1, 168
	if in.Hours != nil {
		hours = *in.Hours
	}
	if in.Uses != nil {
		uses = *in.Uses
	}
	if uses < 1 || uses > 1000 || hours < 1 || hours > 720 {
		return nil, ErrInvalid
	}
	var target *int64
	switch in.Type {
	case "direct":
		uses = 1
		if strings.TrimSpace(in.Email) == "" || !validText(in.Email, 255) {
			return nil, ErrInvalid
		}
		var uid int64
		err := s.tx.QueryRowContext(s.ctx, `SELECT id FROM users u WHERE lower(email)=lower($1) AND status='active'
 AND (SELECT count(*) FROM users WHERE lower(email)=lower($1) AND deleted_at IS NULL)=1
 AND deleted_at IS NULL AND role<>'team_wallet' AND NOT EXISTS (
 SELECT 1 FROM sources_team_members m WHERE m.team_id=$2 AND m.user_id=u.id AND m.status<>'removed')
 AND NOT EXISTS(SELECT 1 FROM sources_team_invitations WHERE team_id=$2 AND invitee_user_id=u.id
 AND status='pending' AND expires_at>now())`, strings.TrimSpace(in.Email), s.team).Scan(&uid)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrInvite
		}
		if err != nil {
			return nil, err
		}
		target = &uid
	case "link":
		if in.Email != "" {
			return nil, ErrInvalid
		}
	default:
		return nil, ErrInvalid
	}
	var pending int
	if err := s.tx.QueryRowContext(s.ctx, `SELECT count(*) FROM sources_team_invitations
 WHERE team_id=$1 AND status='pending' AND expires_at>now()`, s.team).Scan(&pending); err != nil {
		return nil, err
	}
	if pending >= 50 {
		return nil, ErrLimit
	}
	token, err := randomID()
	if err != nil {
		return nil, err
	}
	hash := sha256.Sum256([]byte(token))
	var id int64
	err = s.tx.QueryRowContext(s.ctx, `INSERT INTO sources_team_invitations
 (team_id,inviter_user_id,invite_type,invitee_user_id,role,token_hash,max_uses,expires_at,created_at)
 VALUES ($1,$2,$3,$4,$5,$6,$7,clock_timestamp()+$8::int*interval '1 hour',clock_timestamp()) RETURNING id`,
		s.team, s.user, in.Type, target, in.Role, hash[:], uses, hours).Scan(&id)
	if err != nil {
		return nil, err
	}
	record, err := s.one(`SELECT row_to_json(r) FROM (`+inviteSQL+`WHERE i.id=$1) r`, id)
	return map[string]any{"invitation": record, "token": token}, err
}

func (s *Session) Revoke(id int64) (any, error) {
	if !s.manager() {
		return nil, ErrForbidden
	}
	result, err := s.tx.ExecContext(s.ctx, `UPDATE sources_team_invitations SET status='revoked'
 WHERE team_id=$1 AND id=$2 AND status='pending' AND ($3 OR role='member')`, s.team, id, s.role == Owner)
	if err != nil {
		return nil, err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return nil, ErrInvite
	}
	return true, nil
}

// The ID route is restricted to the invited account. A link always needs its
// secret, including for a preview. Lock the team before re-reading the invitation.
func (s *Session) Respond(id int64, token, action string) (any, error) {
	if !s.Settings.Enabled {
		return nil, ErrForbidden
	}
	var team int64
	var err error
	if id == 0 {
		if len(token) != 43 {
			return nil, ErrInvite
		}
		hash := sha256.Sum256([]byte(token))
		err = s.tx.QueryRowContext(s.ctx, `SELECT team_id,id FROM sources_team_invitations WHERE token_hash=$1`, hash[:]).Scan(&team, &id)
	} else {
		err = s.tx.QueryRowContext(s.ctx, `SELECT team_id FROM sources_team_invitations WHERE id=$1 AND invitee_user_id=$2`, id, s.user).Scan(&team)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrInvite
	}
	if err != nil {
		return nil, err
	}
	lock := ""
	if action != "preview" {
		lock = " FOR UPDATE"
	}
	var limit int
	err = s.tx.QueryRowContext(s.ctx, `SELECT max_members FROM sources_teams WHERE id=$1
 AND status='active' AND deleted_at IS NULL`+lock, team).Scan(&limit)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrInvite
	}
	if err != nil {
		return nil, err
	}
	var role string
	err = s.tx.QueryRowContext(s.ctx, `SELECT i.role FROM sources_team_invitations i
 JOIN sources_team_members m ON m.team_id=i.team_id AND m.user_id=i.inviter_user_id
 JOIN users u ON u.id=m.user_id
 WHERE i.id=$1 AND i.team_id=$2 AND i.status='pending' AND i.used_count<i.max_uses
 AND i.expires_at>clock_timestamp() AND (i.invitee_user_id IS NULL OR i.invitee_user_id=$3)
 AND u.deleted_at IS NULL AND u.status='active' AND m.status='active'
 AND (m.role='owner' OR (m.role='admin' AND i.role='member'))
 AND NOT EXISTS(SELECT 1 FROM sources_team_acceptances WHERE invitation_id=$1 AND user_id=$3)
 AND NOT EXISTS(SELECT 1 FROM sources_team_members prev WHERE prev.user_id=$3 AND prev.team_id=$2
 AND (prev.status<>'removed' OR prev.removed_at>=i.created_at))`, id, team, s.user).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrInvite
	}
	if err != nil {
		return nil, err
	}
	result := map[string]int64{"team_id": team}
	switch action {
	case "preview":
		return s.one(`SELECT row_to_json(r) FROM (`+inviteSQL+`WHERE i.id=$1) r`, id)
	case "decline":
		return result, s.exec(`UPDATE sources_team_invitations SET status='declined' WHERE id=$1 AND invitee_user_id=$2`, id, s.user)
	case "accept":
	default:
		return nil, ErrInvalid
	}
	var count int
	err = s.tx.QueryRowContext(s.ctx, `SELECT count(*) FROM sources_team_members WHERE team_id=$1 AND status<>'removed'`, team).Scan(&count)
	if err != nil {
		return nil, err
	}
	if count >= limit {
		return nil, ErrLimit
	}
	s.team = team
	if err = s.noHolds(s.user); err != nil {
		return nil, err
	}
	if err = s.exec(`INSERT INTO sources_team_acceptances(invitation_id,user_id) VALUES ($1,$2)`, id, s.user); err != nil {
		return nil, err
	}
	if err = s.exec(`INSERT INTO sources_team_members(team_id,user_id,role,joined_at,quota_reset_at) VALUES ($1,$2,$3,clock_timestamp(),clock_timestamp())
 ON CONFLICT(team_id,user_id) DO UPDATE SET status='active',role=excluded.role,joined_at=excluded.joined_at,removed_at=NULL`, team, s.user, role); err != nil {
		return nil, err
	}
	if err = s.exec(`UPDATE sources_team_invitations SET used_count=used_count+1,
 status=CASE WHEN used_count+1=max_uses THEN 'accepted' ELSE 'pending' END WHERE id=$1`, id); err != nil {
		return nil, err
	}
	return result, s.exec(`UPDATE sources_team_invitations SET status='revoked' WHERE team_id=$1
 AND invitee_user_id=$2 AND status='pending'`, team, s.user)
}
