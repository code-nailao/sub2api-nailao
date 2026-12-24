package sourcesteams

import "github.com/shopspring/decimal"

type MemberInput struct {
	Role   *string          `json:"role"`
	Status *string          `json:"status"`
	Quota  *decimal.Decimal `json:"quota_limit"`
	Period *string          `json:"quota_period"`
}

func (s *Session) noHolds(user int64) error {
	var busy bool
	err := s.tx.QueryRowContext(s.ctx, `SELECT EXISTS(SELECT 1 FROM sources_team_holds
 WHERE team_id=$1 AND state='held' AND ($2::bigint=0 OR user_id=$2))`, s.team, user).Scan(&busy)
	if err != nil {
		return err
	}
	if busy {
		return ErrBusy
	}
	return nil
}

func (s *Session) revokeInvites(user int64) error {
	return s.exec(`UPDATE sources_team_invitations SET status='revoked'
 WHERE team_id=$1 AND status='pending' AND ($2::bigint=0 OR inviter_user_id=$2 OR invitee_user_id=$2)`, s.team, user)
}

func (s *Session) revoke(user int64) error {
	if err := s.revokeInvites(user); err != nil {
		return err
	}
	s.ChangedUsers = append(s.ChangedUsers, s.wallet)
	return s.exec(`UPDATE api_keys a SET status='disabled',updated_at=now()
 FROM sources_team_keys k WHERE k.api_key_id=a.id AND k.team_id=$1
 AND ($2::bigint=0 OR k.user_id=$2) AND a.deleted_at IS NULL`, s.team, user)
}

// Never let administrators mutate another administrator or promote themselves.
// Suspension disables the old keys permanently. Rejoining retains consumed quota.
func (s *Session) MemberAction(user int64, op string, in MemberInput) (any, error) {
	return s.memberAction(user, op, in, nil)
}

func (s *Session) EditMember(user int64, in MemberInput, verify HoldCost) (any, error) {
	return s.memberAction(user, "edit", in, verify)
}

func (s *Session) memberAction(user int64, op string, in MemberInput, verify HoldCost) (any, error) {
	if user == s.owner || user <= 0 {
		return nil, ErrForbidden
	}
	var role string
	err := s.tx.QueryRowContext(s.ctx, `SELECT role FROM sources_team_members
 WHERE team_id=$1 AND user_id=$2 AND status<>'removed' FOR UPDATE`, s.team, user).Scan(&role)
	if err != nil {
		return nil, err
	}
	if op == "leave" {
		if user != s.user || s.siteAdmin {
			return nil, ErrForbidden
		}
	} else if !s.siteAdmin && (user == s.user || !s.manager() || s.role == Admin && (role != Member || in.Role != nil && *in.Role != Member)) {
		return nil, ErrForbidden
	}
	switch op {
	case "remove", "leave":
		if err = s.revoke(user); err != nil {
			return nil, err
		}
		return true, s.exec(`UPDATE sources_team_members SET status='removed',removed_at=clock_timestamp() WHERE team_id=$1 AND user_id=$2`, s.team, user)
	case "reset":
		if err = s.noHolds(user); err != nil {
			return nil, err
		}
		return true, s.exec(`UPDATE sources_team_members SET quota_reset_at=clock_timestamp() WHERE team_id=$1 AND user_id=$2`, s.team, user)
	case "edit":
		if in.Role != nil && *in.Role != Member && *in.Role != Admin || in.Status != nil && *in.Status != "active" && *in.Status != "suspended" || in.Quota != nil && !validAmount(*in.Quota) {
			return nil, ErrInvalid
		}
		if in.Period != nil {
			switch *in.Period {
			case "daily", "weekly", "monthly", "none":
			default:
				return nil, ErrInvalid
			}
		}
		if in.Quota != nil || in.Period != nil {
			if err = s.noHolds(user); err != nil {
				if err != ErrBusy {
					return nil, err
				}
				if err = s.allowCapIncrease(user, role, in, verify); err != nil {
					return nil, err
				}
			}
		}
		if in.Status != nil && *in.Status == "suspended" {
			if err = s.revoke(user); err != nil {
				return nil, err
			}
		} else if in.Role != nil && *in.Role != role {
			if err = s.revokeInvites(user); err != nil {
				return nil, err
			}
		}
		return true, s.exec(`UPDATE sources_team_members SET role=coalesce($3,role),status=coalesce($4,status),
 quota_limit=coalesce($5,quota_limit),quota_period=coalesce($6,quota_period)
 WHERE team_id=$1 AND user_id=$2`, s.team, user, in.Role, in.Status, in.Quota, in.Period)
	}
	return nil, ErrInvalid
}

func (s *Session) Leave() (any, error) { return s.MemberAction(s.user, "leave", MemberInput{}) }

type Ownership struct {
	Target   int64  `json:"target_user_id"`
	Password string `json:"password"`
}

func (s *Session) Transfer(in Ownership) (any, error) {
	if s.role != Owner || in.Target <= 0 || in.Target == s.owner {
		return nil, ErrForbidden
	}
	if err := s.verify(in.Password); err != nil {
		return nil, err
	}
	balance, _, err := s.unfrozen()
	if err != nil {
		return nil, err
	}
	if !balance.IsZero() {
		return nil, ErrConflict
	}
	if err = s.checkOwned(in.Target); err != nil {
		return nil, err
	}
	var ok bool
	err = s.tx.QueryRowContext(s.ctx, `SELECT status='active' FROM sources_team_members
 WHERE team_id=$1 AND user_id=$2 FOR UPDATE`, s.team, in.Target).Scan(&ok)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrForbidden
	}
	if err = s.revokeInvites(0); err != nil {
		return nil, err
	}
	if err = s.exec(`UPDATE sources_team_members SET role='admin' WHERE team_id=$1 AND user_id=$2`, s.team, s.owner); err != nil {
		return nil, err
	}
	if err = s.exec(`UPDATE sources_team_members SET role='owner',quota_limit=0,quota_period='none' WHERE team_id=$1 AND user_id=$2`, s.team, in.Target); err != nil {
		return nil, err
	}
	return true, s.exec(`UPDATE sources_teams SET owner_user_id=$2 WHERE id=$1`, s.team, in.Target)
}

func (s *Session) Dissolve(password string) (any, error) {
	if !s.siteAdmin {
		if s.role != Owner {
			return nil, ErrForbidden
		}
		if err := s.verify(password); err != nil {
			return nil, err
		}
	}
	balance, restricted, err := s.unfrozen()
	if err != nil {
		return nil, err
	}
	if err = s.returnContributions(balance, restricted); err != nil {
		return nil, err
	}
	if err = s.revoke(0); err != nil {
		return nil, err
	}
	if err = s.exec(`UPDATE sources_team_members SET status='removed',removed_at=clock_timestamp() WHERE team_id=$1`, s.team); err != nil {
		return nil, err
	}
	return true, s.exec(`UPDATE sources_teams SET deleted_at=now(),status='disabled' WHERE id=$1`, s.team)
}
