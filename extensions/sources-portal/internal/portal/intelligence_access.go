package portal

import (
	"encoding/base64"
	"errors"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
)

var ErrUnsafeIntelligenceResult = errors.New("result_unavailable")
var intelligenceResultPath = regexp.MustCompile(`^/api/intelligence-tests/runs/[a-f0-9]{32}$`)
var intelligenceCredential = regexp.MustCompile(`(?i)\bsk-[a-z0-9_-]{12,}|\bbearer\s+[a-z0-9._~+/-]{16,}|\beyJ[a-z0-9_-]{12,}\.[a-z0-9_-]{12,}\.[a-z0-9_-]{12,}`)

func intelligenceReadRoute(r *http.Request) bool {
	return r.Method == http.MethodGet && (r.URL.Path == "/api/intelligence-tests/snapshot" || intelligenceResultPath.MatchString(r.URL.Path))
}
func intelligenceViewerAccess(st intelligenceState) string {
	if st.ViewerPolicy != nil && st.ViewerPolicy.Version == 1 && st.ViewerPolicy.Access == "authenticated" {
		return "authenticated"
	}
	return "admin"
}
func intelligencePlanVisibility(p IntelligencePlan) string {
	if p.Visibility == "authenticated" {
		return "authenticated"
	}
	return "admin"
}
func intelligencePlanReadable(st intelligenceState, id string, admin bool) bool {
	p, ok := st.Plans[id]
	return ok && (admin || intelligenceViewerAccess(st) == "authenticated" && intelligencePlanVisibility(p.Plan) == "authenticated")
}
func intelligenceSafeText(value string, secrets []string) bool {
	for pass := 0; pass < 3; pass++ {
		if intelligenceCredential.MatchString(value) {
			return false
		}
		for _, secret := range secrets {
			for _, encoded := range []string{secret, base64.StdEncoding.EncodeToString([]byte(secret)), base64.RawURLEncoding.EncodeToString([]byte(secret))} {
				if encoded != "" && strings.Contains(value, encoded) {
					return false
				}
			}
		}
		value = html.UnescapeString(value)
		if decoded, err := url.QueryUnescape(value); err == nil {
			value = decoded
		}
	}
	return true
}
func (s *IntelligenceStore) secretsLocked() ([]string, error) {
	keys := []string{}
	for _, p := range s.state.Plans {
		if p.Secret == "" {
			continue
		}
		key, err := s.decrypt(p)
		if err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}
	return keys, nil
}
func (s *IntelligenceStore) resultSafe(result IntelligenceResult) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	keys, err := s.secretsLocked()
	return err == nil && intelligenceSafeText(result.Answer, keys) && intelligenceSafeText(result.HTML, keys)
}
func intelligenceDisplayName(value string, keys []string) string {
	if !intelligenceSafeText(value, keys) {
		return "检测分组"
	}
	return value
}

// Explicit projection: adding private fields to stored records never widens this API.
func intelligenceRunView(r IntelligenceRun, keys []string, admin bool) map[string]any {
	view := map[string]any{"id": r.ID, "plan_id": r.PlanID, "name": intelligenceDisplayName(r.Name, keys), "benchmark": r.Benchmark, "model": r.Model, "reasoning_effort": r.Effort, "status": r.Status, "phase": r.Phase, "verdict": r.Verdict, "started_at": r.StartedAt, "has_result": r.HasResult, "has_html": r.HasHTML, "trigger": r.Trigger}
	// Preserve historical bytes. A drawing from any other model cannot
	// carry the legacy model's definitive assessment, even on old snapshots.
	if intelligenceDrawing(r.Benchmark) && r.Model != intelligenceLegacyModel && r.Status == "succeeded" && r.HasHTML && r.HasResult && (r.Verdict == "normal" || r.Verdict == "degraded") {
		view["verdict"] = "reference"
	}
	if r.FinishedAt != nil {
		view["finished_at"] = r.FinishedAt
	}
	if r.DurationMS != nil {
		view["duration_ms"] = r.DurationMS
	}
	if r.InputTokens != nil {
		view["input_tokens"] = r.InputTokens
	}
	if r.OutputTokens != nil {
		view["output_tokens"] = r.OutputTokens
	}
	if r.ErrorCode != "" {
		view["error_code"] = "test_failed"
		if admin {
			switch r.ErrorCode {
			case "key_expired", "key_disabled", "key_unavailable", "key_total_limit", "key_period_limit", "key_unreadable", "test_service_busy", "unsupported_model", "model_unavailable", "test_access_denied", "model_mismatch":
				view["error_code"] = r.ErrorCode
			}
		}
	}
	return view
}
func (st *intelligenceState) legacyReadable(admin bool) bool {
	for id, row := range st.Plans {
		if intelligencePlanReadable(*st, id, admin) && (row.Plan.Model != intelligenceLegacyModel || (admin && row.Plan.limitsBlocked())) {
			return false
		}
	}
	for _, row := range st.Runs {
		if intelligencePlanReadable(*st, row.Run.PlanID, admin) && (row.Run.Model != intelligenceLegacyModel || row.Run.Verdict == "reference") {
			return false
		}
	}
	return true
}

