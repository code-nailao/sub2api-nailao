package service

import (
	"testing"
	"time"
)

func TestHealthEvidenceUsesLocalStateOnly(t *testing.T) {
	now := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	future := now.Add(time.Minute)
	past := now.Add(-time.Minute)
	for _, tc := range []struct {
		name, status, presence, state, reason string
		expiresAt, hold, limit, overload      *time.Time
		schedulable, shadow, pausePossible    bool
	}{
		{name: "configuration recorded", status: "active", schedulable: true, presence: "present", state: healthHealthy, reason: "local_config_current"},
		{name: "expiry in future is local", status: "active", schedulable: true, expiresAt: &future, state: healthHealthy, reason: "local_config_current"},
		{name: "no evidence", status: "active", schedulable: true, state: healthUnknown, reason: "no_local_evidence"},
		{name: "inherited credentials", status: "active", schedulable: true, presence: healthMissing, shadow: true, state: healthUnknown, reason: "inherited_credential"},
		{name: "expiry at equality", status: "active", schedulable: true, expiresAt: &now, presence: "present", state: healthExpired, reason: "local_expiry_reached"},
		{name: "missing", status: "active", schedulable: true, presence: healthMissing, state: healthMissing, reason: "local_config_missing"},
		{name: "disabled", status: "disabled", presence: "present", state: healthManual, reason: "account_disabled"},
		{name: "native error", status: "error", presence: "present", state: healthManual, reason: "account_requires_review"},
		{name: "manual switch off", status: "active", presence: "present", state: healthManual, reason: "scheduling_disabled"},
		{name: "guard pause allows configuration recheck", status: "active", presence: "present", pausePossible: true, state: healthHealthy, reason: "local_config_current"},
		{name: "temporary hold", status: "active", schedulable: true, hold: &future, state: healthTransient, reason: "temporary_scheduling_hold"},
		{name: "rate window", status: "active", schedulable: true, limit: &future, state: healthTransient, reason: "rate_limit_window"},
		{name: "overloaded", status: "active", schedulable: true, overload: &future, state: healthTransient, reason: "overload_window"},
		{name: "hold ended", status: "active", schedulable: true, presence: "present", hold: &past, state: healthHealthy, reason: "local_config_current"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := healthEvidence{
				status: tc.status, presence: tc.presence, expiresAt: tc.expiresAt,
				schedulable: tc.schedulable, shadow: tc.shadow, pausePossible: tc.pausePossible,
				temporaryUntil: tc.hold, rateLimitUntil: tc.limit, overloadUntil: tc.overload,
			}
			if state, reason := o.assess(now); state != tc.state || reason != tc.reason {
				t.Fatalf("assessment = (%s, %s), want (%s, %s)", state, reason, tc.state, tc.reason)
			}
		})
	}
}

func TestHealthAutomationRequiresDefiniteLocalEvidenceAndOptIn(t *testing.T) {
	o := healthObserved{healthEvidence: healthEvidence{schedulable: true}, enabled: true, policyID: 1, policyRevision: 1}
	if kind, _ := o.autoAction(healthExpired, 1); kind != "" {
		t.Fatalf("opt-out produced %q", kind)
	}
	o.autoPause = true
	for _, state := range []string{healthUnknown, healthTransient, healthManual, healthHealthy} {
		if kind, _ := o.autoAction(state, 1); kind != "" {
			t.Fatalf("state %s produced %q", state, kind)
		}
	}
	kind, key := o.autoAction(healthExpired, 1)
	if kind != "pause" || key == "" {
		t.Fatalf("definite expiry should request a pause, got (%s, %s)", kind, key)
	}
	o.lastAutoAction = key
	if kind, _ = o.autoAction(healthExpired, 1); kind != "" {
		t.Fatal("same episode must not repeat an action")
	}
	if kind, _ = o.autoAction(healthMissing, 2); kind != "pause" {
		t.Fatal("a new confirmed episode should be eligible")
	}
	o.shadow = true
	if kind, _ = o.autoAction(healthExpired, 2); kind != "" {
		t.Fatal("shadow account must not be paused")
	}
	o.pausePossible = true
	o.shadow = false
	if kind, _ = o.autoAction(healthHealthy, 1); kind != "restore" {
		t.Fatal("known guard pause is eligible for a restore request")
	}
	o.lastActionKind, o.lastActionResult = "restore", "unconfirmed"
	if kind, _ = o.autoAction(healthHealthy, 1); kind != "" || o.canRestore() {
		t.Fatal("unconfirmed restores cannot be replayed")
	}
}

func TestHealthPolicyRejectsInvalidScopeAndTargets(t *testing.T) {
	v := int64(0)
	valid := HealthPolicyInput{Scope: "account", Targets: []HealthPolicyTarget{{ID: 1, Revision: &v}}, Mode: "on", IntervalMinutes: 60}
	if !valid.valid() {
		t.Fatal("valid policy rejected")
	}
	cases := []HealthPolicyInput{
		{Scope: "invalid", Targets: valid.Targets, Mode: "on", IntervalMinutes: 60},
		{Scope: "group", Targets: valid.Targets, Mode: "inherit", IntervalMinutes: 60},
		{Scope: "account", Targets: valid.Targets, Mode: "off", IntervalMinutes: 60, PauseOnInvalid: true},
		{Scope: "account", Targets: valid.Targets, Mode: "on", IntervalMinutes: 0},
		{Scope: "account", Targets: valid.Targets, Mode: "on", IntervalMinutes: healthMaxInterval + 1},
		{Scope: "account", Targets: []HealthPolicyTarget{{ID: 1}}, Mode: "on", IntervalMinutes: 1},
		{Scope: "account", Targets: []HealthPolicyTarget{{ID: 0, Revision: &v}}, Mode: "on", IntervalMinutes: 1},
		{Scope: "account", Targets: append(valid.Targets, valid.Targets...), Mode: "on", IntervalMinutes: 1},
		{Scope: "account", Targets: make([]HealthPolicyTarget, healthMaxBatch+1), Mode: "on", IntervalMinutes: 1},
	}
	for i, in := range cases {
		if in.valid() {
			t.Fatalf("invalid policy %d accepted", i)
		}
	}
}
