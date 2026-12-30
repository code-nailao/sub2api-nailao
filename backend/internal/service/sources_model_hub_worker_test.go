//go:build unit

package service

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"
	hub "sources.local/modelhub"
)

// Exercise the real transport and billing builder with only the network and
// ledger replaced. No reservation or POST operation is implemented here.
type hubWorkerFixture struct {
	HubLedger
	HTTPUpstream
	current   HubTask
	responses []string
	reads     []string
	audits    []string
	scans     int
	finishes  int
}

func newHubWorkerFixture(responses ...string) (*ModelHub, *hubWorkerFixture) {
	m, _, task, _ := newHubTransportFixture()
	task.Fingerprint = "fixture"
	task.UserID, task.KeyID = 1, 2
	task.MaxCost, task.Rate, task.AccountRate, task.Hold = "1", 1, 1, 1
	task.CreatedAt, task.UpdatedAt = time.Now(), time.Now()
	task.State, task.UpstreamID = "running", "job"
	f := &hubWorkerFixture{current: *task, responses: responses}
	m.gateway.httpUpstream, m.ledger = f, f
	return m, f
}

func (f *hubWorkerFixture) Do(req *http.Request, _ string, _ int64, _ int) (*http.Response, error) {
	f.reads = append(f.reads, req.Method+" "+req.URL.RequestURI())
	if req.Method != http.MethodGet || req.Body != nil || len(f.responses) == 0 {
		return nil, errHubUpstream
	}
	body := f.responses[0]
	f.responses = f.responses[1:]
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func (f *hubWorkerFixture) HubGet(context.Context, string) (*HubTask, error) {
	task := f.current
	return &task, nil
}

func (f *hubWorkerFixture) HubDue(context.Context, int) ([]HubTask, error) {
	f.scans++
	switch f.current.State {
	case "reserved", "sending", "running":
		return []HubTask{f.current}, nil
	}
	return nil, nil
}

func (f *hubWorkerFixture) HubUpdate(_ context.Context, task *HubTask, from string) error {
	if f.current.State != from || !task.UpdatedAt.Equal(f.current.UpdatedAt) {
		return ErrHubConflict
	}
	if task.ReviewAudit != "" {
		f.audits = append(f.audits, task.ReviewAudit)
		task.ReviewAudit = ""
	}
	task.UpdatedAt = task.UpdatedAt.Add(time.Microsecond)
	f.current = *task
	return nil
}

func (f *hubWorkerFixture) HubFinish(ctx context.Context, task *HubTask, cmd *UsageBillingCommand, log *UsageLog, release bool) (bool, error) {
	if release != (cmd == nil) || release != (log == nil) {
		return false, ErrHubConflict
	}
	from := task.State
	task.State = "settled"
	if release {
		task.State = "released"
	}
	if err := f.HubUpdate(ctx, task, from); err != nil {
		return false, err
	}
	f.finishes++
	return true, nil
}

const (
	hubWorkerVideo       = `{"id":"job","status":"completed","urls":["https://fixture.invalid/asset"],"expires_at":123,"usage":{"cost":1}}`
	hubWorkerFailed      = `{"id":"job","status":"failed"}`
	hubWorkerInvoice     = `{"data":{"id":"job","model":"test/model","is_byok":false,"api_type":"video","total_cost":1}}`
	hubWorkerJobRead     = "GET /api/v1/videos/job"
	hubWorkerInvoiceRead = "GET /api/v1/generation?id=job"
)

func TestModelHubWorkerRecovery(t *testing.T) {
	for _, tc := range []struct{ from, to string }{
		{"reserved", "released"}, {"sending", "review"}, {"running", "review"},
		{"review", "review"}, {"settled", "settled"}, {"released", "released"},
	} {
		t.Run(tc.from, func(t *testing.T) {
			m, f := newHubWorkerFixture()
			f.current.State, f.current.UpstreamID = tc.from, ""
			m.scanHub(t.Context())
			m.scanHub(t.Context())
			require.Equal(t, tc.to, f.current.State)
			require.Empty(t, f.reads)
			require.Equal(t, tc.from == "reserved", f.finishes == 1)
		})
	}
	m, f := newHubWorkerFixture()
	stale := f.current
	stale.State = "reserved"
	f.current.State = "sending"
	require.ErrorIs(t, m.recoverHub(t.Context(), &stale), ErrHubConflict)
	require.Zero(t, f.finishes)
}

func TestModelHubWorkerVideo(t *testing.T) {
	zero := strings.Replace(hubWorkerInvoice, "cost\":1", "cost\":0", 1)
	for _, tc := range []struct {
		name, state, result string
		responses           []string
	}{
		{"completed", "settled", "completed", []string{hubWorkerVideo}},
		{"zero completion", "settled", "completed", []string{strings.Replace(hubWorkerVideo, "cost\":1", "cost\":0", 1)}},
		{"late cost", "settled", "completed", []string{strings.Replace(hubWorkerVideo, `,"usage":{"cost":1}`, "", 1), hubWorkerInvoice}},
		{"known failure fee", "settled", "failed", []string{hubWorkerFailed, hubWorkerInvoice}},
		{"free failure", "released", "failed", []string{hubWorkerFailed, zero}},
		{"cancelled", "released", "cancelled", []string{`{"id":"job","status":"cancelled"}`, zero}},
		{"cost disagreement", "review", "", []string{`{"id":"job","status":"failed","usage":{"cost":1}}`, zero}},
		{"wrong job", "review", "", []string{strings.Replace(hubWorkerVideo, "job", "other", 1)}},
		{"over limit", "review", "", []string{strings.Replace(hubWorkerVideo, "cost\":1", "cost\":2", 1)}},
		{"still active", "running", "", []string{`{"id":"job","status":"queued"}`}},
		{"missing invoice", "running", "", []string{hubWorkerFailed, strings.Replace(hubWorkerInvoice, `,"total_cost":1`, "", 1)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, f := newHubWorkerFixture(tc.responses...)
			m.scanHub(t.Context())
			want := []string{hubWorkerJobRead}
			if len(tc.responses) == 2 {
				want = append(want, hubWorkerInvoiceRead)
			}
			require.Equal(t, want, f.reads)
			require.Equal(t, tc.state, f.current.State)
			require.Equal(t, tc.result, f.current.Result)
			require.Equal(t, 1, f.current.Attempts)
			require.NotContains(t, f.current.Reason, "fixture.invalid")
			if tc.state == "running" {
				require.True(t, f.current.NextAt.After(time.Now()))
			}
			if tc.result == "completed" {
				require.Equal(t, 1, f.current.Outputs)
				require.EqualValues(t, 123, f.current.ExpiresAt)
			}
		})
	}
}

func TestModelHubWorkerGenerationIdentity(t *testing.T) {
	image := strings.Replace(hubWorkerInvoice, "video", "image", 1)
	for _, tc := range []struct{ name, body string }{
		{"wrong api", hubWorkerInvoice},
		{"wrong job", strings.Replace(image, "job", "other", 1)},
		{"wrong model", strings.Replace(image, "test/model", "test/other", 1)},
		{"byok", strings.Replace(image, "false", "true", 1)},
		{"missing byok", strings.Replace(image, `,"is_byok":false`, "", 1)},
		{"ambiguous api", strings.Replace(image, `"api_type"`, `"api_type":"image","api_type"`, 1)},
		{"oversize", image + strings.Repeat(" ", 1<<20)},
		{"valid", image},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, f := newHubWorkerFixture(tc.body)
			f.current.Capability, f.current.Path, f.current.Outputs = hub.Image, "/images/generations", 1
			m.scanHub(t.Context())
			require.Equal(t, []string{hubWorkerInvoiceRead}, f.reads)
			if tc.name == "valid" {
				require.Equal(t, "settled", f.current.State)
				require.Equal(t, 1, f.current.Outputs)
			} else {
				require.Equal(t, "review", f.current.State)
				require.Zero(t, f.finishes)
			}
		})
	}
}

func TestModelHubWorkerLifecycle(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		m, f := newHubWorkerFixture()
		f.current.State, f.current.UpstreamID = "sending", ""
		m.bindings = nil
		done := make(chan struct{})
		go func() { defer close(done); m.Run(ctx) }()
		synctest.Wait()
		require.Equal(t, 1, f.scans)
		require.Equal(t, "review", f.current.State)
		time.Sleep(3 * time.Second)
		synctest.Wait()
		require.Equal(t, 2, f.scans)
		cancel()
		<-done
		time.Sleep(3 * time.Second)
		require.Equal(t, 2, f.scans)
	})
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		run := 0
		go hubPeriodic(ctx, time.Hour, func(context.Context) { run++ })
		synctest.Wait()
		require.Equal(t, 1, run)
		time.Sleep(time.Hour)
		synctest.Wait()
		require.Equal(t, 2, run)
	})
}
