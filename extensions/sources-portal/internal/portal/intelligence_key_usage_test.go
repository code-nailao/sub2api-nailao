package portal

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestIntelligenceScheduleUsesOnlyMainKeyEvidence(t *testing.T) {
	const mainActive = `{"mode":"quota_limited","status":"active","quota":{"limit":200,"used":12}}`
	const mainSpent = `{"mode":"quota_limited","status":"active","quota":{"limit":200,"used":200}}`
	const remoteFailure = `{"id":"fixture_task_123","status":"failed","candy":{"error":"限额不足 sk-private-upstream"}}`
	for _, tc := range []struct {
		name                string
		remoteStatus        int
		remoteBody          string
		poll                bool
		mainStatus          int
		mainBody            string
		editWhileReadingKey bool
		wantCode            string
		wantKeyStatus       string
		wantUnknown         bool
		wantPeriodDelay     bool
	}{
		{name: "RPM in failed task", remoteStatus: 200, remoteBody: `{"id":"fixture_task_123","status":"failed","error":{"code":"rate_limit_exceeded","message":"RPM 限额"}}`, poll: true, mainStatus: 200, mainBody: mainActive, wantCode: "test_failed"},
		{name: "upstream quota in failed task", remoteStatus: 200, remoteBody: remoteFailure, poll: true, mainStatus: 200, mainBody: mainActive, wantCode: "test_failed"},
		{name: "provider HTTP rate limit", remoteStatus: 429, remoteBody: `{"error":{"code":"quota_exceeded"}}`, mainStatus: 200, mainBody: mainActive, wantCode: "test_service_busy"},
		{name: "ambiguous reason and Main unavailable", remoteStatus: 400, remoteBody: `{"error":"invalid_api_key or quota_limit"}`, mainStatus: 503, mainBody: `{"code":"API_KEY_DISABLED"}`, wantCode: "test_failed"},
		{name: "other Main auth failure", remoteStatus: 400, mainStatus: 401, mainBody: `{"code":"USER_INACTIVE","message":"API_KEY_DISABLED"}`, wantCode: "test_failed"},
		{name: "temporary provider failure after POST", remoteStatus: 503, remoteBody: `{"error":"quota_exhausted"}`, mainStatus: 200, mainBody: mainSpent, wantCode: "test_service_busy", wantUnknown: true},
		{name: "confirmed disabled", remoteStatus: 400, mainStatus: 401, mainBody: `{"code":"API_KEY_DISABLED","message":"sk-private-main"}`, wantCode: "key_disabled", wantKeyStatus: "inactive"},
		{name: "confirmed missing", remoteStatus: 400, mainStatus: 401, mainBody: `{"code":"INVALID_API_KEY"}`, wantCode: "key_unavailable", wantKeyStatus: "key_unavailable"},
		{name: "confirmed expiry", remoteStatus: 200, remoteBody: remoteFailure, poll: true, mainStatus: 200, mainBody: `{"mode":"quota_limited","status":"active","expires_at":"2026-10-16T00:00:00Z"}`, wantCode: "key_expired", wantKeyStatus: "expired"},
		{name: "confirmed total quota", remoteStatus: 200, remoteBody: remoteFailure, poll: true, mainStatus: 200, mainBody: mainSpent, wantCode: "key_total_limit", wantKeyStatus: "quota_exhausted"},
		{name: "daily quota resets", remoteStatus: 400, mainStatus: 200, mainBody: `{"mode":"quota_limited","status":"active","rate_limits":[{"window":"5h","limit":20,"used":20,"reset_at":"2026-10-17T00:15:00Z"},{"window":"1d","limit":20,"used":20,"reset_at":"2026-10-17T01:00:00Z"}]}`, wantCode: "key_period_limit", wantPeriodDelay: true},
		{name: "old quota window does not defer", remoteStatus: 400, mainStatus: 200, mainBody: `{"mode":"quota_limited","status":"active","rate_limits":[{"window":"1d","limit":20,"used":20,"reset_at":"2026-10-16T00:00:00Z"}]}`, wantCode: "test_failed"},
		{name: "edit supersedes stale quota read", remoteStatus: 400, mainStatus: 200, mainBody: mainSpent, editWhileReadingKey: true, wantCode: "test_failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, _, _, now := intelligenceFixture(t)
			plan := seedIntelligencePlan(t, svc, true)
			start := *now
			laterDrawing := start.Add(2 * time.Hour)
			if err := svc.Store.change(func(st *intelligenceState) error {
				p := st.Plans[plan.ID]
				p.Plan.NextCandy, p.Plan.NextPelican, p.Plan.Visibility = start, laterDrawing, "authenticated"
				st.Plans[plan.ID] = p
				st.ViewerPolicy = &intelligenceViewerPolicy{Version: 1, Access: "authenticated"}
				return nil
			}); err != nil {
				t.Fatal(err)
			}

			var probes, posts, polls atomic.Int32
			main := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				probes.Add(1)
				if r.Method != http.MethodGet || r.URL.RequestURI() != "/v1/usage?days=1" || r.Header.Get("Authorization") != "Bearer sk-private-monitor-fixture" {
					t.Error("native Key probe did not use the read-only Main endpoint and existing Key")
				}
				if tc.editWhileReadingKey {
					if err := svc.Store.change(func(st *intelligenceState) error {
						p := st.Plans[plan.ID]
						p.Plan.Revision++
						p.Plan.Name = "Updated fixture plan"
						st.Plans[plan.ID] = p
						return nil
					}); err != nil {
						t.Error(err)
					}
				}
				w.WriteHeader(tc.mainStatus)
				_, _ = fmt.Fprint(w, tc.mainBody)
			}))
			defer main.Close()
			svc.baseURL, svc.keyUsageClient = main.URL+"/v1", main.Client()
			svc.apiBaseURLs = map[int64]string{plan.GroupID: "https://gateway-fixture.example/v1"}

			detection := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPost {
					if posts.Add(1) > 1 || tc.poll {
						_, _ = fmt.Fprint(w, `{"id":"fixture_task_123","status":"running"}`)
						return
					}
				} else if r.Method == http.MethodGet {
					polls.Add(1)
				} else {
					t.Error("unexpected test service method")
				}
				w.WriteHeader(tc.remoteStatus)
				_, _ = fmt.Fprint(w, tc.remoteBody)
			}))
			defer detection.Close()
			svc.provider = &intelligenceHTTPProvider{client: detection.Client(), origin: detection.URL}

			svc.tick()
			if tc.poll {
				*now = now.Add(6 * time.Second)
				svc.tick()
				if polls.Load() != 1 {
					t.Fatal("test did not complete through an already accepted remote task")
				}
			}
			state := svc.Store.snapshot()
			p := state.Plans[plan.ID].Plan
			wantStatus, wantProbes := "failed", int32(1)
			if tc.wantUnknown {
				wantStatus, wantProbes = "unknown", 0
			}
			if len(state.Runs) != 1 || probes.Load() != wantProbes || posts.Load() != 1 {
				t.Fatal("unexpected number of check, usage probe, or submission records")
			}
			var firstID string
			for id, row := range state.Runs {
				firstID = id
				if row.Run.Status != wantStatus || row.Run.ErrorCode != tc.wantCode {
					t.Fatalf("first run: got %s/%s, want %s/%s", row.Run.Status, row.Run.ErrorCode, wantStatus, tc.wantCode)
				}
			}
			if tc.wantKeyStatus == "" {
				if !p.Enabled || p.KeyStatus != "active" {
					t.Fatalf("a transient or unverified failure paused the plan: %v/%s", p.Enabled, p.KeyStatus)
				}
			} else if p.Enabled || p.KeyStatus != tc.wantKeyStatus {
				t.Fatalf("confirmed Key state did not pause the plan: %v/%s", p.Enabled, p.KeyStatus)
			}
			if p.KeyID != plan.KeyID || p.Quota != plan.Quota || p.DailyLimit != plan.DailyLimit || !p.NextPelican.Equal(laterDrawing) {
				t.Fatal("verification changed limits, substituted the Key, or brought the other schedule forward")
			}

			for _, admin := range []bool{false, true} {
				_, _, rows, err := svc.Store.viewerSnapshot(admin)
				if err != nil || len(rows) != 1 {
					t.Fatal("failed to read run view", err)
				}
				want := tc.wantCode
				if !admin {
					want = "test_failed"
				}
				raw, _ := json.Marshal(rows[0])
				if rows[0]["error_code"] != want || strings.Contains(string(raw), "sk-private") {
					t.Fatalf("wrong or unsafe reason in run view (admin=%v)", admin)
				}
			}

			wantNext := start.Add(5 * time.Minute)
			if tc.wantPeriodDelay {
				wantNext = start.Add(time.Hour)
			}
			if !p.NextCandy.Equal(wantNext) {
				t.Fatalf("next schedule: got %s, want %s", p.NextCandy, wantNext)
			}
			*now = wantNext.Add(-time.Second)
			svc.tick()
			if posts.Load() != 1 {
				t.Fatal("submission occurred before the next allowed round")
			}
			*now = wantNext
			svc.tick()
			if tc.wantUnknown {
				if posts.Load() != 1 {
					t.Fatal("unknown submission replayed while waiting for its deadline")
				}
				*now = start.Add(13 * time.Minute)
				svc.tick()
			}
			later := svc.Store.snapshot()
			if tc.wantKeyStatus != "" {
				if posts.Load() != 1 || len(later.Runs) != 1 {
					t.Fatal("paused plan started another paid round")
				}
			} else if posts.Load() != 2 || len(later.Runs) != 2 || later.Runs[firstID].Run.Status != wantStatus {
				t.Fatal("the next scheduled round failed to start, or an old run was replayed")
			}
		})
	}
}

