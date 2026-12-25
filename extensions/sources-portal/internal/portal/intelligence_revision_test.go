package portal

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
)

const intelligenceAPI = "/api/intelligence-tests/"

func TestIntelligenceRevisionLegacyReadersAndIntent(t *testing.T) {
	s, _ := intelligenceAPIFixture(t)
	p := createLegacyPlan(t, s, false)
	path := planPathFixture + "/" + p.ID
	first := `{"benchmark":"candy","request_id":"manual-intent-fixture"}`
	original := request(s, "POST", path+"/run", first, "fixture-admin", s.PublicOrigin)
	if original.Code != 202 {
		t.Fatal("legacy request", original.Code)
	}
	if got := request(s, "PUT", path, modelEdit(t, p, newModelFixture), "fixture-admin", s.PublicOrigin); got.Code != 200 {
		t.Fatal(got.Code)
	}
	for _, route := range []string{"snapshot", "settings"} {
		for _, flag := range []string{"", "?model_aware=0", "?model_aware=1"} {
			got := request(s, "GET", intelligenceAPI+route+flag, "", "fixture-admin", "")
			if flag == "?model_aware=1" {
				if got.Code != 200 || !strings.Contains(got.Body.String(), `"model_guard":false`) {
					t.Errorf("missing aware %s", route)
				}
			} else if got.Code != 409 || !strings.Contains(got.Body.String(), "model_refresh_required") || strings.Contains(got.Body.String(), p.ID) {
				t.Errorf("unsafe legacy %s read %d", route, got.Code)
			}
		}
	}
	if r := request(s, "POST", path+"/run", first, "fixture-admin", s.PublicOrigin); r.Code != 202 || r.Body.String() != original.Body.String() {
		t.Fatal("lost receipt")
	}
	for i, fragment := range []string{"", `,"model":""`, `,"model":null`, `,"model":"gpt-6-astra"`} {
		body := fmt.Sprintf(`{"benchmark":"creative","request_id":"another-intent-fixture-%d"%s}`, i, fragment)
		if got := request(s, "POST", path+"/run", body, "fixture-admin", s.PublicOrigin); got.Code != 409 || !strings.Contains(got.Body.String(), "settings_changed") {
			t.Errorf("legacy intent %d: %d", i, got.Code)
		}
	}
	if len(s.Intelligence.Store.snapshot().Runs) != 1 {
		t.Error("mismatched paid intent enqueued")
	}
	before := s.Intelligence.Store.snapshot()
	for _, tc := range []struct {
		token, body string
		want        int
	}{
		{"fixture-admin", first, 200},
		{"fixture-admin", strings.Replace(first, "}", `,"model":"gpt-6.3-astra"}`, 1), 409},
		{"fixture-user", first, 403}, {"", first, 401},
		{"fixture-admin", strings.Replace(first, "candy", "creative", 1), 404},
		{"fixture-admin", strings.Replace(first, "manual", "absent", 1), 404},
	} {
		got := request(s, "POST", path+"/run/lookup", tc.body, tc.token, s.PublicOrigin)
		if got.Code != tc.want || (tc.want == 200 && got.Body.String() != original.Body.String()) {
			t.Errorf("lookup: want %d got %d", tc.want, got.Code)
		}
	}
	s.Intelligence.now = func() time.Time { return time.Now().Add(8 * 24 * time.Hour) }
	if got := request(s, "POST", path+"/run/lookup", first, "fixture-admin", s.PublicOrigin); got.Code != 404 {
		t.Error("expired intent")
	}
	if !reflect.DeepEqual(before, s.Intelligence.Store.snapshot()) {
		t.Fatal("lookup wrote state")
	}
}

