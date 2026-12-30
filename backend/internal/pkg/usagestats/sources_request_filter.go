package usagestats

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	apperrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics/timing"
)

// RequestAliases holds verified usage row IDs and their evidence, never
// the original alias or the contents of the observation.
type RequestAliases map[int64]string

type RequestAliasResolver func(context.Context, UsageLogFilters) (RequestAliases, error)

var ErrRequestTooBroad = apperrors.BadRequest("USAGE_REQUEST_TOO_BROAD", "Too many matches. Narrow the request ID or date range.")

// Resolve before paging, even if another row directly matches. Never replace
// a failed probe with a partial result that could be mistaken for a unique hit.
func (f *UsageLogFilters) ResolveRequestAliases(ctx context.Context, resolve RequestAliasResolver) error {
	if resolve == nil || f.PersonalRequestID == "" && f.RequestLookup == "" || adminaccess.RestrictedFromContext(ctx) != nil {
		return nil
	}
	matches, err := resolve(ctx, *f)
	if err != nil {
		if errors.Is(err, ErrRequestTooBroad) {
			return ErrRequestTooBroad
		}
		return apperrors.ServiceUnavailable("USAGE_REQUEST_UNAVAILABLE", "Request lookup unavailable")
	}
	f.RequestAliases = matches
	return nil
}

// Validate only lookup requests here. Do not change regular browsing or the
// legacy admin intersection of request_id, request_lookup and usage_log_id.
func ValidRequestScope(q url.Values) bool {
	if q.Has("upstream_request_id") || q.Has("client_request_id") || q.Has("gateway_request_id") ||
		q.Has("message_id") || q.Has("response_id") || q.Has("attempt_id") || q.Has("request_match") {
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
