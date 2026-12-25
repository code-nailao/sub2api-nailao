package portal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
)

const newModelFixture = "gpt-6.3-astra"
const oldModelFixture = "gpt-6-astra"
const planPathFixture = "/api/intelligence-tests/plans"

func TestIntelligenceModelCreation(t *testing.T) {
	for _, tc := range []struct{ model, want string }{
		{newModelFixture, newModelFixture},
		{oldModelFixture, oldModelFixture},
		{"", newModelFixture},
	} {
		s, native := intelligenceAPIFixture(t)
		body := strings.Replace(intelligenceInputJSON(0, false), oldModelFixture, tc.model, 1)
		r := request(s, "POST", planPathFixture, body, "fixture-admin", s.PublicOrigin)
		var p IntelligencePlan
		if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &p) != nil || p.Model != tc.want || native.creates != 1 {
			t.Errorf("create %q: status %d, saved model %q", tc.model, r.Code, p.Model)
		}
	}
}

func createLegacyPlan(t *testing.T, s *Server, enabled bool) IntelligencePlan {
	t.Helper()
	r := request(s, "POST", planPathFixture, intelligenceSharedPlanBody(0, enabled, 1200), "fixture-admin", s.PublicOrigin)
	var plan IntelligencePlan
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &plan) != nil || plan.Model != oldModelFixture {
		t.Fatal("legacy fixture", r.Code)
	}
	return plan
}