func (s *IntelligenceStore) viewerSnapshot(admin bool) (string, []map[string]any, []map[string]any, error) {
	return s.snapshotForClient(admin, true)
}

func (s *IntelligenceStore) snapshotForClient(admin, aware bool) (string, []map[string]any, []map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !admin && intelligenceViewerAccess(s.state) != "authenticated" {
		return "", nil, nil, errViewerDenied
	}
	if !aware && !s.state.legacyReadable(admin) {
		return "", nil, nil, errModelRefresh
	}
	keys, err := s.secretsLocked()
	if err != nil {
		return "", nil, nil, err
	}
	records := orderedIntelligencePlans(s.state)
	plans := make([]map[string]any, 0, len(records))
	for _, p := range records {
		if !intelligencePlanReadable(s.state, p.ID, admin) {
			continue
		}
		// This view reports whether the plan can run. Only settings exposes
		// the configured switch and the private reason for a limit hold.
		enabled := p.Enabled && !p.limitsBlocked()
		view := map[string]any{
			"visibility": intelligencePlanVisibility(p), "id": p.ID, "name": intelligenceDisplayName(p.Name, keys),
			"model": p.Model, "reasoning_effort": p.Effort, "enabled": enabled,
			"candy_interval_seconds": p.CandySeconds, "pelican_interval_seconds": p.PelicanSeconds,
			"creative_every_five": p.CreativeEveryFive,
		}
		if enabled {
			view["next_candy_at"], view["next_pelican_at"] = p.NextCandy, p.NextPelican
			view["next_drawing_benchmark"] = intelligenceNextDrawing(p)
		}
		plans = append(plans, view)
	}
	stored := make([]IntelligenceRun, 0, len(s.state.Runs))
	for _, r := range s.state.Runs {
		if intelligencePlanReadable(s.state, r.Run.PlanID, admin) {
			stored = append(stored, r.Run)
		}
	}
	sort.Slice(stored, func(i, j int) bool {
		if stored[i].StartedAt.Equal(stored[j].StartedAt) {
			return stored[i].ID < stored[j].ID
		}
		return stored[i].StartedAt.Before(stored[j].StartedAt)
	})
	runs := make([]map[string]any, 0, len(stored))
	for _, r := range stored {
		// Older writers marked whitespace-only drawings as HTML but kept
		// their verdict unknown. Verify these ambiguous immutable results once.
		if intelligenceDrawing(r.Benchmark) && r.Status == "succeeded" && r.HasHTML && r.Verdict == "unknown" {
			hasHTML, checked := s.verifiedHTML[r.ID]
			if !checked {
				body, err := s.readStoredResult(r.ID)
				hasHTML = err == nil && r.HasResult && strings.TrimSpace(body.HTML) != ""
				if err == nil {
					s.verifiedHTML[r.ID] = hasHTML
				}
			}
			r.HasHTML = hasHTML
			if r.HasHTML && r.Model != intelligenceLegacyModel {
				r.Verdict = "reference"
			}
		}
		runs = append(runs, intelligenceRunView(r, keys, admin))
	}
	return intelligenceViewerAccess(s.state), plans, runs, nil
}
func (s *IntelligenceStore) resultView(id string, admin bool) (map[string]any, IntelligenceResult, error) {
	s.mu.Lock()
	before, exists := s.state.Runs[id]
	allowed := exists && intelligencePlanReadable(s.state, before.Run.PlanID, admin)
	s.mu.Unlock()
	if !allowed {
		return nil, IntelligenceResult{}, ErrNotFound
	}
	result, err := s.result(id)
	if err != nil {
		return nil, IntelligenceResult{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	row, ok := s.state.Runs[id]
	if !ok || !intelligencePlanReadable(s.state, row.Run.PlanID, admin) {
		return nil, IntelligenceResult{}, ErrNotFound
	}
	keys, err := s.secretsLocked()
	if err != nil {
		return nil, IntelligenceResult{}, err
	}
	if intelligenceDrawing(row.Run.Benchmark) && row.Run.Status == "succeeded" {
		if strings.TrimSpace(result.HTML) == "" {
			result.HTML = ""
			row.Run.HasHTML, row.Run.Verdict = false, "unknown"
		} else if row.Run.HasHTML && row.Run.Model != intelligenceLegacyModel {
			row.Run.Verdict = "reference"
		}
	}
	return intelligenceRunView(row.Run, keys, admin), result, nil
}
