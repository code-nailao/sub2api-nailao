package portal

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

var errNativeKeyMissing = fmt.Errorf("native key missing: %w", ErrNotFound)

func (p IntelligencePlan) limitsBlocked() bool {
	return p.LimitsNeedReview || p.LimitsResumeRequired
}

// Main serializes all three numbers, including zero. In particular a missing
// or null quota must never silently become a valid unlimited quota.
func (key *intelligenceNativeKey) UnmarshalJSON(raw []byte) error {
	type nativeKey intelligenceNativeKey
	var wire struct {
		nativeKey
		Quota      *float64        `json:"quota"`
		QuotaUsed  *float64        `json:"quota_used"`
		DailyLimit *float64        `json:"rate_limit_1d"`
		ExpiresAt  json.RawMessage `json:"expires_at"`
	}
	if err := json.Unmarshal(raw, &wire); err != nil ||
		wire.Quota == nil || *wire.Quota < 0 || wire.QuotaUsed == nil || *wire.QuotaUsed < 0 ||
		wire.DailyLimit == nil || *wire.DailyLimit < 0 || wire.Status == "" ||
		json.Unmarshal(wire.ExpiresAt, &wire.nativeKey.ExpiresAt) != nil {
		return ErrResponse
	}
	*key = intelligenceNativeKey(wire.nativeKey)
	key.Quota, key.QuotaUsed, key.DailyLimit = *wire.Quota, *wire.QuotaUsed, *wire.DailyLimit
	return nil
}

type intelligenceLimitChange struct {
	Previous float64 `json:"previous"`
	Target   float64 `json:"target"`
}

type intelligenceLimitIntent struct {
	Quota      *intelligenceLimitChange `json:"quota,omitempty"`
	DailyLimit *intelligenceLimitChange `json:"daily_limit,omitempty"`
}

func (intent *intelligenceLimitIntent) applied(key intelligenceNativeKey) bool {
	return intent != nil && (intent.Quota != nil || intent.DailyLimit != nil) &&
		(intent.Quota == nil || key.Quota == intent.Quota.Target) &&
		(intent.DailyLimit == nil || key.DailyLimit == intent.DailyLimit.Target)
}

func (key intelligenceNativeKey) matches(plan IntelligencePlan) bool {
	return key.ID > 0 && (plan.KeyID == 0 || key.ID == plan.KeyID) && key.UserID == plan.OwnerID && key.GroupID == plan.GroupID &&
		key.Key != "" && len(key.Key) <= 8192 && !strings.ContainsAny(key.Key, "\r\n")
}

func (key intelligenceNativeKey) statusAt(now time.Time) string {
	if key.Quota > 0 && key.QuotaUsed >= key.Quota {
		return "quota_exhausted"
	}
	if intelligenceKeyExpired(key.ExpiresAt, now) {
		return "expired"
	}
	return key.Status
}

func (key intelligenceNativeKey) usable(now time.Time) bool {
	// Native keys use a null expiry and zero quota for unlimited lifetime and
	// total usage. A daily spend limit is mandatory even for these keys.
	return key.Status == "active" && !intelligenceKeyExpired(key.ExpiresAt, now) && key.DailyLimit > 0 &&
		key.Quota >= 0 && (key.Quota == 0 || key.QuotaUsed < key.Quota)
}

// The form carries the Portal snapshot. Never use it to reset an untouched
// limit at Main. A deliberate change can be applied only to its original
// value, or acknowledged without a PUT if Main already has the target.
func intelligenceLimitChanges(plan IntelligencePlan, in intelligencePlanInput, key intelligenceNativeKey) (map[string]float64, error) {
	patch := map[string]float64{}
	for _, limit := range []struct {
		name                         string
		previous, requested, current float64
	}{
		{"quota", plan.Quota, in.Quota, key.Quota},
		{"rate_limit_1d", plan.DailyLimit, in.DailyLimit, key.DailyLimit},
	} {
		if limit.requested == limit.previous || limit.requested == limit.current {
			continue
		}
		if limit.current != limit.previous {
			return nil, ErrConflict
		}
		patch[limit.name] = limit.requested
	}
	if plan.Quota != in.Quota || plan.DailyLimit != in.DailyLimit || (!plan.Enabled && in.Enabled) {
		quota, daily := key.Quota, key.DailyLimit
		if v, ok := patch["quota"]; ok {
			quota = v
		}
		if v, ok := patch["rate_limit_1d"]; ok {
			daily = v
		}
		if !validIntelligenceLimits(daily, quota) || quota > 0 && quota <= key.QuotaUsed {
			return nil, ErrConflict
		}
	}
	return patch, nil
}

