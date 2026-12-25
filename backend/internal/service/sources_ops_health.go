package service

import (
	"fmt"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	healthMaxInterval = 7 * 24 * 60
	healthMaxBatch    = 100
	healthMaxPageSize = 100
	healthTickLimit   = 100

	healthLocalSource = "local_account_metadata"

	healthUnknown   = "unknown"
	healthHealthy   = "healthy"
	healthExpired   = "expired"
	healthMissing   = "missing"
	healthManual    = "manual"
	healthTransient = "transient"
)

var (
	errHealthInvalid  = infraerrors.BadRequest("HEALTH_INVALID_INPUT", "Invalid credential guard input")
	errHealthMissing  = infraerrors.NotFound("HEALTH_TARGET_NOT_FOUND", "Credential guard target does not exist")
	errHealthRevision = infraerrors.Conflict("HEALTH_REVISION_CONFLICT", "Credential guard policy has changed")
	errHealthRestore  = infraerrors.Conflict("HEALTH_RESTORE_BLOCKED", "Credential guard cannot request restoration")
	errHealthAction   = infraerrors.Conflict("HEALTH_ACTION_UNCONFIRMED", "Scheduling action result is unconfirmed")
)

type HealthPageFilter struct {
	Page, PageSize     int
	AccountID, GroupID int64
	Platform, State    string
}

func (f HealthPageFilter) valid() bool {
	return f.Page >= 1 && f.Page <= 1_000_000 && f.PageSize >= 1 && f.PageSize <= healthMaxPageSize &&
		f.AccountID >= 0 && f.GroupID >= 0 && len(f.Platform) <= 50 && healthValidFilterState(f.State)
}

func healthValidFilterState(state string) bool {
	switch state {
	case "", healthUnknown, healthHealthy, healthExpired, healthMissing, healthManual, healthTransient:
		return true
	}
	return false
}

type HealthPolicy struct {
	Mode            string `json:"mode"`
	IntervalMinutes int    `json:"interval_minutes"`
	PauseOnInvalid  bool   `json:"pause_on_invalid"`
	Revision        int64  `json:"revision"`
	SourceGroupID   *int64 `json:"source_group_id,omitempty"`
}

type HealthPolicyTarget struct {
	ID       int64  `json:"id"`
	Revision *int64 `json:"revision"`
}

type HealthPolicyInput struct {
	Scope           string               `json:"scope"`
	Targets         []HealthPolicyTarget `json:"targets"`
	Mode            string               `json:"mode"`
	IntervalMinutes int                  `json:"interval_minutes"`
	PauseOnInvalid  bool                 `json:"pause_on_invalid"`
}

func (in HealthPolicyInput) valid() bool {
	if len(in.Targets) == 0 || len(in.Targets) > healthMaxBatch ||
		(in.Scope != "account" && in.Scope != "group") ||
		(in.Mode != "on" && in.Mode != "off" && (in.Mode != "inherit" || in.Scope != "account")) ||
		in.IntervalMinutes < 1 || in.IntervalMinutes > healthMaxInterval ||
		(in.PauseOnInvalid && in.Mode != "on") {
		return false
	}
	seen := make(map[int64]struct{}, len(in.Targets))
	for _, target := range in.Targets {
		if _, duplicate := seen[target.ID]; duplicate || target.ID <= 0 ||
			target.Revision == nil || *target.Revision < 0 {
			return false
		}
		seen[target.ID] = struct{}{}
	}
	return true
}

type HealthAccountRow struct {
	AccountID           int64        `json:"account_id"`
	Platform            string       `json:"platform"`
	GroupIDs            []int64      `json:"group_ids"`
	Policy              HealthPolicy `json:"policy"`
	EffectivePolicy     HealthPolicy `json:"effective_policy"`
	Schedulable         bool         `json:"schedulable"`
	State               string       `json:"state"`
	Reason              string       `json:"reason"`
	UpstreamAuth        string       `json:"upstream_auth"`
	EvidenceSource      string       `json:"evidence_source"`
	ObservedAt          *time.Time   `json:"observed_at"`
	ConfiguredExpiresAt *time.Time   `json:"configured_expires_at"`
	NextCheckAt         *time.Time   `json:"next_check_at"`
	PausePossible       bool         `json:"pause_possible"`
	LastActionKind      string       `json:"last_action_kind"`
	LastActionResult    string       `json:"last_action_result"`
}

type HealthGroupRow struct {
	GroupID int64        `json:"group_id"`
	Policy  HealthPolicy `json:"policy"`
}

type HealthEvent struct {
	ID              int64     `json:"id"`
	AccountID       *int64    `json:"account_id"`
	GroupID         *int64    `json:"group_id"`
	ActorID         *int64    `json:"actor_id"`
	Kind            string    `json:"kind"`
	PreviousState   *string   `json:"previous_state"`
	State           *string   `json:"state"`
	Reason          *string   `json:"reason"`
	Result          *string   `json:"result"`
	PolicyMode      *string   `json:"policy_mode"`
	IntervalMinutes *int      `json:"interval_minutes"`
	PauseOnInvalid  *bool     `json:"pause_on_invalid"`
	PolicyRevision  *int64    `json:"policy_revision"`
	CreatedAt       time.Time `json:"created_at"`
}

type healthEvidence struct {
	status, presence                         string
	schedulable, shadow, pausePossible       bool
	expiresAt, overloadUntil, rateLimitUntil *time.Time
	temporaryUntil                           *time.Time
}

func (e healthEvidence) assess(now time.Time) (state, reason string) {
	switch {
	case e.status == "disabled":
		return healthManual, "account_disabled"
	case e.status != "active":
		return healthManual, "account_requires_review"
	case e.expiresAt != nil && !now.Before(*e.expiresAt):
		return healthExpired, "local_expiry_reached"
	case e.shadow:
		return healthUnknown, "inherited_credential"
	case e.presence == healthMissing:
		return healthMissing, "local_config_missing"
	case !e.schedulable && !e.pausePossible:
		return healthManual, "scheduling_disabled"
	case healthFuture(e.rateLimitUntil, now):
		return healthTransient, "rate_limit_window"
	case healthFuture(e.overloadUntil, now):
		return healthTransient, "overload_window"
	case healthFuture(e.temporaryUntil, now):
		return healthTransient, "temporary_scheduling_hold"
	case e.presence == "present" || e.expiresAt != nil:
		return healthHealthy, "local_config_current"
	default:
		return healthUnknown, "no_local_evidence"
	}
}

func healthFuture(value *time.Time, now time.Time) bool {
	return value != nil && now.Before(*value)
}

func healthInvalid(state string) bool {
	return state == healthMissing || state == healthExpired
}

type healthObserved struct {
	healthEvidence
	policyID, policyRevision, invalidEpisode int64
	enabled, autoPause                       bool
	lastState, lastReason, lastAutoAction    string
	lastActionKind, lastActionResult         string
}

func (o healthObserved) autoAction(state string, episode int64) (action, key string) {
	if !o.enabled || !o.autoPause {
		return "", ""
	}
	switch {
	case healthInvalid(state) && o.schedulable && !o.shadow && !o.pausePossible:
		action = "pause"
	case state == healthHealthy && o.canRestore():
		action = "restore"
	default:
		return "", ""
	}
	key = fmt.Sprintf("%s:%d:%d:%d", action, episode, o.policyID, o.policyRevision)
	if key == o.lastAutoAction {
		return "", ""
	}
	return action, key
}

func (o healthObserved) canRestore() bool {
	return o.pausePossible && (o.lastActionKind != "restore" || o.lastActionResult != "unconfirmed")
}