// Build an immutable PUT from the original settings, never the latest revision
// on a retry. A rollback uses the receipt of the successful change.
func modelEdit(t *testing.T, p IntelligencePlan, model string) string {
	t.Helper()
	raw, err := json.Marshal(intelligencePlanInput{
		Revision: p.Revision, GroupID: p.GroupID, Name: p.Name, PreviousModel: p.Model, Model: model, Effort: p.Effort, ModelOnly: true,
		Visibility: &p.Visibility, CreativeEveryFive: &p.CreativeEveryFive, Enabled: p.Enabled,
		CandySeconds: p.CandySeconds, PelicanSeconds: p.PelicanSeconds, DailyLimit: p.DailyLimit, Quota: p.Quota,
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestIntelligenceModelRolloutAndRollbackPreserveState(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		t.Run(fmt.Sprintf("enabled=%t", enabled), func(t *testing.T) {
			s, native := intelligenceAPIFixture(t)
			p := createLegacyPlan(t, s, enabled)
			store := s.Intelligence.Store
			queued := enqueueIntelligence(t, s.Intelligence, p, "candy")
			running := enqueueIntelligence(t, s.Intelligence, p, "creative")
			s.Intelligence.provider = &intelligenceFake{}
			s.Intelligence.submit(context.Background(), running.ID)
			if err := store.change(func(st *intelligenceState) error {
				record := st.Plans[p.ID]
				record.Plan.DrawingSequence = 4
				record.Plan.CreativeEveryFive = true
				record.Plan.NextCandy = s.Intelligence.now().Add(time.Hour)
				record.Plan.NextPelican = record.Plan.NextCandy.Add(time.Hour)
				if !enabled {
					record.Plan.KeyStatus = "expired"
				}
				st.Plans[p.ID] = record
				id := randomID()
				st.Runs[id] = intelligenceRunRecord{Run: IntelligenceRun{ID: id, PlanID: p.ID, Model: oldModelFixture, Benchmark: "candy", Status: "succeeded", Verdict: "passed", StartedAt: s.Intelligence.now()}}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			// Limits at Main may have moved independently of this plan.
			key := native.keys[p.KeyID]
			key.DailyLimit++
			native.keys[p.KeyID] = key
			if !enabled {
				native.groups = nil
				delete(native.keys, p.KeyID)
			}
			r := request(s, "GET", "/api/intelligence-tests/settings", "", "fixture-admin", "")
			var settings struct {
				Default string             `json:"default_model"`
				Models  []string           `json:"models"`
				Plans   []IntelligencePlan `json:"plans"`
			}
			if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &settings) != nil || settings.Default != newModelFixture || !reflect.DeepEqual(settings.Models, []string{newModelFixture, oldModelFixture}) || len(settings.Plans) != 1 || settings.Plans[0].Model != oldModelFixture {
				t.Fatal("model catalog or initial plan differs")
			}
			p = settings.Plans[0]
			path := planPathFixture + "/" + p.ID
			apply := modelEdit(t, p, newModelFixture)
			before := store.snapshot()
			if before.Runs[queued.ID].Run.Status != "queued" || before.Runs[running.ID].Run.Status != "running" {
				t.Fatal("missing in-flight fixture")
			}
			r = request(s, "PUT", path, apply, "fixture-admin", s.PublicOrigin)
			var saved IntelligencePlan
			if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &saved) != nil || saved.Model != newModelFixture || saved.Revision != p.Revision+1 {
				t.Fatal("switch", r.Code)
			}
			after := store.snapshot()
			want := cloneIntelligenceState(before)
			changed := want.Plans[p.ID]
			changed.Plan.Model, changed.Plan.Revision, changed.Plan.UpdatedAt = newModelFixture, p.Revision+1, saved.UpdatedAt
			want.Plans[p.ID] = changed
			want.Revision++
			if !reflect.DeepEqual(after, want) || native.updates != 0 || native.creates != 1 {
				t.Fatal("switch changed unrelated state or native limits")
			}
			reopen := func(want string) {
				t.Helper()
				reloaded, err := OpenIntelligenceStore(s.Service.Store)
				if err != nil {
					t.Fatal(err)
				}
				service, err := NewIntelligenceService(reloaded, s.SubOrigin, testIntelligenceProviderOrigin)
				if err != nil {
					t.Fatal(err)
				}
				s.Intelligence, store = service, reloaded
				if store.snapshot().Plans[p.ID].Plan.Model != want {
					t.Fatal("restart overwrote the chosen model")
				}
			}
			reopen(newModelFixture)
			rejectReplay := func(body string) {
				t.Helper()
				snapshot := store.snapshot()
				res := request(s, "PUT", path, body, "fixture-admin", s.PublicOrigin)
				if res.Code != 409 || !reflect.DeepEqual(snapshot, store.snapshot()) {
					t.Fatal("stale request changed the store", res.Code)
				}
			}
			rejectReplay(apply)
			rejectReplay(intelligenceSharedPlanBody(saved.Revision, enabled, 1200))
			back := modelEdit(t, saved, oldModelFixture)
			r = request(s, "PUT", path, back, "fixture-admin", s.PublicOrigin)
			if r.Code != 200 {
				t.Fatal("intentional legacy selection", r.Code)
			}
			reopen(oldModelFixture)
			rejectReplay(apply)
			rejectReplay(back)
			if native.updates != 0 || native.creates != 1 {
				t.Fatal("migrating or reverting changed native keys")
			}
		})
	}
}

func TestIntelligenceModelEditGuards(t *testing.T) {
	s, native := intelligenceAPIFixture(t)
	p := createLegacyPlan(t, s, true)
	path := planPathFixture + "/" + p.ID
	for _, val := range []string{`""`, `null`, ""} {
		body := strings.Replace(intelligenceInputJSON(p.Revision, true), `"gpt-6-astra"`, val, 1)
		if val == "" {
			body = strings.Replace(body, `"model":,`, "", 1)
		}
		r := request(s, "PUT", path, body, "fixture-admin", s.PublicOrigin)
		if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &p) != nil || p.Model != oldModelFixture {
			t.Fatal("missing model changed preset", r.Code)
		}
	}
	apply := modelEdit(t, p, newModelFixture)
	for _, tc := range []struct {
		token, body string
		want        int
	}{
		{"fixture-user", apply, 403}, {"", apply, 401},
		{"fixture-admin", modelEdit(t, p, "unknown"), 400},
		{"fixture-admin", modelEdit(t, p, " "+newModelFixture), 400},
		{"fixture-admin", strings.Replace(apply, oldModelFixture, newModelFixture, 1), 409},
		{"fixture-admin", strings.Replace(apply, `"enabled":true`, `"enabled":false`, 1), 409},
		{"fixture-admin", strings.Replace(apply, `"daily_limit":20`, `"daily_limit":10`, 1), 409},
		{"fixture-admin", modelEdit(t, p, oldModelFixture), 409},
	} {
		before := s.Intelligence.Store.snapshot()
		r := request(s, "PUT", path, tc.body, tc.token, s.PublicOrigin)
		if r.Code != tc.want || !reflect.DeepEqual(before, s.Intelligence.Store.snapshot()) {
			t.Fatalf("forbidden change: expected %d got %d", tc.want, r.Code)
		}
	}
	native.groups = nil
	if r := request(s, "PUT", path, apply, "fixture-admin", s.PublicOrigin); r.Code != 403 {
		t.Fatal("missing active group allowed an execution change", r.Code)
	}
	if err := s.Intelligence.Store.change(func(st *intelligenceState) error {
		record := st.Plans[p.ID]
		record.Plan.OwnerID++
		record.Plan.Enabled = false
		st.Plans[p.ID] = record
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	p.Enabled = false
	r := request(s, "PUT", path, modelEdit(t, p, newModelFixture), "fixture-admin", s.PublicOrigin)
	if r.Code != 403 || !strings.Contains(r.Body.String(), "plan_owner_required") || native.creates != 1 || native.updates != 0 {
		t.Fatal("foreign owner edited paused plan")
	}
}

func TestIntelligenceModelPersistFailureAndInvalidQueue(t *testing.T) {
	s, _ := intelligenceAPIFixture(t)
	p := createLegacyPlan(t, s, false)
	before := s.Intelligence.Store.snapshot()
	s.Intelligence.Store.writer = func(string, any) error { return errors.New("fixture failure") }
	r := request(s, "PUT", planPathFixture+"/"+p.ID, modelEdit(t, p, newModelFixture), "fixture-admin", s.PublicOrigin)
	if r.Code != 503 || !reflect.DeepEqual(s.Intelligence.Store.snapshot(), before) {
		t.Fatal("undurable switch took effect")
	}
	svc, fake, _, _ := intelligenceFixture(t)
	plan := seedIntelligencePlan(t, svc, true)
	run := enqueueIntelligence(t, svc, plan, "candy")
	if err := svc.Store.change(func(st *intelligenceState) error {
		p := st.Plans[plan.ID]
		p.Plan.Model = "not-supported"
		st.Plans[plan.ID] = p
		bad := st.Runs[run.ID]
		bad.Run.Model = ""
		st.Runs[run.ID] = bad
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Enqueue(plan.ID, "pelican", "invalid-model-fixture", true); !errors.Is(err, errIntelligenceModel) {
		t.Fatal(err)
	}
	svc.tick()
	if fake.submits != 0 || svc.Store.snapshot().Runs[run.ID].Run.ErrorCode != "unsupported_model" {
		t.Fatal("an invalid snapshot was submitted or defaulted")
	}
}

func TestIntelligenceModelWireAndAssessment(t *testing.T) {
	for _, tc := range []struct{ model, benchmark, quality, label, verdict string }{
		{newModelFixture, "candy", "normal", "仅供参考", "passed"},
		{newModelFixture, "pelican", "normal", "", "reference"},
		{newModelFixture, "creative", "degraded", "", "reference"},
		{oldModelFixture, "candy", "degraded", "", "passed"},
		{oldModelFixture, "pelican", "normal", "", "normal"},
		{oldModelFixture, "creative", "suspicious", "", "degraded"},
		{oldModelFixture, "pelican", "normal", "仅供参考", "reference"},
	} {
		for _, manual := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/%s/manual=%t", tc.model, tc.benchmark, manual), func(t *testing.T) {
				s, _ := intelligenceAPIFixture(t)
				p := createLegacyPlan(t, s, !manual)
				if tc.model != p.Model {
					r := request(s, "PUT", planPathFixture+"/"+p.ID, modelEdit(t, p, tc.model), "fixture-admin", s.PublicOrigin)
					if r.Code != 200 {
						t.Fatal("model switch", r.Code)
					}
				}
				now := time.Now().UTC()
				if err := s.Intelligence.Store.change(func(st *intelligenceState) error {
					rec := st.Plans[p.ID]
					rec.Plan.NextCandy, rec.Plan.NextPelican = now, now
					if tc.benchmark == "candy" {
						rec.Plan.NextPelican = now.Add(time.Hour)
					} else {
						rec.Plan.NextCandy = now.Add(time.Hour)
					}
					if tc.benchmark == "creative" {
						rec.Plan.CreativeEveryFive = true
						rec.Plan.DrawingSequence = 4
					}
					st.Plans[p.ID] = rec
					return nil
				}); err != nil {
					t.Fatal(err)
				}
				store, err := OpenIntelligenceStore(s.Service.Store)
				if err != nil {
					t.Fatal(err)
				}
				svc, err := NewIntelligenceService(store, s.SubOrigin, testIntelligenceProviderOrigin)
				if err != nil {
					t.Fatal(err)
				}
				s.Intelligence = svc
				svc.now = func() time.Time { return now }
				posts, polls := 0, 0
				client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
					if r.Method == "POST" {
						posts++
						var body intelligenceSubmission
						if r.URL.Path != "/api/v1/tests" || json.NewDecoder(r.Body).Decode(&body) != nil || body.Model != tc.model || body.Benchmark != tc.benchmark || body.Effort != p.Effort || body.BaseURL != svc.apiBaseURL(p.GroupID) || r.Header.Get("Idempotency-Key") == "" {
							t.Error("wrong submitted model, benchmark or endpoint")
						}
						return reply(202, `{"id":"fixture_job","status":"running"}`), nil
					}
					polls++
					if r.Method != "GET" || r.URL.Path != "/api/v1/tests/fixture_job" {
						t.Error("expected original task lookup")
					}
					return reply(200, fmt.Sprintf(`{"id":"fixture_job","status":"succeeded","model":%q,"benchmark":%q,"candy":{"status":"passed","answer":"ok"},"result":{"html":"<div></div>"},"assessment":{"quality":%q,"label":%q}}`, tc.model, tc.benchmark, tc.quality, tc.label)), nil
				})}
				svc.provider = &intelligenceHTTPProvider{client: client, origin: testIntelligenceProviderOrigin}
				path := planPathFixture + "/" + p.ID + "/run"
				body := fmt.Sprintf(`{"benchmark":%q,"request_id":"synthetic-request-id","model":%q}`, tc.benchmark, tc.model)
				if manual {
					stale := strings.Replace(body, tc.model, "different-model", 1)
					if r := request(s, "POST", path, stale, "fixture-admin", s.PublicOrigin); r.Code != 409 {
						t.Fatal("stale manual request accepted", r.Code)
					}
					if r := request(s, "POST", path, body, "fixture-admin", s.PublicOrigin); r.Code != 202 {
						t.Fatal("manual", r.Code)
					}
				}
				svc.tick()
				now = now.Add(6 * time.Second)
				svc.tick()
				state := store.snapshot()
				if posts != 1 || polls != 1 || len(state.Runs) != 1 {
					t.Fatal("expected one submission and one poll")
				}
				for _, record := range state.Runs {
					run := record.Run
					if run.Status != "succeeded" || run.Model != tc.model || run.Verdict != tc.verdict || run.Benchmark != tc.benchmark || (run.Trigger == "manual") != manual {
						t.Fatalf("unexpected verdict %q status %q", run.Verdict, run.Status)
					}
					if view := intelligenceRunView(run, nil, false); view["verdict"] != tc.verdict || view["model"] != tc.model {
						t.Fatal("wrong viewer result")
					}
				}
			})
		}
	}
}