// Main and Portal have no shared transaction. Persist a fence before the
// native PUT. If its reply or the final local commit is lost, an unchanged
// form at the fenced revision reconciles with a GET only.
func (s *Server) writeIntelligenceLimits(r *http.Request, record intelligencePlanRecord, key intelligenceNativeKey, patch map[string]float64) (intelligenceNativeKey, error) {
	var updated intelligenceNativeKey
	svc := s.Intelligence
	if !key.usable(svc.now()) {
		return updated, ErrCredential
	}
	previous, err := svc.Store.decrypt(record)
	if err != nil || previous != key.Key {
		return updated, ErrCredential
	}
	intent := &intelligenceLimitIntent{}
	if target, ok := patch["quota"]; ok {
		intent.Quota = &intelligenceLimitChange{Previous: key.Quota, Target: target}
	}
	if target, ok := patch["rate_limit_1d"]; ok {
		intent.DailyLimit = &intelligenceLimitChange{Previous: key.DailyLimit, Target: target}
	}
	err = svc.Store.change(func(st *intelligenceState) error {
		current, exists := st.Plans[record.Plan.ID]
		if !exists || current.Plan.Revision != record.Plan.Revision || current.Plan.KeyID != key.ID ||
			current.Plan.LimitsNeedReview || current.Secret != record.Secret {
			return ErrConflict
		}
		current.PendingLimits = intent
		current.Plan.LimitsNeedReview = true
		current.Plan.Revision++
		current.Plan.UpdatedAt = svc.now()
		st.Plans[record.Plan.ID] = current
		return nil
	})
	if err != nil {
		return updated, err
	}
	path := "/api/v1/keys/" + strconv.FormatInt(key.ID, 10)
	if err = s.mainAPI(r, "PUT", path, patch, "", &updated); err != nil || !updated.matches(record.Plan) || updated.Key != key.Key || !updated.usable(svc.now()) {
		return updated, errLimitsReview
	}
	if !intent.applied(updated) || !validIntelligenceLimits(updated.DailyLimit, updated.Quota) {
		return updated, errLimitsReview
	}
	return updated, nil
}

// Reconciliation is deliberately separate from execution. Read back only the
// original key, require every submitted field to agree, and leave the plan
// stopped until its owner explicitly resumes against the verified snapshot.
func (s *Server) reconcileIntelligenceLimits(r *http.Request, record intelligencePlanRecord) (IntelligencePlan, error) {
	var result IntelligencePlan
	svc := s.Intelligence
	p := record.Plan
	if p.KeyID <= 0 {
		return result, errLimitsReview
	}
	var key intelligenceNativeKey
	err := s.mainAPI(r, "GET", "/api/v1/keys/"+strconv.FormatInt(p.KeyID, 10), nil, "", &key)
	missing := err == errNativeKeyMissing
	if !missing {
		if err != nil || !key.matches(p) || !record.PendingLimits.applied(key) {
			return result, errLimitsReview
		}
		secret, err := svc.Store.decrypt(record)
		if err != nil || secret != key.Key {
			return result, errLimitsReview
		}
	}
	return svc.finishIntelligenceLimitCheck(p, key, missing)
}

// Main can confirm the original key is gone either during reconciliation or
// on a later explicit resume. Only that proof releases a held queue without
// enabling it. The worker will close unsubmitted jobs under its normal rules.
func (svc *IntelligenceService) finishIntelligenceLimitCheck(p IntelligencePlan, key intelligenceNativeKey, missing bool) (IntelligencePlan, error) {
	var result IntelligencePlan
	err := svc.Store.change(func(st *intelligenceState) error {
		row, ok := st.Plans[p.ID]
		if !ok || row.Plan.Revision != p.Revision || row.Plan.KeyID != p.KeyID || row.Plan.OwnerID != p.OwnerID ||
			!(row.Plan.LimitsNeedReview || missing && row.Plan.LimitsResumeRequired) {
			return ErrConflict
		}
		row.Plan.Enabled = false
		row.Plan.LimitsNeedReview = false
		row.Plan.LimitsResumeRequired = !missing
		if missing {
			// Keep the private intent and original credential for archival.
			row.Plan.KeyStatus = "key_unavailable"
		} else {
			row.PendingLimits = nil
			row.Plan.DailyLimit, row.Plan.Quota = key.DailyLimit, key.Quota
			row.Plan.ExpiresAt = key.ExpiresAt
			row.Plan.KeyStatus = key.statusAt(svc.now())
		}
		row.Plan.Revision++
		row.Plan.UpdatedAt = svc.now()
		st.Plans[p.ID] = row
		result = row.Plan
		return nil
	})
	return result, err
}
