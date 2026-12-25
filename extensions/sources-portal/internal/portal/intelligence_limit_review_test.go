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

func limitReviewBody(t *testing.T, p IntelligencePlan) string {
	t.Helper()
	return strings.Replace(modelEdit(t, p, p.Model), `"model_only":true,`, "", 1)
}

// The native write completes but its response never reaches Portal.
func loseLimitReceipt(t *testing.T, s *Server, p IntelligencePlan) IntelligencePlan {
	t.Helper()
	transport := s.AuthClient.Transport
	s.AuthClient.Transport = roundTrip(func(req *http.Request) (*http.Response, error) {
		res, err := transport.RoundTrip(req)
		if req.Method == http.MethodPut {
			res.Body.Close()
			return nil, ErrTransport
		}
		return res, err
	})
	defer func() { s.AuthClient.Transport = transport }()
	p.DailyLimit /= 2
	got := request(s, "PUT", planPathFixture+"/"+p.ID, limitReviewBody(t, p), "fixture-admin", s.PublicOrigin)
	if got.Code != 409 || !strings.Contains(got.Body.String(), "key_limits_need_review") {
		t.Fatal("missing review marker", got.Code)
	}
	return s.Intelligence.Store.snapshot().Plans[p.ID].Plan
}

func TestIntelligenceLimitReviewSnapshot(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		t.Run(fmt.Sprintf("enabled=%t", enabled), func(t *testing.T) {
			s, n := intelligenceAPIFixture(t)
			p := createLegacyPlan(t, s, enabled)
			share := request(s, "PUT", intelligenceAPI+"settings", `{"revision":0,"viewer_access":"authenticated"}`, "fixture-admin", s.PublicOrigin)
			if share.Code != 200 {
				t.Fatal("share", share.Code)
			}
			read := func(endpoint, token string) map[string]any {
				t.Helper()
				r := request(s, "GET", intelligenceAPI+endpoint+"?model_aware=1", "", token, "")
				var out struct{ Plans []map[string]any }
				if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &out) != nil || len(out.Plans) != 1 {
					t.Fatal(endpoint, r.Code)
				}
				return out.Plans[0]
			}
			original := read("snapshot", "fixture-user")
			held := loseLimitReceipt(t, s, p)
			before := s.Intelligence.Store.snapshot()
			for _, token := range []string{"fixture-admin", "fixture-user"} {
				view := read("snapshot", token)
				if view["enabled"] != false {
					t.Error("frozen plan still reports enabled")
				}
				for _, field := range []string{"next_drawing_benchmark", "next_candy_at", "next_pelican_at", "limits_need_review", "limits_resume_required", "pending_limits", "key_status", "key_id", "owner_id", "quota", "daily_limit", "encrypted_key"} {
					if _, ok := view[field]; ok {
						t.Error("unexpected held-plan field", field)
					}
				}
			}
			settings := read("settings", "fixture-admin")
			if settings["enabled"] != enabled || settings["limits_need_review"] != true || held.Enabled != enabled ||
				!held.NextCandy.Equal(p.NextCandy) || !held.NextPelican.Equal(p.NextPelican) || !reflect.DeepEqual(before, s.Intelligence.Store.snapshot()) {
				t.Fatal("snapshot or settings changed the original plan")
			}
			r := request(s, "PUT", planPathFixture+"/"+p.ID, limitReviewBody(t, held), "fixture-admin", s.PublicOrigin)
			var checked IntelligencePlan
			if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &checked) != nil || checked.Enabled || checked.LimitsNeedReview || !checked.LimitsResumeRequired || n.updates != 1 {
				t.Fatal("reconciliation released execution", r.Code)
			}
			if view := read("snapshot", "fixture-user"); view["enabled"] != false || view["limits_resume_required"] != nil || view["next_drawing_benchmark"] != nil {
				t.Fatal("public view exposed resume state or announced work")
			}
			if original["enabled"] != enabled {
				t.Fatal("initial state")
			}
			if !enabled {
				return
			}
			checked.Enabled = true
			resume := request(s, "PUT", planPathFixture+"/"+p.ID, limitReviewBody(t, checked), "fixture-admin", s.PublicOrigin)
			if resume.Code != 200 || n.updates != 1 || read("snapshot", "fixture-user")["next_drawing_benchmark"] != original["next_drawing_benchmark"] {
				t.Fatal("explicit resume failed", resume.Code)
			}
		})
	}
}