func TestIntelligenceRevisionUnknownAndRemoteID(t *testing.T) {
	for _, status := range []int{408, 202} {
		s, _ := intelligenceAPIFixture(t)
		p := createLegacyPlan(t, s, true)
		svc := s.Intelligence
		now := time.Now().UTC()
		svc.now = func() time.Time { return now }
		if err := svc.Store.change(func(st *intelligenceState) error {
			row := st.Plans[p.ID]
			row.Plan.NextPelican = now.Add(time.Hour)
			st.Plans[p.ID] = row
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		posts := 0
		svc.provider = &intelligenceHTTPProvider{origin: testIntelligenceProviderOrigin, client: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
			posts++
			return reply(status, `{"id":"private_job_fixture","model":"gpt-6.3-astra","status":"running"}`), nil
		})}}
		svc.keyUsageClient = &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) { return reply(200, "{}"), nil })}
		first := enqueueIntelligence(t, svc, p, "candy")
		svc.tick()
		store, err := OpenIntelligenceStore(s.Service.Store)
		if err != nil {
			t.Fatal(err)
		}
		next, err := NewIntelligenceService(store, s.SubOrigin, testIntelligenceProviderOrigin)
		if err != nil {
			t.Fatal(err)
		}
		s.Intelligence = next
		next.provider, next.now, next.keyUsageClient = svc.provider, svc.now, svc.keyUsageClient
		now = now.Add(2 * time.Second)
		next.tick()
		row := store.snapshot().Runs[first.ID]
		if posts != 1 || row.Run.Status != "unknown" || !row.Deadline.After(now) || row.Run.HasResult || status == 202 && row.RemoteID != "private_job_fixture" {
			t.Errorf("%d status=%s posts=%d remote ID retained=%t", status, row.Run.Status, posts, row.RemoteID != "")
		}
		res := request(s, "GET", intelligenceAPI+"snapshot?model_aware=1", "", "fixture-admin", "")
		if res.Code != 200 || strings.Contains(res.Body.String(), "private_job_fixture") {
			t.Fatal("private ID escaped")
		}
	}
}

func TestIntelligenceRevisionBlankDrawing(t *testing.T) {
	for _, kind := range []string{"pelican", "creative"} {
		svc, f, _, now := intelligenceFixture(t)
		p := seedIntelligencePlan(t, svc, false)
		run := enqueueIntelligence(t, svc, p, kind)
		svc.tick()
		f.result.Status = "succeeded"
		f.result.Result.HTML = " \t\n"
		f.result.Assessment.Quality = "normal"
		*now = now.Add(6 * time.Second)
		svc.tick()
		stored := svc.Store.snapshot().Runs[run.ID].Run
		if stored.Verdict != "unknown" || stored.HasHTML {
			t.Errorf("%s empty result became artwork", kind)
		}
		if err := svc.Store.change(func(st *intelligenceState) error {
			r := st.Runs[run.ID]
			r.Run.HasHTML = true
			st.Runs[run.ID] = r
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		before := svc.Store.snapshot()
		_, _, rows, err := svc.Store.viewerSnapshot(true)
		if err != nil || len(rows) != 1 || rows[0]["verdict"] != "unknown" || rows[0]["has_html"] != false {
			t.Error("historical empty preview in snapshot")
		}
		detail, result, err := svc.Store.resultView(run.ID, true)
		if err != nil || detail["verdict"] != "unknown" || detail["has_html"] != false || result.HTML != "" {
			t.Error("historical empty preview in detail")
		}
		if !reflect.DeepEqual(before, svc.Store.snapshot()) {
			t.Error("view mutated history")
		}
	}
}

func TestIntelligenceRevisionFrozenFields(t *testing.T) {
	s, n := intelligenceAPIFixture(t)
	n.groups[0].Name = " fixture "
	in := strings.Replace(intelligenceInputJSON(0, false), "Codex fixture", "", 1)
	in = strings.Replace(in, `"candy_interval_seconds":300`, `"candy_interval_seconds":61`, 1)
	var p IntelligencePlan
	r := request(s, "POST", planPathFixture, in, "fixture-admin", s.PublicOrigin)
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &p) != nil || p.Name != n.groups[0].Name {
		t.Fatal("legacy name setup")
	}
	path := planPathFixture + "/" + p.ID
	body := modelEdit(t, p, newModelFixture)
	r = request(s, "PUT", path, body, "fixture-admin", s.PublicOrigin)
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &p) != nil || p.CandySeconds != 61 || p.Name != n.groups[0].Name {
		t.Errorf("exact model-only edit %d", r.Code)
	}
	s, _ = intelligenceAPIFixture(t)
	p = createLegacyPlan(t, s, false)
	body = strings.Replace(modelEdit(t, p, newModelFixture), `"expires_in_days":0`, `"expires_in_days":1`, 1)
	if r := request(s, "PUT", planPathFixture+"/"+p.ID, body, "fixture-admin", s.PublicOrigin); r.Code != 409 {
		t.Errorf("expiry accepted: %d", r.Code)
	}
}

