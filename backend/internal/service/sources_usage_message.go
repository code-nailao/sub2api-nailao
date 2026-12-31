package service

import (
	"context"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/Wei-Shaw/sub2api/internal/pkg/usagestats"
)

func (in *OpenAIRecordUsageInput) attachUsageMessage(row *UsageLog) {
	key, result := in.APIKey, in.Result
	if in.Message == nil || key == nil || key.IsTeamKey() || key.User == nil || key.User.Role == "team_wallet" ||
		key.UserID != row.UserID ||
		key.User.ID != row.UserID || key.ID != row.APIKeyID || strings.TrimSpace(key.Key) == "" ||
		result == nil || result.OpenAIWSMode || result.ClientDisconnect || result.UpstreamRejection != nil ||
		in.CyberBlocked || result.DeepSeekTools != nil || len(result.TurnUsages) > 1 {
		return
	}
	row.messageIDDigest = in.Message.Digest(row.UserID, row.APIKeyID, row.AccountID, row.RequestID, result.ResponseID)
}

// MessageIDDigest is used only by the usage INSERT. No public field accepts
// an ID or digest from a caller or a serialized task.
func (row *UsageLog) MessageIDDigest() *string {
	if row.messageIDDigest == "" {
		return nil
	}
	return new(row.messageIDDigest)
}

// ListWithRequestAliases resolves the authorized usage matches first for a
// typed message. Only a verified digest (on any page) can skip diagnostics.
// A coincident billing or upstream ID alone never establishes a message.
func (s *UsageService) ListWithRequestAliases(ctx context.Context, params pagination.PaginationParams, f *usagestats.UsageLogFilters, resolve usagestats.RequestAliasResolver) ([]UsageLog, *pagination.PaginationResult, error) {
	if f.MessageDigest(ctx) == "" {
		if err := f.ResolveRequestAliases(ctx, resolve); err != nil {
			return nil, nil, err
		}
		return s.ListWithFilters(ctx, params, *f)
	}

	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	f.RequestMatch = &usagestats.RequestMatchState{}
	coverage := usagestats.MessageUsageOnly
	defer func() { f.RequestMatch.SetMessageCoverage(coverage) }()
	f.RequestAliases = make(usagestats.RequestAliases)
	rows, page, err := s.ListWithFilters(ctx, params, *f)
	if err != nil || len(f.RequestAliases) > 0 || f.RequestMatch.Incomplete || resolve == nil {
		return rows, page, err
	}
	// Reuse the first read when diagnostics supplies no additional candidates.
	// A failed fallback still marks direct billing/upstream hits incomplete.
	revision := f.RequestMatch.Revision
	if err := f.ResolveRequestAliases(ctx, resolve); err != nil {
		return nil, nil, err
	}
	if f.RequestMatch.Incomplete {
		return rows, page, nil
	}
	coverage = usagestats.MessageRecentDiagnostics
	if len(f.RequestAliases) == 0 {
		f.RequestMatch.Revision = revision
		return rows, page, nil
	}
	return s.ListWithFilters(ctx, params, *f)
}