func TestIntelligenceDriftedLimitMetadata(t *testing.T) {
	for _, quota := range []float64{10, 100001} {
		t.Run(fmt.Sprintf("quota=%g", quota), func(t *testing.T) {
			s, n := intelligenceAPIFixture(t)
			p := createLegacyPlan(t, s, true)
			path := planPathFixture + "/" + p.ID
			key := n.keys[p.KeyID]
			key.Quota = quota
			n.keys[p.KeyID] = key
			// No budget edit. A regular metadata edit reads back the native limits.
			p.Name += " edited"
			r := request(s, "PUT", path, limitReviewBody(t, p), "fixture-admin", s.PublicOrigin)
			if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &p) != nil || p.Quota != key.Quota {
				t.Fatal("drift setup", r.Code)
			}
			for _, mode := range []string{"switch", "hide", "pause", "switch while paused", "resume", "edit limits"} {
				next := p
				expected := 200
				body := ""
				switch mode {
				case "switch":
					body = modelEdit(t, p, newModelFixture)
				case "hide":
					next.Visibility = "admin"
				case "pause":
					next.Enabled = false
				case "switch while paused":
					body = modelEdit(t, p, oldModelFixture)
				case "resume":
					next.Enabled = true
					expected = 400
				case "edit limits":
					next.Quota++
					expected = 400
				}
				if body == "" {
					body = limitReviewBody(t, next)
				}
				r = request(s, "PUT", path, body, "fixture-admin", s.PublicOrigin)
				if r.Code != expected {
					t.Errorf("%s status %d, want %d", mode, r.Code, expected)
					continue
				}
				if expected == 200 {
					if json.Unmarshal(r.Body.Bytes(), &p) != nil || p.Enabled != next.Enabled || p.Quota != key.Quota || p.DailyLimit != key.DailyLimit ||
						mode == "switch" && p.Model != newModelFixture || mode == "switch while paused" && p.Model != oldModelFixture {
						t.Fatal(mode)
					}
				}
			}
			invalid := strings.Replace(intelligenceInputJSON(0, true), `"quota":200`, `"quota":10`, 1)
			if got := request(s, "POST", planPathFixture, invalid, "fixture-admin", s.PublicOrigin); got.Code != 400 {
				t.Error("invalid new limits accepted", got.Code)
			}
			if n.creates != 1 || n.updates != 0 || !reflect.DeepEqual(key, n.keys[p.KeyID]) {
				t.Fatal("rewrote native limits")
			}
		})
	}
}