func TestIntelligenceRevisionCombinedEdit(t *testing.T) {
	for _, mode := range []string{"metadata", "disabled", "drifted", "exhausted"} {
		s, n := intelligenceAPIFixture(t)
		p := createLegacyPlan(t, s, true)
		key := n.keys[p.KeyID]
		key.DailyLimit /= 2
		key.Quota /= 2
		if mode == "disabled" {
			key.Status = "inactive"
		}
		if mode == "exhausted" {
			key.QuotaUsed = key.Quota
		}
		n.keys[p.KeyID] = key
		body := strings.Replace(modelEdit(t, p, newModelFixture), `"model_only":true`, `"model_only":false`, 1)
		body = strings.Replace(body, "authenticated", "admin", 1)
		if mode == "drifted" {
			body = strings.Replace(body, `"quota":200`, `"quota":201`, 1)
		}
		r := request(s, "PUT", planPathFixture+"/"+p.ID, body, "fixture-admin", s.PublicOrigin)
		want := map[string]int{"metadata": 200, "drifted": 409, "disabled": 403, "exhausted": 403}[mode]
		if r.Code != want || n.updates != 0 || !reflect.DeepEqual(key, n.keys[p.KeyID]) {
			t.Errorf("%s status=%d native writes=%d", mode, r.Code, n.updates)
		}
	}
}