func TestIntelligenceModelQueuedSwitchAndLostReceipt(t *testing.T) {
	s, _ := intelligenceAPIFixture(t)
	p := createLegacyPlan(t, s, false)
	fake := &intelligenceFake{}
	s.Intelligence.provider = fake
	path := planPathFixture + "/" + p.ID
	body := fmt.Sprintf(`{"benchmark":"candy","request_id":"first-intent-fixture","model":%q}`, p.Model)
	first := request(s, "POST", path+"/run", body, "fixture-admin", s.PublicOrigin)
	var original IntelligenceRun
	if first.Code != 202 || json.Unmarshal(first.Body.Bytes(), &original) != nil {
		t.Fatal("manual enqueue")
	}
	edit := strings.Replace(modelEdit(t, p, newModelFixture), `"model_only":true,`, "", 1)
	if r := request(s, "PUT", path, edit, "fixture-admin", s.PublicOrigin); r.Code != 200 {
		t.Fatal("switch", r.Code)
	}
	s.Intelligence.tick()
	second := request(s, "POST", path+"/run", strings.Replace(body, p.Model, newModelFixture, 1), "fixture-admin", s.PublicOrigin)
	var duplicate IntelligenceRun
	if second.Code != 202 || json.Unmarshal(second.Body.Bytes(), &duplicate) != nil || duplicate.ID != original.ID || duplicate.Model != p.Model {
		t.Fatal("lost receipt did not return original intent")
	}
	enqueueIntelligence(t, s.Intelligence, p, "creative")
	s.Intelligence.tick()
	if len(fake.submissions) != 2 || fake.submissions[0].Model != oldModelFixture || fake.submissions[1].Model != newModelFixture {
		t.Fatal("model switch rewrote paid intent or leaked into a new one")
	}
}