func TestIntelligencePeriodLimitFencesUnsubmittedScheduledRuns(t *testing.T) {
	svc, provider, _, now := intelligenceFixture(t)
	limited := seedIntelligencePlan(t, svc, true)
	other := seedIntelligencePlan(t, svc, true)
	start := *now
	reset := start.Add(time.Hour)
	main := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, `{"mode":"quota_limited","status":"active","rate_limits":[{"window":"1d","limit":20,"used":20,"reset_at":%q}]}`, reset.Format(time.RFC3339))
	}))
	defer main.Close()
	svc.baseURL, svc.keyUsageClient = main.URL+"/v1", main.Client()
	if err := svc.Store.change(func(st *intelligenceState) error {
		p := st.Plans[other.ID]
		p.Plan.CandySeconds, p.Plan.PelicanSeconds = 7200, 7200
		st.Plans[other.ID] = p
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	enqueue := func(plan IntelligencePlan, kind, id string) IntelligenceRun {
		t.Helper()
		run, err := svc.Enqueue(plan.ID, kind, id, false)
		if err != nil {
			t.Fatal(err)
		}
		return run
	}
	ctx := context.Background()
	*now = start.Add(-20 * time.Minute)
	oldUnknown := enqueue(limited, "pelican", "fixture-unknown")
	provider.submitErr = &intelligenceRemoteError{Code: "request_uncertain"}
	svc.submit(ctx, oldUnknown.ID)
	provider.submitErr = nil
	*now = start
	failed := enqueue(limited, "candy", "fixture-limited-active")
	svc.submit(ctx, failed.ID)
	*now = start.Add(4 * time.Second)
	otherAccepted := enqueue(other, "candy", "fixture-other-active")
	svc.submit(ctx, otherAccepted.ID)
	limitedQueued := enqueue(limited, "pelican", "fixture-limited-queued")
	otherQueued := enqueue(other, "pelican", "fixture-other-queued")
	// Both queued runs are waiting on a provider backoff that ends long before
	// the Main Key's daily window resets.
	backoffEnd := start.Add(45 * time.Second)
	if err := svc.Store.change(func(st *intelligenceState) error {
		st.SubmitAfter = backoffEnd
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	*now = start.Add(6 * time.Second)
	provider.result.Status = "failed"
	svc.tick()
	state := svc.Store.snapshot()
	if state.Runs[failed.ID].Run.ErrorCode != "key_period_limit" || state.Runs[limitedQueued.ID].Run.ErrorCode != "key_period_limit" || state.Runs[otherQueued.ID].Run.Status != "queued" {
		t.Fatal("the period limit must finish only the limited plan's unsent run")
	}
	// A worker with an earlier dispatch snapshot must recheck the stored run.
	svc.submit(ctx, limitedQueued.ID)
	if provider.submits != 3 {
		t.Fatal("obsolete queued run was submitted")
	}
	*now = backoffEnd
	provider.result.Status = "succeeded"
	provider.result.Candy.Status, provider.result.Candy.Answer = "passed", "21"
	svc.tick()
	state = svc.Store.snapshot()
	if provider.submits != 4 || provider.polls != 2 || state.Runs[otherAccepted.ID].Run.Status != "succeeded" || state.Runs[otherQueued.ID].RemoteID == "" {
		t.Fatal("period limit prevented polling or submission for another plan")
	}
	*now = backoffEnd.Add(6 * time.Second)
	svc.tick()
	*now = reset.Add(-time.Second)
	svc.tick()
	if provider.submits != 4 {
		t.Fatal("limited plan submitted again before reset")
	}
	*now = reset
	svc.tick()
	state = svc.Store.snapshot()
	if provider.submits != 6 || state.Runs[oldUnknown.ID].Run.Status != "unknown" || state.Runs[limitedQueued.ID].RemoteID != "" {
		t.Fatal("expected two fresh runs at reset while preserving old unknown and unsent records")
	}
}
