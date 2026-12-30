// Package sourcesteamkeys shares the binding rules between key creation,
// gateway authentication and the last check before sending a paid request.
package sourcesteamkeys

import (
	"context"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/sourcesteams"
)

// GroupScope is shared by the list, creation and both gateway authorization checks.
const GroupScope = ` FROM groups g JOIN sources_teams t ON t.id=$1
 JOIN users owner ON owner.id=t.owner_user_id JOIN users member ON member.id=$2
 WHERE g.deleted_at IS NULL AND g.status='active'
 AND g.subscription_type='standard' AND NOT g.is_exclusive AND g.platform<>'composite'
 AND g.fallback_group_id IS NULL AND g.fallback_group_id_on_invalid_request IS NULL
 AND NOT g.upstream_rejection_billing_enabled AND NOT g.request_speed_selection_enabled
 AND member.status='active' AND member.deleted_at IS NULL AND owner.status='active' AND owner.deleted_at IS NULL
 AND (NOT member.restrict_public_groups OR EXISTS (SELECT 1 FROM user_allowed_groups WHERE user_id=member.id AND group_id=g.id))
 AND (NOT owner.restrict_public_groups OR EXISTS (SELECT 1 FROM user_allowed_groups WHERE user_id=owner.id AND group_id=g.id))`

func CheckGroup(ctx context.Context, q sourcesteams.Queryer, teamID, memberID, groupID int64) error {
	if _, dedicated := service.HubGroup(groupID); dedicated {
		return sourcesteams.ErrForbidden
	}
	var ok bool
	err := q.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1"+GroupScope+" AND g.id=$3)", teamID, memberID, groupID).Scan(&ok)
	if err != nil {
		return err
	}
	if !ok {
		return sourcesteams.ErrForbidden
	}
	return nil
}