func TestIntelligenceLimitReviewMissingKey(t *testing.T) {
	s, n := intelligenceAPIFixture(t)
	p := createLegacyPlan(t, s, true)
	run := enqueueIntelligence(t, s.Intelligence, p, "candy")
	held := loseLimitReceipt(t, s, p)
	path := planPathFixture + "/" + p.ID
	body := limitReviewBody(t, held)
	before := s.Intelligence.Store.snapshot()
	deletion := fmt.Sprintf(`{"revision":%d}`, held.Revision)
	if r := request(s, "DELETE", path, deletion, "fixture-admin", s.PublicOrigin); r.Code != 409 {
		t.Fatal("premature delete")
	}
	transport := s.AuthClient.Transport
	status, replyBody := 503, ""
	s.AuthClient.Transport = roundTrip(func(req *http.Request) (*http.Response, error) {
		if req.Method == "GET" && mainKeyPath.MatchString(req.URL.Path) {
			return reply(status, replyBody), nil
		}
		return transport.RoundTrip(req)
	})
	const missing = `{"code":404,"reason":"API_KEY_NOT_FOUND"}`
	for _, tc := range []struct {
		code int
		body string
	}{
		{503, missing}, {403, missing}, {404, ""}, {404, `{"code":404,"message":"API key not found"}`}, {404, `{"code":500,"reason":"API_KEY_NOT_FOUND"}`},
	} {
		status, replyBody = tc.code, tc.body
		res := request(s, "PUT", path, body, "fixture-admin", s.PublicOrigin)
		if res.Code == 200 || !reflect.DeepEqual(before, s.Intelligence.Store.snapshot()) {
			t.Fatal("ambiguous failure altered review state", tc.code)
		}
	}
	status, replyBody = 404, missing
	if got := request(s, "PUT", path, body, "fixture-user", s.PublicOrigin); got.Code != 403 {
		t.Fatal("member could resolve review")
	}
	r := request(s, "PUT", path, body, "fixture-admin", s.PublicOrigin)
	if r.Code != 200 {
		t.Fatalf("definitive missing key unable to reconcile, status %d", r.Code)
	}
	after := s.Intelligence.Store.snapshot()
	row := after.Plans[p.ID]
	if row.Plan.Enabled || row.Plan.KeyStatus != "key_unavailable" || row.Plan.LimitsNeedReview || row.Plan.Revision != held.Revision+1 {
		t.Fatal("missing key did not resolve to disabled")
	}
	want := cloneIntelligenceState(before)
	saved := want.Plans[p.ID]
	saved.Plan.Enabled, saved.Plan.LimitsNeedReview, saved.Plan.KeyStatus = false, false, "key_unavailable"
	saved.Plan.Revision, saved.Plan.UpdatedAt = row.Plan.Revision, row.Plan.UpdatedAt
	want.Plans[p.ID] = saved
	want.Revision++
	if !reflect.DeepEqual(after, want) || n.creates != 1 || n.updates != 1 {
		t.Fatal("recovery changed other fields or tasks")
	}
	if got := request(s, "PUT", path, body, "fixture-admin", s.PublicOrigin); got.Code != 409 {
		t.Fatal("stale reconciliation accepted")
	}
	if got := request(s, "POST", path+"/run", `{"benchmark":"pelican","request_id":"missing-key-attempt"}`, "fixture-admin", s.PublicOrigin); got.Code != 403 {
		t.Fatal("missing key accepted new manual intent", got.Code)
	}
	del := fmt.Sprintf(`{"revision":%d}`, row.Plan.Revision)
	if got := request(s, "DELETE", path, del, "fixture-admin", s.PublicOrigin); got.Code != 409 || !strings.Contains(got.Body.String(), "test_in_progress") {
		t.Fatal("active queue no longer protected")
	}
	fake := &intelligenceFake{}
	s.Intelligence.provider = fake
	s.Intelligence.tick()
	if fake.submits != 0 || s.Intelligence.Store.snapshot().Runs[run.ID].Run.Status != "failed" {
		t.Fatal("unusable key was submitted")
	}
	if got := request(s, "DELETE", path, del, "fixture-admin", s.PublicOrigin); got.Code != 200 || !strings.Contains(got.Body.String(), "archive_id") {
		t.Fatal("explicit archive unavailable", got.Code)
	}
	if !reflect.DeepEqual(s.Intelligence.Store.snapshot().Requests, before.Requests) || n.creates != 1 || n.updates != 1 {
		t.Fatal("history or key changed")
	}
}

