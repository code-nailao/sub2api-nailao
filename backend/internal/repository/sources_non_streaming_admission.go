package repository

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

// The original Ent reads also decoded JSON from the selected account and
// its groups. Preserve that validation even when only the mode flag is needed.
// Read a shared group once, including when the account has just been deleted.
const currentNonStreamingAdmissionSQL = `
SELECT a.platform, a.type, a.extra, a.credentials, (
    SELECT json_agg(policy) FROM (
        SELECT id, disable_non_streaming, i18n, video_model_prices, deepseek_tools,
               model_pricing, model_routing, supported_model_scopes,
               messages_dispatch_model_config, model_allowlist,
               codex_models_manifest_config, reasoning_effort_mappings
        FROM groups
        WHERE deleted_at IS NULL AND id IN (
            SELECT $1::bigint UNION ALL SELECT $2::bigint UNION ALL
            SELECT group_id FROM account_groups WHERE account_id = $3
        )
    ) policy
)
FROM (VALUES (1)) AS request(dummy)
LEFT JOIN accounts AS a ON a.id = $3 AND a.deleted_at IS NULL`

// CheckCurrentNonStreamingAdmission uses the combined query when both
// repositories read the same main database. Return false to retain the
// ordered repository checks for custom, scoped or malformed records.
func (r *accountRepository) CheckCurrentNonStreamingAdmission(ctx context.Context, groups service.GroupRepository, selected *service.Account, authenticatedID, effectiveID int64) (bool, error) {
	groupRepo, ok := groups.(*groupRepository)
	if !ok || groupRepo == nil || r.client == nil || r.client != groupRepo.client || r.sql == nil || dbent.TxFromContext(ctx) != nil {
		return false, nil
	}
	if effectiveID == authenticatedID {
		effectiveID = 0
	}
	var accountID any
	if selected != nil {
		if r.scopedOpenAIRefreshReader(ctx, selected.ID) != r {
			return false, nil
		}
		accountID = selected.ID
	} else if authenticatedID <= 0 && effectiveID <= 0 {
		return true, service.ErrNoAvailableAccounts
	}

	var platform, accountType sql.NullString
	var extra, credentials, policies []byte
	if err := scanSingleRow(ctx, r.sql, currentNonStreamingAdmissionSQL,
		[]any{authenticatedID, effectiveID, accountID},
		&platform, &accountType, &extra, &credentials, &policies); err != nil {
		return true, fmt.Errorf("non-streaming admission lookup: %w", err)
	}
	var rows []dbent.Group
	if len(policies) > 0 && json.Unmarshal(policies, &rows) != nil {
		// Only the ordered lookup can tell whether a group veto preceded
		// the malformed field in another group.
		return false, nil
	}
	for _, id := range [...]int64{authenticatedID, effectiveID} {
		if id <= 0 {
			continue
		}
		found := false
		for i := range rows {
			if rows[i].ID == id {
				if rows[i].DisableNonStreaming {
					return true, service.ErrNonStreamingGroupUnsupported
				}
				found = true
				break
			}
		}
		if !found {
			return true, fmt.Errorf("non-streaming group capability lookup: %w", service.ErrGroupNotFound)
		}
	}
	var latest service.Account
	if (len(extra) > 0 && json.Unmarshal(extra, &latest.Extra) != nil) ||
		(len(credentials) > 0 && json.Unmarshal(credentials, &latest.Credentials) != nil) {
		return false, nil
	}
	if selected == nil || !platform.Valid || !accountType.Valid || platform.String != selected.Platform || accountType.String != selected.Type {
		return true, service.ErrNoAvailableAccounts
	}
	if !latest.SupportsNonStreaming() {
		return true, service.ErrNonStreamingAccountUnsupported
	}
	return true, nil
}
