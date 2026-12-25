package usagestats

import (
	"net/url"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/sourcesdiagnostics/timing"
)

// SetPersonalRequestFilter never enables upstream or diagnostic lookup. A
// malformed or conflicting filter must not silently turn into a wider list.
func (f *UsageLogFilters) SetPersonalRequestFilter(q url.Values) bool {
	if f.UserID <= 0 || q.Has("request_lookup") || q.Has("usage_log_id") || q.Has("upstream_request_id") {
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