func TestIntelligenceLimitReviewDelayedApply(t *testing.T) {
	s, n := intelligenceAPIFixture(t)
	p := createLegacyPlan(t, s, true)
	path := planPathFixture + "/" + p.ID
	queued := enqueueIntelligence(t, s.Intelligence, p, "candy")
	previous := n.keys[p.KeyID]
	var patch map[string]float64
	puts := 0
	transport := s.AuthClient.Transport
	s.AuthClient.Transport = roundTrip(func(req *http.Request) (*http.Response, error) {
		if req.Method == "PUT" {
			puts++
			if json.NewDecoder(req.Body).Decode(&patch) != nil {
				t.Fatal("bad limit patch")
			}
			return nil, ErrTransport
		}
		return transport.RoundTrip(req)
	})
	target := p
	target.DailyLimit /= 2
	target.Quota = 0
	if r := request(s, "PUT", path, limitReviewBody(t, target), "fixture-admin", s.PublicOrigin); r.Code != 409 || puts != 1 {
		t.Fatal("no hold", r.Code)
	}
	restart := func() *IntelligenceStore {
		t.Helper()
		store, err := OpenIntelligenceStore(s.Service.Store)
		if err != nil {
			t.Fatal(err)
		}
		s.Intelligence, err = NewIntelligenceService(store, s.SubOrigin, testIntelligenceProviderOrigin)
		if err != nil {
			t.Fatal(err)
		}
		s.Intelligence.provider = &intelligenceFake{}
		return store
	}
	store := restart()
	initial := store.snapshot()
	row := initial.Plans[p.ID]
	want := &intelligenceLimitIntent{Quota: &intelligenceLimitChange{Previous: p.Quota, Target: 0}, DailyLimit: &intelligenceLimitChange{Previous: p.DailyLimit, Target: target.DailyLimit}}
	if !reflect.DeepEqual(row.PendingLimits, want) || !row.Plan.Enabled || !row.Plan.LimitsNeedReview {
		t.Fatal("original and target limits not durable")
	}
	syncBody := limitReviewBody(t, row.Plan)
	checkStopped := func() {
		t.Helper()
		s.Intelligence.tick()
		if got := s.Intelligence.provider.(*intelligenceFake); got.submits != 0 || got.polls != 0 {
			t.Fatal("hold dispatched a job")
		}
		if store.snapshot().Runs[queued.ID].Run.Status != "queued" {
			t.Fatal("queued intent changed")
		}
		if r := request(s, "POST", path+"/run", `{"request_id":"resume-hold-fixture","benchmark":"pelican"}`, "fixture-admin", s.PublicOrigin); r.Code == 202 {
			t.Fatal("new manual intent accepted")
		}
	}
	observed := previous
	for _, partial := range []bool{false, true} {
		if partial {
			observed.DailyLimit = patch["rate_limit_1d"]
			n.keys[p.KeyID] = observed
		}
		r := request(s, "PUT", path, syncBody, "fixture-admin", s.PublicOrigin)
		if r.Code != 409 || !strings.Contains(r.Body.String(), "key_limits_need_review") || puts != 1 {
			t.Fatal("stale/partial read cleared review or retried write", r.Code)
		}
		checkStopped()
		if !reflect.DeepEqual(store.snapshot(), initial) {
			t.Fatal("incomplete review altered state")
		}
	}
	observed.Quota = patch["quota"]
	n.keys[p.KeyID] = observed
	r := request(s, "PUT", path, syncBody, "fixture-admin", s.PublicOrigin)
	if r.Code != 200 || puts != 1 {
		t.Fatal("complete target not accepted", r.Code)
	}
	store = restart()
	verified := store.snapshot().Plans[p.ID]
	if verified.Plan.LimitsNeedReview || !verified.Plan.LimitsResumeRequired || verified.Plan.Enabled || verified.Plan.Quota != 0 || verified.Plan.DailyLimit != target.DailyLimit || verified.PendingLimits != nil {
		t.Fatal("incorrect readback")
	}
	checkStopped()
	resume := verified.Plan
	resume.Enabled = true
	resumeBody := limitReviewBody(t, resume)
	if r := request(s, "PUT", path, resumeBody, "fixture-user", s.PublicOrigin); r.Code != 403 {
		t.Fatal("member resumed")
	}
	for _, change := range []string{"quota", "daily", "secret", "disabled", "other edit", "old client"} {
		key := observed
		body := resumeBody
		switch change {
		case "quota":
			key.Quota = previous.Quota
		case "daily":
			key.DailyLimit = previous.DailyLimit
		case "secret":
			key.Key += "changed"
		case "disabled":
			key.Status = "inactive"
		case "other edit":
			body = strings.Replace(body, "Codex fixture", "changed", 1)
		case "old client":
			body = strings.Replace(body, `"previous_model":"gpt-6-astra",`, "", 1)
		}
		n.keys[p.KeyID] = key
		r := request(s, "PUT", path, body, "fixture-admin", s.PublicOrigin)
		if (r.Code != 409 && r.Code != 403) || !reflect.DeepEqual(verified, store.snapshot().Plans[p.ID]) || puts != 1 {
			t.Fatal("unsafe resume", change, r.Code)
		}
		checkStopped()
	}
	n.keys[p.KeyID] = observed
	if r := request(s, "PUT", path, resumeBody, "fixture-admin", s.PublicOrigin); r.Code != 200 || puts != 1 {
		t.Fatal("owner could not resume", r.Code)
	}
	if final := store.snapshot().Plans[p.ID].Plan; !final.Enabled || final.limitsBlocked() {
		t.Fatal("resume not persisted")
	}
	s.Intelligence.tick()
	if got := s.Intelligence.provider.(*intelligenceFake); got.submits != 2 {
		t.Fatal("queued and due jobs not released once")
	}
}