func TestIntelligenceGuardAcrossWorkerAndAdministration(t *testing.T) {
	s, native := guardedIntelligenceFixture(t)
	svc := s.Intelligence
	now := time.Now().UTC()
	svc.now = func() time.Time { return now }
	fake := &intelligenceFake{}
	svc.provider = fake
	// A legacy automatic plan was already overdue. Its manual drawing has a
	// remote ID. Only a GET may run for that drawing after the handoff.
	p := seedIntelligencePlan(t, svc, true)
	firstID := randomID()
	op := "manual-guard-receipt"
	hash := intelligenceRequestHash(p.ID, "creative", op)
	body := fmt.Sprintf(`{"benchmark":"creative","request_id":%q}`, op)
	if err := svc.Store.change(func(st *intelligenceState) error {
		rec := st.Plans[p.ID]
		rec.Plan.Model = oldModelFixture
		rec.Plan.NextCandy = now.Add(-time.Hour)
		rec.Plan.NextPelican = now.Add(time.Hour)
		st.Plans[p.ID] = rec
		p = rec.Plan
		st.Runs[firstID] = intelligenceRunRecord{Run: IntelligenceRun{ID: firstID, PlanID: p.ID, Benchmark: "creative", Model: p.Model, Status: "running", Trigger: "manual", StartedAt: now}, RequestHash: hash, RemoteID: "guarded_remote", Deadline: now.Add(time.Hour)}
		st.Requests[hash] = intelligenceRequest{RunID: firstID, At: now}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	path := planPathFixture + "/" + p.ID
	lookup := func(want int) {
		t.Helper()
		r := request(s, "POST", path+"/run/lookup", body, "fixture-admin", s.PublicOrigin)
		if r.Code != want || strings.Contains(r.Body.String(), "guarded_remote") {
			t.Fatal("lookup", r.Code)
		}
	}
	before := svc.Store.snapshot()
	lookup(200)
	for _, tc := range []struct{ method, path, body string }{
		{"POST", planPathFixture, intelligenceInputJSON(0, false)},
		{"POST", planPathFixture, strings.Replace(intelligenceInputJSON(0, false), oldModelFixture, newModelFixture, 1)},
		{"POST", path + "/run", strings.Replace(body, "manual-guard-receipt", "manual-guard-new-job", 1)},
		{"PUT", path, modelEdit(t, p, newModelFixture)},
		{"PUT", path, strings.Replace(intelligenceInputJSON(p.Revision, true), `"quota":200`, `"quota":100`, 1)},
		{"DELETE", path, `{"revision":1}`},
		{"POST", path + "/clear-history", "{}"},
		{"PUT", intelligenceAPI + "settings", `{"revision":0,"viewer_access":"authenticated"}`},
		{"PUT", intelligenceAPI + "order", "{}"},
	} {
		r := request(s, tc.method, tc.path, tc.body, "fixture-admin", s.PublicOrigin)
		if r.Code != 409 || !strings.Contains(r.Body.String(), "model_guard_active") {
			t.Errorf("%s %s status %d", tc.method, tc.path, r.Code)
		}
	}
	for _, kind := range []string{"snapshot", "settings"} {
		r := request(s, "GET", intelligenceAPI+kind+"?model_aware=1", "", "fixture-admin", "")
		if r.Code != 200 || !strings.Contains(r.Body.String(), `"model_guard":true`) {
			t.Fatal("guard not advertised", kind)
		}
	}
	if r := request(s, "PUT", path, "{}", "fixture-user", s.PublicOrigin); r.Code != 403 {
		t.Fatal("guard bypassed authentication")
	}
	svc.tick()
	if !reflect.DeepEqual(before, svc.Store.snapshot()) || fake.polls != 0 || fake.submits != 0 || native.updates != 0 || native.creates != 0 {
		t.Fatal("guarded work mutated state or contacted a provider")
	}
	store, err := OpenIntelligenceStore(s.Service.Store)
	if err != nil {
		t.Fatal(err)
	}
	svc, err = NewIntelligenceService(store, s.SubOrigin, testIntelligenceProviderOrigin)
	if err != nil {
		t.Fatal(err)
	}
	s.Intelligence = svc
	svc.provider = fake
	svc.now = func() time.Time { return now }
	svc.tick()
	if !reflect.DeepEqual(before, store.snapshot()) || !store.ModelGuard() {
		t.Fatal("restart released guard")
	}
	for range 2 {
		if err := svc.EnableModelSelection(); err != nil {
			t.Fatal(err)
		}
	}
	after := store.snapshot()
	if after.Version != 2 || after.Revision != before.Revision+1 || !after.ModelSelection {
		t.Fatal("activation was not idempotent")
	}
	lookup(200)
	if !reflect.DeepEqual(after, store.snapshot()) {
		t.Fatal("lookup mutated v2")
	}
	svc.tick()
	svc.tick()
	final := store.snapshot()
	if fake.polls != 1 || fake.submits != 1 || fake.submissions[0].Model != oldModelFixture || len(final.Runs) != 2 || !final.Plans[p.ID].Plan.NextCandy.Equal(now.Add(time.Duration(p.CandySeconds)*time.Second)) {
		t.Fatal("release replayed a paid intent or backfilled missed intervals")
	}
}

func TestIntelligenceGuardActivationFailure(t *testing.T) {
	for _, committed := range []bool{true, false} {
		s, _ := guardedIntelligenceFixture(t)
		svc := s.Intelligence
		svc.Store.writer = func(path string, v any) error {
			if committed {
				return writeJSONAtomicWithSync(path, v, func(string) error { return ErrPersistenceUncertain })
			}
			return ErrPersistenceUncertain
		}
		if svc.EnableModelSelection() == nil || !svc.Store.ModelGuard() || svc.Store.healthy() {
			t.Fatal("activation failed open")
		}
		disk, err := OpenIntelligenceStore(s.Service.Store)
		if err != nil || disk.ModelGuard() == committed {
			t.Fatal("restart did not honor atomic state", err)
		}
	}
}

func TestIntelligenceRevisionOnlyExplicitLimits(t *testing.T) {
	for _, field := range []string{"quota", "rate_limit_1d"} {
		s, n := intelligenceAPIFixture(t)
		p := createLegacyPlan(t, s, true)
		key := n.keys[p.KeyID]
		changed := p
		if field == "quota" {
			key.DailyLimit /= 2
			changed.Quota++
		} else {
			key.Quota /= 2
			changed.DailyLimit++
		}
		n.keys[p.KeyID] = key
		body := strings.Replace(modelEdit(t, changed, newModelFixture), `"model_only":true`, `"model_only":false`, 1)
		r := request(s, "PUT", planPathFixture+"/"+p.ID, body, "fixture-admin", s.PublicOrigin)
		got := n.keys[p.KeyID]
		saved := s.Intelligence.Store.snapshot().Plans[p.ID].Plan
		if r.Code != 200 || len(n.lastUpdate) != 1 || n.lastUpdate[field] == 0 || n.updates != 1 || saved.Model != newModelFixture || saved.LimitsNeedReview || saved.Revision != p.Revision+2 || saved.DailyLimit != got.DailyLimit || saved.Quota != got.Quota {
			t.Fatal("unexpected limit edit", field, r.Code)
		}
		if field == "quota" && got.DailyLimit != key.DailyLimit || field == "rate_limit_1d" && got.Quota != key.Quota {
			t.Fatal("overwrote a newer, untouched field")
		}
	}
}

func TestIntelligenceRevisionNativeLimitRecovery(t *testing.T) {
	for _, failure := range []string{"prepare", "response", "final", "directory-sync"} {
		t.Run(failure, func(t *testing.T) {
			s, n := intelligenceAPIFixture(t)
			p := createLegacyPlan(t, s, true)
			svc := s.Intelligence
			path := planPathFixture + "/" + p.ID
			body := strings.Replace(intelligenceInputJSON(p.Revision, true), `"daily_limit":20`, `"daily_limit":10`, 1)
			body = strings.Replace(body, p.Model, newModelFixture, 1)
			writes := 0
			svc.Store.writer = func(path string, v any) error {
				writes++
				if failure == "prepare" || failure == "final" && writes == 2 {
					return ErrPersistenceUncertain
				}
				if failure == "directory-sync" && writes == 2 {
					return writeJSONAtomicWithSync(path, v, func(string) error { return ErrPersistenceUncertain })
				}
				return writeJSONAtomic(path, v)
			}
			transport := s.AuthClient.Transport
			s.AuthClient.Transport = roundTrip(func(req *http.Request) (*http.Response, error) {
				res, err := transport.RoundTrip(req)
				if req.Method == "PUT" && failure == "response" {
					res.Body.Close()
					return nil, ErrTransport
				}
				return res, err
			})
			r := request(s, "PUT", path, body, "fixture-admin", s.PublicOrigin)
			if failure == "prepare" {
				if r.Code != 503 || n.updates != 0 {
					t.Fatal("PUT before durable intent", r.Code)
				}
				return
			}
			if r.Code != 409 || !strings.Contains(r.Body.String(), "key_limits_need_review") || n.updates != 1 {
				t.Fatal("lost error or double write", r.Code)
			}
			store, err := OpenIntelligenceStore(s.Service.Store)
			if err != nil {
				t.Fatal(err)
			}
			svc, err = NewIntelligenceService(store, s.SubOrigin, testIntelligenceProviderOrigin)
			if err != nil {
				t.Fatal(err)
			}
			s.Intelligence = svc
			readback := store.snapshot().Plans[p.ID].Plan
			if failure == "directory-sync" {
				if readback.LimitsNeedReview || readback.Model != newModelFixture || readback.DailyLimit != 10 {
					t.Fatal("committed write not recovered")
				}
				return
			}
			if !readback.LimitsNeedReview || readback.Model != p.Model || readback.Revision != p.Revision+1 || readback.DailyLimit != p.DailyLimit {
				t.Fatal("lost recovery marker or prematurely applied other fields")
			}
			fake := &intelligenceFake{}
			svc.provider = fake
			svc.tick()
			if _, err := svc.Enqueue(p.ID, "candy", "manual-during-review", true); err != errLimitsReview || fake.submits != 0 {
				t.Fatal("unresolved limit update permitted new work")
			}
			if got := request(s, "PUT", path, body, "fixture-admin", s.PublicOrigin); got.Code != 409 {
				t.Fatal("stale retry accepted")
			}
			if got := request(s, "PUT", path, modelEdit(t, readback, newModelFixture), "fixture-admin", s.PublicOrigin); got.Code != 409 {
				t.Fatal("review accepted other changes")
			}
			syncBody := strings.Replace(modelEdit(t, readback, readback.Model), `"model_only":true,`, "", 1)
			got := request(s, "PUT", path, syncBody, "fixture-admin", s.PublicOrigin)
			synced := store.snapshot().Plans[p.ID].Plan
			if got.Code != 200 || synced.Revision != readback.Revision+1 || synced.LimitsNeedReview || synced.Model != p.Model || synced.DailyLimit != 10 || n.updates != 1 {
				t.Fatal("GET-only reconciliation failed", got.Code)
			}
		})
	}
}

func TestIntelligenceRevisionLookupRejectsUnrelatedAndPruned(t *testing.T) {
	s, _ := intelligenceAPIFixture(t)
	p := createLegacyPlan(t, s, true)
	path := planPathFixture + "/" + p.ID + "/run/lookup"
	svc := s.Intelligence
	fake := &intelligenceFake{}
	svc.provider = fake
	requestID := "known-scheduled-request"
	run, err := svc.Enqueue(p.ID, "candy", requestID, false)
	if err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"benchmark":"candy","request_id":%q}`, requestID)
	check := func(want int) {
		t.Helper()
		before := svc.Store.snapshot()
		for range 2 {
			r := request(s, "POST", path, body, "fixture-admin", s.PublicOrigin)
			if r.Code != want || !reflect.DeepEqual(before, svc.Store.snapshot()) || fake.submits != 0 || fake.polls != 0 {
				t.Fatalf("lookup returned %d, expected %d without side effects", r.Code, want)
			}
		}
	}
	check(409)
	if err := svc.Store.change(func(st *intelligenceState) error {
		row := st.Runs[run.ID]
		row.Run.Trigger = "manual"
		row.Run.PlanID = randomID()
		st.Runs[run.ID] = row
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	check(409)
	if err := svc.Store.change(func(st *intelligenceState) error { delete(st.Runs, run.ID); return nil }); err != nil {
		t.Fatal(err)
	}
	check(404)
}

func TestIntelligenceRevisionLegacyReadScope(t *testing.T) {
	s, _ := intelligenceAPIFixture(t)
	p := createLegacyPlan(t, s, false)
	if err := s.Intelligence.Store.change(func(st *intelligenceState) error {
		st.ViewerPolicy = &intelligenceViewerPolicy{Version: 1, Access: "authenticated"}
		hidden := p
		hidden.ID, hidden.Visibility, hidden.Model = randomID(), "admin", newModelFixture
		st.Plans[hidden.ID] = intelligencePlanRecord{Plan: hidden}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	path := intelligenceAPI + "snapshot"
	if got := request(s, "GET", path, "", "fixture-user", ""); got.Code != 200 || strings.Contains(got.Body.String(), newModelFixture) {
		t.Fatal("private plan affected legacy viewer")
	}
	if err := s.Intelligence.Store.change(func(st *intelligenceState) error {
		id := randomID()
		st.Runs[id] = intelligenceRunRecord{Run: IntelligenceRun{ID: id, PlanID: p.ID, Model: newModelFixture, Benchmark: "candy", Status: "succeeded", Verdict: "passed"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if got := request(s, "GET", path, "", "fixture-user", ""); got.Code != 409 || strings.Contains(got.Body.String(), newModelFixture) {
		t.Fatal("mixed history leaked to old client")
	}
	if got := request(s, "GET", path+"?model_aware=1", "", "fixture-user", ""); got.Code != 200 || !strings.Contains(got.Body.String(), newModelFixture) {
		t.Fatal("aware client could not see history")
	}
}