func TestIntelligenceModelFailuresStayPrivate(t *testing.T) {
	for _, tc := range []struct {
		status    int
		raw, code string
	}{
		{400, `{"error":{"code":"unsupported_model","message":"private fixture"}}`, "model_unavailable"},
		{403, `{"message":"private fixture"}`, "test_access_denied"},
		{200, `{"id":"fixture_task","status":"failed","error":{"code":"model_not_allowed"}}`, "test_access_denied"},
		{200, `{"id":"fixture_task","status":"succeeded","model":"gpt-6-astra"}`, "model_mismatch"},
	} {
		svc, _, _, _ := intelligenceFixture(t)
		plan := seedIntelligencePlan(t, svc, false)
		run := enqueueIntelligence(t, svc, plan, "candy")
		posts := 0
		svc.provider = &intelligenceHTTPProvider{origin: testIntelligenceProviderOrigin, client: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
			posts++
			return reply(tc.status, tc.raw), nil
		})}}
		svc.keyUsageClient = &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) { return reply(200, "{}"), nil })}
		svc.tick()
		svc.tick()
		state := svc.Store.snapshot()
		got := state.Runs[run.ID].Run
		if posts != 1 || got.Model != newModelFixture || got.ErrorCode != tc.code || got.HasResult || state.Plans[plan.ID].Plan.KeyStatus != "active" {
			t.Fatal("failed request was retried, misclassified or changed key state", got.ErrorCode)
		}
		if tc.code == "model_mismatch" {
			if got.Status != "unknown" {
				t.Fatal("mismatched response was trusted")
			}
		} else if got.Status != "failed" || intelligenceRunView(got, nil, true)["error_code"] != tc.code {
			t.Fatal("missing admin diagnostic")
		}
		if intelligenceRunView(got, nil, false)["error_code"] != "test_failed" {
			t.Fatal("viewer saw private feedback")
		}
	}
}