func TestIntelligenceLimitReviewIncompleteNativeData(t *testing.T) {
	for _, phase := range []string{"get", "put", "sync"} {
		for _, field := range []string{"quota", "quota_used", "rate_limit_1d", "expires_at"} {
			for _, defect := range []string{"missing", "null", "negative"} {
				if field == "expires_at" && defect != "missing" {
					continue
				}
				t.Run(phase+"/"+field+"/"+defect, func(t *testing.T) {
					s, n := intelligenceAPIFixture(t)
					p := createLegacyPlan(t, s, true)
					path := planPathFixture + "/" + p.ID
					if phase == "sync" {
						p = loseLimitReceipt(t, s, p)
					}
					base := s.Intelligence.Store.snapshot()
					transport := s.AuthClient.Transport
					s.AuthClient.Transport = roundTrip(func(req *http.Request) (*http.Response, error) {
						res, err := transport.RoundTrip(req)
						if !mainKeyPath.MatchString(req.URL.Path) || (phase == "put") != (req.Method == "PUT") {
							return res, err
						}
						defer res.Body.Close()
						var envelope struct {
							Data map[string]any `json:"data"`
							Code int            `json:"code"`
						}
						if json.NewDecoder(res.Body).Decode(&envelope) != nil {
							t.Fatal("fixture response")
						}
						switch defect {
						case "missing":
							delete(envelope.Data, field)
						case "null":
							envelope.Data[field] = nil
						case "negative":
							envelope.Data[field] = -1
						}
						raw, _ := json.Marshal(envelope)
						return reply(200, string(raw)), nil
					})
					edited := p
					if phase != "sync" {
						edited.Quota = 0
					}
					r := request(s, "PUT", path, limitReviewBody(t, edited), "fixture-admin", s.PublicOrigin)
					after := s.Intelligence.Store.snapshot()
					if phase == "get" {
						if r.Code != 503 || n.updates != 0 || !reflect.DeepEqual(base, after) {
							t.Fatal("incomplete native GET affected plan", r.Code)
						}
					} else if r.Code != 409 || !after.Plans[p.ID].Plan.LimitsNeedReview || after.Plans[p.ID].Plan.Quota != p.Quota || n.updates != 1 {
						t.Fatal("incomplete receipt interpreted as unlimited", r.Code)
					}
				})
			}
		}
	}
}

