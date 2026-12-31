package usagestats

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	apperrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics/timing"
)

// RequestAliases holds verified usage row IDs and their evidence, never
// the original alias or the contents of the observation.
type RequestAliases map[int64]string

type RequestAliasResolver func(context.Context, UsageLogFilters) (RequestAliases, error)

var ErrRequestTooBroad = apperrors.BadRequest("USAGE_REQUEST_TOO_BROAD", "Too many matches. Narrow the request ID or date range.")

// RequestMatchState accompanies one lookup through paging. Never send
// candidate IDs or a diagnostic exception to the client.
type RequestMatchState struct {
	Incomplete bool   `json:"request_match_incomplete,omitempty"`
	Revision   string `json:"request_match_revision,omitempty"`
	// The legacy diagnostic window cannot certify all historical messages.
	Coverage string `json:"request_match_coverage,omitempty"`
}

const (
	MessageUsageOnly         = "usage"
	MessageRecentDiagnostics = "usage_and_recent_diagnostics"
)

// Bind the export to the final search scope even when the initial direct
// read was reused after an empty diagnostic lookup.
func (s *RequestMatchState) SetMessageCoverage(coverage string) {
	s.Coverage = coverage
	if s.Revision != "" && !s.Incomplete {
		sum := sha256.Sum256([]byte(coverage + "\x00" + s.Revision))
		s.Revision = hex.EncodeToString(sum[:])
	}
}

// Only authorized exact searches can use the typed digest. A raw billing
// filter, prefix or restricted administrator never opens this scope.
func (f UsageLogFilters) MessageDigest(ctx context.Context) string {
	if f.RequestPrefix != "" || adminaccess.RestrictedFromContext(ctx) != nil {
		return ""
	}
	if f.PersonalRequestID != "" {
		if f.UserID <= 0 || f.RequestLookup != "" {
			return ""
		}
		return timing.MessageIDDigest(f.PersonalRequestID)
	}
	return timing.MessageIDDigest(f.RequestLookup)
}

// Bind an export to the ordered, authorized match set independently of page
// size. Losing a diagnostic alias between pages invalidates the export.
func (f UsageLogFilters) SealRequestMatches(ids []int64) {
	if f.RequestMatch == nil || f.RequestMatch.Incomplete {
		return
	}
	h := sha256.New()
	enc := json.NewEncoder(h)
	if err := enc.Encode(f); err != nil {
		f.RequestMatch.Incomplete = true
		return
	}
	for _, id := range ids {
		_ = enc.Encode(id)
		_ = enc.Encode(f.RequestAliases[id])
	}
	f.RequestMatch.Revision = hex.EncodeToString(h.Sum(nil))
}

// Keep part of the caller's time budget for the primary usage table even
// when the diagnostic pool is saturated. A partial match is never unique.
func (f *UsageLogFilters) ResolveRequestAliases(ctx context.Context, resolve RequestAliasResolver) error {
	if f.PersonalRequestID == "" && f.RequestLookup == "" || adminaccess.RestrictedFromContext(ctx) != nil {
		return nil
	}
	f.RequestMatch = &RequestMatchState{}
	if resolve == nil {
		return nil
	}
	aliasCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	matches, err := resolve(aliasCtx, *f)
	if err != nil {
		if errors.Is(err, ErrRequestTooBroad) {
			return ErrRequestTooBroad
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		f.RequestAliases = nil
		f.RequestMatch.Incomplete = true
		return nil
	}
	f.RequestAliases = matches
	return nil
}

// Validate only lookup requests here. Do not change regular browsing or the
// legacy admin intersection of request_id, request_lookup and usage_log_id.
func ValidRequestScope(q url.Values) bool {
	if q.Has("upstream_request_id") || q.Has("client_request_id") || q.Has("gateway_request_id") ||
		q.Has("message_id") || q.Has("message_id_digest") || q.Has("response_id") || q.Has("attempt_id") ||
		q.Has("request_match") || q.Has("request_match_coverage") {
		return false
	}
	if !q.Has("request_id") && !q.Has("request_lookup") && !q.Has("usage_log_id") && !q.Has("request_prefix") {
		return true
	}
	for _, name := range []string{"user_id", "api_key_id", "account_id", "group_id"} {
		if values, ok := q[name]; ok {
			id, err := strconv.ParseUint(q.Get(name), 10, 63)
			if len(values) != 1 || err != nil || id == 0 {
				return false
			}
		}
	}
	for _, name := range []string{"request_id", "model", "start_date", "end_date", "timezone", "request_type",
		"stream", "billing_type", "billing_mode", "native_compaction_v2", "upstream_model_mismatch"} {
		if values, ok := q[name]; ok && (len(values) != 1 || strings.TrimSpace(values[0]) == "") {
			return false
		}
	}
	return true
}

// SetPersonalRequestFilter never accepts admin selectors. The authenticated
// owner and all other list filters also apply to verified aliases.
func (f *UsageLogFilters) SetPersonalRequestFilter(q url.Values) bool {
	if f.UserID <= 0 || q.Has("request_lookup") || q.Has("usage_log_id") || q.Has("account_id") || q.Has("upstream_request_id") {
		return false
	}
	if ids, ok := q["request_id"]; ok {
		if len(ids) != 1 || timing.SafeID(ids[0]) == "" || ids[0] == "client:" || ids[0] == "local:" {
			return false
		}
		f.PersonalRequestID = ids[0]
	}
	return f.SetRequestPrefix(q)
}

func (f *UsageLogFilters) SetRequestPrefix(q url.Values) bool {
	values, ok := q["request_prefix"]
	if !ok {
		return true
	}
	if len(values) != 1 || q.Has("request_id") || q.Has("request_lookup") || q.Has("usage_log_id") {
		return false
	}
	prefix := timing.SafeID(values[0])
	bare := strings.TrimPrefix(prefix, "client:")
	if bare == prefix {
		bare = strings.TrimPrefix(prefix, "local:")
	}
	if len(bare) < 8 || f.StartTime == nil || f.EndTime == nil ||
		!f.StartTime.Before(*f.EndTime) || f.EndTime.After(f.StartTime.AddDate(0, 0, 7)) {
		return false
	}
	f.RequestPrefix = prefix
	return true
}
