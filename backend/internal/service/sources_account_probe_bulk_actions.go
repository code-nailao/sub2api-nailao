package service

import (
	"slices"
	"strings"
)

func (in *ProbeBatchInput) normalize() error {
	if in.IntervalMinutes < 3 || in.IntervalMinutes > 1440 {
		return errProbeInvalid
	}
	if in.GroupIDs != nil {
		ids := normalizeInt64IDs(in.GroupIDs)
		if len(ids) == 0 || len(ids) != len(in.GroupIDs) {
			return errProbeInvalid
		}
		in.GroupIDs = ids
		// Group mode has no legacy callers. Default it to the protected
		// interval action, never the old exception for isolated plans.
		if in.ExistingAction == "" {
			in.ExistingAction = "interval"
		}
	}
	switch in.ExistingAction {
	case "", "interval", "replace":
	case "enable", "disable", "guard_on", "guard_off":
		if in.CreateMissing {
			return errProbeInvalid
		}
	default:
		return errProbeInvalid
	}
	if !in.CreateMissing && in.ExistingAction != "replace" {
		// A reused dialog can contain stale defaults. They are neither a
		// requirement nor an instruction to overwrite the current plan.
		in.BankIDs, in.Model, in.GuardEnabled = nil, "", false
		return nil
	}
	pool, err := normalizeProbePool(0, in.BankIDs)
	in.Model = strings.TrimSpace(in.Model)
	if err != nil || !probeTextModel(in.Model) {
		return errProbeInvalid
	}
	in.BankIDs = pool
	return nil
}

func probePlanSkipReason(a probeEligibility, p probePlanState, in ProbeBatchInput) string {
	switch {
	case a.excluded:
		return "excluded"
	case !a.supported:
		return "unsupported"
	case p.Pending == "unknown":
		return "unknown"
	case p.Pending == "running":
		return "busy"
	case p.PausedReason != "":
		return "paused"
	case p.Isolated && in.ExistingAction != "":
		// Only old clients may adjust the cadence of an existing hold.
		// That path never writes any guard or isolation fields.
		return "isolated"
	case p.Revision == 0 && !in.CreateMissing:
		return "no_plan"
	case !p.Enabled && p.Revision != 0 && (in.ExistingAction == "replace" ||
		in.ExistingAction == "guard_on" || in.ExistingAction == "guard_off"):
		return "disabled"
	case (in.ExistingAction == "enable" && p.Enabled) || (in.ExistingAction == "disable" && !p.Enabled):
		return "unchanged"
	case !a.ready:
		return "unavailable"
	case a.mappedModel == "":
		return "model_unavailable"
	}
	return ""
}

type probeBatchDecision struct {
	item        ProbeBatchItem
	dailyRuns   int
	resetStreak bool
}

func probePlanDecision(id int64, a probeEligibility, p probePlanState, in ProbeBatchInput) probeBatchDecision {
	item := ProbeBatchItem{
		AccountID: id, Name: a.name, Action: "skip", Enabled: p.Enabled, IntervalMinutes: p.Minutes,
		Reason: probePlanSkipReason(a, p, in),
	}
	if item.Reason != "" {
		return probeBatchDecision{item: item}
	}

	next := p
	switch {
	case p.Revision == 0 || in.ExistingAction == "replace":
		next.Enabled, next.Minutes = true, in.IntervalMinutes
		next.BankIDs, next.Model, next.GuardEnabled = in.BankIDs, in.Model, in.GuardEnabled
	case in.ExistingAction == "" || in.ExistingAction == "interval":
		next.Minutes = in.IntervalMinutes
	case in.ExistingAction == "enable" || in.ExistingAction == "disable":
		next.Enabled = in.ExistingAction == "enable"
	case in.ExistingAction == "guard_on" || in.ExistingAction == "guard_off":
		next.GuardEnabled = in.ExistingAction == "guard_on"
	}
	if next.Minutes < 3 || next.Minutes > 1440 {
		item.Reason = "unavailable"
		return probeBatchDecision{item: item}
	}
	var decision probeBatchDecision
	if p.Revision == 0 {
		item.Action = "create"
	} else {
		poolChanged := !slices.Equal(p.BankIDs, next.BankIDs)
		if poolChanged {
			item.ChangedFields = append(item.ChangedFields, "bank_ids")
		}
		if p.Model != next.Model {
			item.ChangedFields = append(item.ChangedFields, "model")
		}
		// Only a new grading identity invalidates existing evidence.
		decision.resetStreak = poolChanged || p.Model != next.Model
		if p.Minutes != next.Minutes {
			item.ChangedFields = append(item.ChangedFields, "interval_minutes")
		}
		if p.GuardEnabled != next.GuardEnabled {
			item.ChangedFields = append(item.ChangedFields, "guard_enabled")
		}
		if p.Enabled != next.Enabled {
			item.ChangedFields = append(item.ChangedFields, "enabled")
		}
		if len(item.ChangedFields) == 0 {
			item.Reason = "unchanged"
			return probeBatchDecision{item: item}
		}
		item.Action, item.ExistingAction = "update", in.ExistingAction
		if item.ExistingAction == "" {
			item.ExistingAction = "interval"
		}
	}
	item.Enabled = next.Enabled
	if next.Enabled {
		decision.dailyRuns = (1440 + next.Minutes - 1) / next.Minutes
	}
	decision.item = item
	return decision
}