func TestIntelligenceResumeAfterKeyRemoval(t *testing.T) {
	for _, phase := range []string{"empty", "queued", "running", "unknown"} {
		t.Run(phase, func(t *testing.T) {
			s, n := intelligenceAPIFixture(t)
			p := createLegacyPlan(t, s, true)
			svc := s.Intelligence
			now := time.Now().UTC()
			svc.now = func() time.Time { return now }
			var id string
			if phase != "empty" {
				id = enqueueIntelligence(t, svc, p, "candy").ID
				if phase != "queued" {
					if err := svc.Store.change(func(st *intelligenceState) error {
						row := st.Runs[id]
						row.Run.Status = phase
						row.Deadline = now.Add(time.Minute)
						if phase == "running" {
							row.RemoteID = "synthetic-accepted"
						}
						st.Runs[id] = row
						return nil
					}); err != nil {
						t.Fatal(err)
					}
				}
			}
			held := loseLimitReceipt(t, s, p)
			path := planPathFixture + "/" + p.ID
			res := request(s, "PUT", path, limitReviewBody(t, held), "fixture-admin", s.PublicOrigin)
			var checked IntelligencePlan
			if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &checked) != nil || checked.Enabled || !checked.LimitsResumeRequired {
				t.Fatal("expected verified, paused plan")
			}
			before := svc.Store.snapshot()
			checked.Enabled = true
			body := limitReviewBody(t, checked)
			transport := s.AuthClient.Transport
			reads := 0
			s.AuthClient.Transport = roundTrip(func(req *http.Request) (*http.Response, error) {
				if req.Method != "GET" {
					t.Fatalf("unexpected Main write %s", req.Method)
				}
				if mainKeyPath.MatchString(req.URL.Path) {
					reads++
					return reply(404, `{"code":404,"reason":"API_KEY_NOT_FOUND"}`), nil
				}
				return transport.RoundTrip(req)
			})
			got := request(s, "PUT", path, body, "fixture-admin", s.PublicOrigin)
			if got.Code != 403 || !strings.Contains(got.Body.String(), "monitor_key_unavailable") {
				t.Fatalf("expected explicit resume failure, got %d", got.Code)
			}
			want := cloneIntelligenceState(before)
			row := want.Plans[p.ID]
			row.Plan.LimitsResumeRequired = false
			row.Plan.KeyStatus = "key_unavailable"
			row.Plan.Revision++
			row.Plan.UpdatedAt = now
			want.Plans[p.ID] = row
			want.Revision++
			if !reflect.DeepEqual(want, svc.Store.snapshot()) {
				t.Fatal("unexpected change to credentials, schedule, history or request index")
			}
			if replay := request(s, "PUT", path, body, "fixture-admin", s.PublicOrigin); replay.Code != 409 || reads != 1 || !reflect.DeepEqual(want, svc.Store.snapshot()) {
				t.Fatal("stale resume was reapplied")
			}
			store, err := OpenIntelligenceStore(s.Service.Store)
			if err != nil || !reflect.DeepEqual(want, store.snapshot()) {
				t.Fatal("missing state did not survive reopen", err)
			}
			svc.Store = store
			fake := &intelligenceFake{}
			svc.provider = fake
			svc.tick()
			svc.tick()
			after := store.snapshot()
			if !reflect.DeepEqual(before.Requests, after.Requests) || fake.submits != 0 || n.creates != 1 || n.updates != 1 {
				t.Fatal("recovery replayed an intent or changed a key")
			}
			if phase == "queued" {
				run := after.Runs[id].Run
				if run.Status != "failed" || run.ErrorCode != "test_paused" {
					t.Fatal("unsubmitted queue still blocks archive")
				}
			}
			if phase == "running" && (fake.polls != 1 || after.Runs[id].RemoteID != "synthetic-accepted" || after.Runs[id].Run.Status != "running") {
				t.Fatal("accepted work did not continue by lookup only")
			}
			if phase == "unknown" && !reflect.DeepEqual(before.Runs[id], after.Runs[id]) {
				t.Fatal("unknown task changed")
			}
			del := fmt.Sprintf(`{"revision":%d}`, row.Plan.Revision)
			r := request(s, "DELETE", path, del, "fixture-admin", s.PublicOrigin)
			if phase == "running" || phase == "unknown" {
				if r.Code != 409 || !strings.Contains(r.Body.String(), "test_in_progress") {
					t.Fatal("unresolved work no longer protected")
				}
			} else if r.Code != 200 || !strings.Contains(r.Body.String(), "archive_id") {
				t.Fatal("explicit archive blocked", r.Code)
			}
			if !reflect.DeepEqual(after.Runs, store.snapshot().Runs) || !reflect.DeepEqual(before.Requests, store.snapshot().Requests) {
				t.Fatal("archive lost evidence")
			}
			t.Logf("resume=%d archive=%d detector POST=%d GET=%d Main writes after review=0", got.Code, r.Code, fake.submits, fake.polls)
		})
	}
}

