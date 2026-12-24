//go:build unit

package service

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestProbeBatchGroupScopeInput(t *testing.T) {
	// The handler embeds ProbeBatchInput for apply. A decoder on the entire
	// embedded struct would swallow the confirmation and change ID.
	type applyInput struct {
		ProbeBatchInput
		ChangeID    string `json:"change_id"`
		ConfirmCost bool   `json:"confirm_cost"`
	}
	for _, field := range []string{
		`"group_ids":null`, `"group_ids":[]`, `"group_ids":false`, `"group_ids":["1"]`,
		`"group_ids":[1],"group_ids":[2]`, `"group_ids":[1],"group_ids":null`,
	} {
		body := `{"all_openai":true,"account_ids":[],"interval_minutes":3,` + field + `}`
		require.Error(t, json.Unmarshal([]byte(body), &ProbeBatchInput{}), field)
		require.Error(t, json.Unmarshal([]byte(body), &applyInput{}), field)
	}
	var wire applyInput
	require.NoError(t, json.Unmarshal([]byte(`{"group_ids":[2,1],"interval_minutes":3,"change_id":"receipt","confirm_cost":true}`), &wire))
	require.NoError(t, wire.normalize())
	require.Equal(t, ProbeBatchGroupIDs{1, 2}, wire.GroupIDs)
	require.Equal(t, "interval", wire.ExistingAction)
	require.True(t, wire.ConfirmCost)
	require.Equal(t, "receipt", wire.ChangeID)
	all := ProbeBatchInput{AllOpenAI: true, IntervalMinutes: 3}
	raw, err := json.Marshal(all)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "group_ids")
	all.GroupIDs = []int64{}
	raw, err = json.Marshal(all)
	require.NoError(t, err)
	require.Error(t, json.Unmarshal(raw, &ProbeBatchInput{}), "an explicit empty slice must not round-trip as all accounts")
	decoder := json.NewDecoder(strings.NewReader(`{"all_openai":true,"groups_ids":[1]}`))
	decoder.DisallowUnknownFields()
	require.Error(t, decoder.Decode(&applyInput{}))

	// No database is available: invalid scopes must fail before any lookup.
	s := &AccountQualityService{}
	for _, in := range []ProbeBatchInput{
		{AllOpenAI: true, GroupIDs: []int64{}},
		{AllOpenAI: true, GroupIDs: []int64{1}},
		{AccountIDs: []int64{1}, GroupIDs: []int64{2}},
		{GroupIDs: []int64{}}, {GroupIDs: []int64{0}}, {GroupIDs: []int64{1, -1}},
		{GroupIDs: []int64{1, 1}}, {GroupIDs: []int64{1}, AfterAccountID: -1},
	} {
		in.IntervalMinutes = 3
		_, err := s.PreviewProbePlans(t.Context(), in)
		require.ErrorIs(t, err, errProbeInvalid)
		_, err = s.ApplyProbePlans(t.Context(), in, strings.Repeat("a", 64), true)
		require.ErrorIs(t, err, errProbeInvalid)
	}
}

func TestProbeBatchInputActions(t *testing.T) {
	for _, action := range []string{"enable", "disable", "guard_on", "guard_off"} {
		t.Run(action, func(t *testing.T) {
			var in ProbeBatchInput
			require.NoError(t, json.Unmarshal([]byte(`{"existing_action":"`+action+`","interval_minutes":3}`), &in))
			require.Equal(t, action, in.ExistingAction)
			require.NoError(t, in.normalize())
			in.Model, in.BankIDs, in.GuardEnabled = "ignored", []int64{-1}, true
			require.NoError(t, in.normalize())
			require.Equal(t, ProbeBatchInput{ExistingAction: action, IntervalMinutes: 3}, in)
			in.CreateMissing = true
			require.ErrorIs(t, in.normalize(), errProbeInvalid)
			in.CreateMissing, in.IntervalMinutes = false, 2
			require.ErrorIs(t, in.normalize(), errProbeInvalid)
		})
	}
	for _, action := range []string{"", "interval", "replace"} {
		in := ProbeBatchInput{ExistingAction: action, CreateMissing: true, IntervalMinutes: 1440}
		require.ErrorIs(t, in.normalize(), errProbeInvalid)
		in.Model, in.BankIDs = " fixture-text ", []int64{2, 1}
		require.NoError(t, in.normalize())
		require.Equal(t, "fixture-text", in.Model)
		require.Equal(t, []int64{1, 2}, in.BankIDs)
	}
	for _, in := range []ProbeBatchInput{
		{ExistingAction: "other", IntervalMinutes: 3},
		{ExistingAction: "replace", IntervalMinutes: 3},
		{ExistingAction: "replace", IntervalMinutes: 3, Model: "fixture-text", BankIDs: []int64{2, 2}},
		{ExistingAction: "replace", IntervalMinutes: 3, Model: "fixture-audio", BankIDs: []int64{2}},
	} {
		require.ErrorIs(t, in.normalize(), errProbeInvalid)
	}
}

func TestProbeBatchProtectedPlans(t *testing.T) {
	eligible := probeEligibility{supported: true, ready: true, mappedModel: "fixture-text"}
	for _, action := range []string{"interval", "replace", "enable", "disable", "guard_on", "guard_off"} {
		t.Run(action, func(t *testing.T) {
			in := ProbeBatchInput{ExistingAction: action, IntervalMinutes: 3, Model: "new-text", BankIDs: []int64{2}}
			p := probePlanState{Enabled: action != "enable", Revision: 1, Minutes: 17, Model: "fixture-text",
				BankIDs: []int64{1}, GuardEnabled: action == "guard_off"}
			skip := func(a probeEligibility, plan probePlanState, reason string) {
				t.Helper()
				d := probePlanDecision(1, a, plan, in)
				require.Equal(t, ProbeBatchItem{AccountID: 1, Action: "skip", Reason: reason,
					Enabled: plan.Enabled, IntervalMinutes: plan.Minutes}, d.item)
				require.Zero(t, d.dailyRuns)
			}
			skip(eligible, probePlanState{}, "no_plan")
			skip(probeEligibility{excluded: true}, p, "excluded")
			skip(probeEligibility{}, p, "unsupported")
			skip(probeEligibility{supported: true}, p, "unavailable")
			skip(probeEligibility{supported: true, ready: true}, p, "model_unavailable")
			p.Isolated = true
			skip(eligible, p, "isolated")
			p.PausedReason = "account_unavailable"
			skip(eligible, p, "paused")
			p.Pending = "running"
			skip(eligible, p, "busy")
			p.Pending = "unknown"
			skip(eligible, p, "unknown")
		})
	}
}
