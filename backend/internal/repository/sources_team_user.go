package repository

import (
	"context"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	app "github.com/Wei-Shaw/sub2api/internal/pkg/errors"

	"github.com/Wei-Shaw/sub2api/internal/pkg/dbcleanup"
)

// The invoice guard has already locked the user in this transaction.
// Team creation and ownership changes take the same lock before assignment.
func guardTeamAccountDeletion(ctx context.Context, client *dbent.Client, id int64) (retErr error) {
	if client.Driver().Dialect() != dialect.Postgres {
		return nil
	}
	rows, err := client.QueryContext(ctx, `SELECT EXISTS(SELECT 1 FROM sources_teams
 WHERE deleted_at IS NULL AND (owner_user_id=$1 OR wallet_user_id=$1
 OR (non_owner_balance>0 AND EXISTS (SELECT 1 FROM sources_team_ledger d
 WHERE d.team_id=sources_teams.id AND d.actor_user_id=$1 AND d.action='deposit'
 AND (SELECT coalesce(sum(l.amount),0) FROM sources_team_ledger l
 WHERE l.team_id=d.team_id AND l.action='deposit' AND l.actor_user_id<>sources_teams.owner_user_id AND l.id>d.id)<non_owner_balance))))`, id)
	if err != nil {
		return err
	}
	defer dbcleanup.Close(rows, &retErr)
	owned, err := entsql.ScanBool(rows)
	if err != nil {
		return err
	}
	if owned {
		return app.Conflict("USER_TEAM_CONFLICT", "请先转让或解散团队")
	}
	return nil
}