func TestIntelligenceResumeMissingKeyRequiresProof(t *testing.T) {
	s, _ := intelligenceAPIFixture(t)
	p := createLegacyPlan(t, s, true)
	held := loseLimitReceipt(t, s, p)
	path := planPathFixture + "/" + p.ID
	res := request(s, "PUT", path, limitReviewBody(t, held), "fixture-admin", s.PublicOrigin)
	var checked IntelligencePlan
	if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &checked) != nil || !checked.LimitsResumeRequired {
		t.Fatal("review failed")
	}
	checked.Enabled = true
	body := limitReviewBody(t, checked)
	before := s.Intelligence.Store.snapshot()
	const missing = `{"code":404,"reason":"API_KEY_NOT_FOUND"}`
	transport := s.AuthClient.Transport
	status, raw, reads := 404, missing, 0
	s.AuthClient.Transport = roundTrip(func(req *http.Request) (*http.Response, error) {
		if req.Method != "GET" {
			t.Fatal("unexpected Main write")
		}
		if req.Header.Get("Authorization") == "Bearer fixture-other" {
			return reply(200, `{"code":0,"data":{"id":99,"role":"admin","status":"active"}}`), nil
		}
		if mainKeyPath.MatchString(req.URL.Path) {
			reads++
			if status == 0 {
				return nil, ErrTransport
			}
			return reply(status, raw), nil
		}
		return transport.RoundTrip(req)
	})
	reject := func(token, payload string, want int) {
		t.Helper()
		got := request(s, "PUT", path, payload, token, s.PublicOrigin)
		if got.Code != want || !reflect.DeepEqual(before, s.Intelligence.Store.snapshot()) {
			t.Fatalf("expected rejection %d without mutation, got %d", want, got.Code)
		}
	}
	reject("fixture-user", body, 403)
	reject("fixture-other", body, 403)
	reject("fixture-admin", limitReviewBody(t, held), 409)
	checked.Enabled = false
	reject("fixture-admin", limitReviewBody(t, checked), 409)
	if reads != 0 {
		t.Fatal("read a key before authorizing a current owner resume")
	}
	for _, tc := range []struct {
		code    int
		payload string
		want    int
	}{
		{404, "", 404}, {404, `{"code":404,"message":"API key not found"}`, 404},
		{404, `{"code":500,"reason":"API_KEY_NOT_FOUND"}`, 404}, {403, missing, 403}, {409, missing, 409}, {503, missing, 503}, {0, "", 503},
	} {
		status, raw = tc.code, tc.payload
		reject("fixture-admin", body, tc.want)
	}
	status, raw = 404, missing
	s.Intelligence.Store.writer = func(string, any) error { return ErrPersistenceUncertain }
	reject("fixture-admin", body, 503)
}
