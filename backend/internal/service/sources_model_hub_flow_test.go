//go:build unit

package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	hub "sources.local/modelhub"
)

// Use the worker's versioned ledger and GET-only transport. Only the reservation
// and the initial POST need extra behavior for a full submission.
type hubFlowFixture struct {
	hubWorkerFixture
	key          *APIKey
	post         *hubTransportFake
	afterReserve func()
	afterPost    func()
	cmd          *UsageBillingCommand
	log          *UsageLog
}

func newHubFlow(t *testing.T, path, input string, params hub.Params) (*ModelHub, *hubFlowFixture, *HubSubmission) {
	t.Helper()
	m, _, task, post := newHubTransportFixture()
	rates := &hubBillingRates{group: Group{
		ID: task.GroupID, Platform: PlatformOpenAI, Status: StatusActive,
		SubscriptionType: SubscriptionTypeStandard, RateMultiplier: 2,
	}}
	k := &APIKey{
		ID: 2, UserID: 1, User: &User{ID: 1, Role: RoleUser, Concurrency: 2}, Status: StatusActive,
		GroupID: &rates.group.ID, Group: &rates.group,
	}
	f := &hubFlowFixture{key: k, post: post}
	m.keys = &APIKeyService{groupRepo: rates, userGroupRateRepo: rates}
	m.gateway.httpUpstream, m.ledger = f, f
	return m, f, f.submission(t, path, input, params)
}

func (f *hubFlowFixture) submission(t *testing.T, path, input string, params hub.Params) *HubSubmission {
	t.Helper()
	offer := hub.Model{ID: "test/model", Capability: hub.Capability(path), Verified: true, Enabled: true, Available: true, MaxCost: "1", Params: params}
	sub, err := newHubSubmission(f.key, path, "fixture-operation", []byte(input), []hub.Model{offer})
	require.NoError(t, err)
	return sub
}

func (f *hubFlowFixture) HubReserve(ctx context.Context, task *HubTask) (*HubTask, bool, error) {
	if f.current.ID != "" {
		if task.ID != f.current.ID || task.Fingerprint != f.current.Fingerprint {
			return nil, false, ErrHubConflict
		}
		saved := f.current
		return &saved, false, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	task.CreatedAt, task.UpdatedAt = time.Now(), time.Now()
	f.current = *task
	if f.afterReserve != nil {
		f.afterReserve()
	}
	return task, true, nil
}

func (f *hubFlowFixture) Do(req *http.Request, proxy string, account int64, concurrency int) (*http.Response, error) {
	if req.Method != http.MethodPost {
		return f.hubWorkerFixture.Do(req, proxy, account, concurrency)
	}
	resp, err := f.post.Do(req, proxy, account, concurrency)
	if f.afterPost != nil {
		f.afterPost()
	}
	if f.current.State != "sending" || req.Header.Get("Idempotency-Key") != f.current.ID || req.Context().Err() != nil {
		return nil, ErrHubConflict
	}
	return resp, err
}

func (f *hubFlowFixture) HubFinish(ctx context.Context, task *HubTask, cmd *UsageBillingCommand, log *UsageLog, release bool) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	f.cmd, f.log = cmd, log
	return f.hubWorkerFixture.HubFinish(ctx, task, cmd, log, release)
}

const hubFlowVisual = `{"model":"test/model","prompt":"fixture"}`

func TestModelHubFlowImage(t *testing.T) {
	m, f, sub := newHubFlow(t, "/images/generations", hubFlowVisual, hub.Params{})
	png := sourcesMediaEngineTestPNG(t)
	f.post.response.Body = io.NopCloser(strings.NewReader(`{"id":"job","usage":{"cost":0.25},"data":[{"url":"` + png + `"}]}`))
	out, err := m.Submit(t.Context(), f.key, sub, nil)
	require.NoError(t, err)
	require.Equal(t, "application/json", out.ContentType)
	require.JSONEq(t, `{"data":[{"b64_json":"`+strings.TrimPrefix(png, "data:image/png;base64,")+`"}]}`, string(out.Data))
	require.Equal(t, "settled", f.current.State)
	require.Equal(t, 2.0, f.current.Hold)
	require.Equal(t, 0.5, f.current.Actual)
	require.Equal(t, 1, f.log.ImageCount)
	require.Equal(t, f.current.Actual, f.cmd.APIKeyQuotaCost)
	require.Zero(t, f.cmd.BalanceCost)
	require.Equal(t, "job", f.cmd.Evidence.UpstreamRequestID)
	require.Equal(t, f.current.Fingerprint, f.cmd.RequestPayloadHash)
	require.Equal(t, "/api/v1/images/generations", f.post.request.URL.Path)
	body, err := io.ReadAll(f.post.request.Body)
	require.NoError(t, err)
	require.JSONEq(t, `{"model":"test/model","prompt":"fixture","n":1,"response_format":"b64_json"}`, string(body))

	retry, err := m.Submit(t.Context(), f.key, sub, nil)
	require.ErrorIs(t, err, ErrHubDuplicate)
	require.Equal(t, out.Task.ID, retry.Task.ID)
	require.Empty(t, retry.Data)
	changed := f.submission(t, "/images/generations", strings.Replace(hubFlowVisual, "fixture", "new", 1), hub.Params{})
	require.Equal(t, sub.task.ID, changed.task.ID)
	_, err = m.Submit(t.Context(), f.key, changed, nil)
	require.ErrorIs(t, err, ErrHubConflict)
	m.scanHub(t.Context())
	require.Empty(t, f.reads)
	require.Equal(t, 1, f.post.calls)
	require.Equal(t, 1, f.finishes)
}

func TestModelHubFlowVideo(t *testing.T) {
	m, f, sub := newHubFlow(t, "/videos", hubFlowVisual, hub.Params{Durations: []int{5}, Resolutions: []string{"720p"}})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	f.afterPost = cancel
	f.post.response.StatusCode = http.StatusAccepted
	f.post.response.Body = io.NopCloser(strings.NewReader(`{"id":"job","status":"queued","usage":{"cost":0}}`))
	out, err := m.Submit(ctx, f.key, sub, nil)
	require.ErrorIs(t, ctx.Err(), context.Canceled)
	require.NoError(t, err)
	require.Empty(t, out.Data)
	require.Equal(t, "running", f.current.State)
	require.Equal(t, "job", f.current.UpstreamID)
	require.Empty(t, f.current.Cost, "an acceptance is not an invoice")
	require.NotNil(t, f.current.VideoSpec)
	require.Equal(t, hub.PreparedVideoSpec([]byte(`{"model":"test/model","duration":5,"resolution":"720p"}`)), f.current.VideoSpec)
	require.Zero(t, f.finishes)

	// The original key can recover a lost acknowledgment, including after its
	// quota is exhausted. Another key for the same user cannot claim the task.
	retry, err := m.Submit(t.Context(), f.key, sub, nil)
	require.NoError(t, err)
	require.Equal(t, out.Task.ID, retry.Task.ID)
	f.key.Status = StatusAPIKeyQuotaExhausted
	saved, err := m.VideoTask(t.Context(), f.key, "lookup", "fixture-operation")
	require.NoError(t, err)
	require.Equal(t, out.Task.ID, saved.ID)
	other := *f.key
	other.ID++
	_, err = m.VideoTask(t.Context(), &other, saved.ID, "")
	require.ErrorIs(t, err, ErrHubMissing)

	f.key.Group.RateMultiplier = 3
	f.responses = []string{`{"id":"job","status":"in_progress"}`, hubWorkerVideo}
	m.scanHub(t.Context())
	require.Zero(t, f.finishes)
	m.scanHub(t.Context())
	m.scanHub(t.Context())
	require.Equal(t, []string{hubWorkerJobRead, hubWorkerJobRead}, f.reads)
	require.Equal(t, 1, f.post.calls)
	require.Equal(t, 1, f.finishes)
	require.Equal(t, "settled", f.current.State)
	require.Equal(t, 2.0, f.current.Actual)
	require.Equal(t, 1, f.log.VideoCount)
	require.Equal(t, "model-hub:"+saved.ID, f.log.RequestID)
}

func TestModelHubFlowVideoConflictingCost(t *testing.T) {
	m, f, sub := newHubFlow(t, "/videos", hubFlowVisual, hub.Params{Durations: []int{5}})
	f.post.response.Body = io.NopCloser(strings.NewReader(`{"id":"job","status":"failed","usage":{"cost":1}}`))
	out, err := m.Submit(t.Context(), f.key, sub, nil)
	require.NoError(t, err)
	require.Equal(t, sub.task.ID, out.Task.ID)
	require.Equal(t, "running", f.current.State)
	require.Equal(t, "1", f.current.Cost)

	f.responses = []string{hubWorkerFailed, strings.Replace(hubWorkerInvoice, `"total_cost":1`, `"total_cost":0`, 1)}
	m.scanHub(t.Context())
	m.scanHub(t.Context())
	require.Equal(t, []string{hubWorkerJobRead, hubWorkerInvoiceRead}, f.reads)
	require.Equal(t, "review", f.current.State)
	require.Equal(t, "cost_conflict", f.current.Reason)
	require.Equal(t, "1", f.current.Cost)
	require.Equal(t, 1, f.post.calls)
	require.Zero(t, f.finishes)
}

func TestModelHubFlowSpeech(t *testing.T) {
	const input = `{"model":"test/model","input":"fixture","voice":"sample","response_format":"wav"}`
	params := hub.Params{Voices: []string{"sample"}, Formats: []string{"wav"}}
	audio := minimalSilentWAV()
	for _, tc := range []struct {
		name string
		id   string
		data []byte
	}{
		{"missing generation ID", "", audio},
		{"JSON with audio header", "job", []byte(`{"error":"failed"}`)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, f, sub := newHubFlow(t, "/audio/speech", input, params)
			f.post.response.Header = http.Header{"Content-Type": {"audio/wav"}}
			if tc.id != "" {
				f.post.response.Header.Set("X-Generation-Id", tc.id)
			}
			f.post.response.Body = io.NopCloser(bytes.NewReader(tc.data))
			out, err := m.Submit(t.Context(), f.key, sub, nil)
			require.ErrorIs(t, err, ErrHubPending)
			require.Empty(t, out.Data)
			require.Equal(t, "review", f.current.State)
			require.Zero(t, f.finishes)
		})
	}
	m, f, sub := newHubFlow(t, "/audio/speech", input, params)
	f.post.response.Header = http.Header{"Content-Type": {"audio/wav"}, "X-Generation-Id": {"job"}}
	f.post.response.Body = io.NopCloser(bytes.NewReader(audio))
	f.post.response.ContentLength = int64(len(audio))
	out, err := m.Submit(t.Context(), f.key, sub, nil)
	require.NoError(t, err)
	require.Equal(t, audio, out.Data)
	require.Equal(t, "audio/wav", out.ContentType)
	require.Equal(t, "running", f.current.State)
	require.Equal(t, "job", f.current.UpstreamID)
	require.Empty(t, f.current.Cost)
	require.Zero(t, f.finishes)

	f.responses = []string{`{"data":{"id":"job","model":"test/model","is_byok":false,"api_type":"tts","total_cost":0.125}}`}
	m.scanHub(t.Context())
	m.scanHub(t.Context())
	require.Equal(t, []string{hubWorkerInvoiceRead}, f.reads)
	require.Equal(t, 1, f.post.calls)
	require.Equal(t, 1, f.finishes)
	require.Equal(t, "settled", f.current.State)
	require.Equal(t, 0.25, f.current.Actual)
	require.Equal(t, "audio", f.cmd.MediaType)
}

func TestModelHubFlowRejection(t *testing.T) {
	for _, tc := range []struct {
		name    string
		code    int
		header  http.Header
		body    string
		release bool
	}{
		{"invalid input", http.StatusBadRequest, nil, `{"error":{"message":"invalid input"}}`, true},
		{"empty error", http.StatusBadRequest, nil, "", false},
		{"generation header", http.StatusTooManyRequests, http.Header{"X-Generation-Id": {"job"}}, `{"error":{"message":"limited"}}`, false},
		{"generation body", http.StatusUnprocessableEntity, nil, `{"id":"job","error":{"message":"failed"}}`, false},
		{"usage", http.StatusBadRequest, nil, `{"error":{"message":"failed"},"usage":{"cost":1}}`, false},
		{"total cost", http.StatusBadRequest, nil, `{"error":{"message":"failed"},"usage":{"total_cost":1}}`, false},
		{"ambiguous charge", http.StatusBadRequest, nil, `{"error":{"message":"failed"},"usage":{"cost":0,"cost":1}}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, f, sub := newHubFlow(t, "/images/generations", hubFlowVisual, hub.Params{})
			f.post.response.StatusCode, f.post.response.Header = tc.code, tc.header
			f.post.response.Body = io.NopCloser(strings.NewReader(tc.body))
			_, err := m.Submit(t.Context(), f.key, sub, nil)
			m.scanHub(t.Context())
			if tc.release {
				require.ErrorIs(t, err, ErrHubRejected)
				require.Equal(t, "released", f.current.State)
				require.Equal(t, 1, f.finishes)
			} else {
				require.ErrorIs(t, err, ErrHubPending)
				require.Equal(t, "review", f.current.State)
				require.Zero(t, f.finishes)
			}
			require.Nil(t, f.cmd)
			require.Equal(t, 1, f.post.calls)
			require.Empty(t, f.reads)
		})
	}
}

func TestModelHubFlowRejectionWithReceipt(t *testing.T) {
	m, f, sub := newHubFlow(t, "/images/generations", hubFlowVisual, hub.Params{})
	f.post.response.StatusCode = http.StatusUnprocessableEntity
	f.post.response.Body = io.NopCloser(strings.NewReader(`{"id":"job","error":"failed","usage":{"cost":1}}`))
	_, err := m.Submit(t.Context(), f.key, sub, nil)
	require.ErrorIs(t, err, ErrHubPending)
	require.Equal(t, "job", f.current.UpstreamID)
	require.Equal(t, "1", f.current.Cost)
	require.Equal(t, "review", f.current.State)

	// A subsequent free failure must not erase evidence from the first receipt.
	f.responses = []string{`{"data":{"id":"job","model":"test/model","is_byok":false,"api_type":"image","finish_reason":"error","total_cost":0}}`}
	err = m.Review(t.Context(), f.current.ID, "release", "", "fixture", 1)
	require.ErrorIs(t, err, ErrHubConflict)
	require.Equal(t, "review", f.current.State)
	require.Zero(t, f.finishes)
	require.Equal(t, 1, f.post.calls)
}

func TestModelHubFlowUnknown(t *testing.T) {
	input := `{"model":"test/model","input_audio":{"format":"wav","data":"` + base64.StdEncoding.EncodeToString(minimalSilentWAV()) + `"}}`
	for _, tc := range []struct {
		name string
		code int
		body string
	}{
		{"connection lost", 0, ""},
		{"timeout", http.StatusRequestTimeout, `{"error":{"message":"timeout"}}`},
		{"conflict", http.StatusConflict, `{"error":{"message":"conflict"}}`},
		{"unavailable", http.StatusServiceUnavailable, `{"error":{"message":"unavailable"}}`},
		{"truncated receipt", http.StatusOK, `{"id":"job","data":[`},
		{"wrong model", http.StatusOK, `{"id":"job","model":"test/other","text":"fixture","usage":{"cost":1}}`},
		{"over ceiling", http.StatusOK, `{"id":"job","text":"fixture","usage":{"cost":2}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, f, sub := newHubFlow(t, "/audio/transcriptions", input, hub.Params{})
			f.post.response.StatusCode = tc.code
			f.post.response.Body = io.NopCloser(strings.NewReader(tc.body))
			if tc.code == 0 {
				f.post.err = io.ErrUnexpectedEOF
			}
			out, err := m.Submit(t.Context(), f.key, sub, nil)
			require.ErrorIs(t, err, ErrHubPending)
			require.Empty(t, out.Data)
			require.Equal(t, "review", f.current.State)
			require.Positive(t, f.current.Hold)
			_, err = m.Submit(t.Context(), f.key, sub, nil)
			require.ErrorIs(t, err, ErrHubDuplicate)
			m.scanHub(t.Context())
			require.Equal(t, 1, f.post.calls)
			require.Empty(t, f.reads)
			require.Zero(t, f.finishes)
			require.Nil(t, f.cmd)
		})
	}
}

func TestModelHubFlowCancelledBeforeDispatch(t *testing.T) {
	m, f, sub := newHubFlow(t, "/images/generations", hubFlowVisual, hub.Params{})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	f.afterReserve = cancel
	_, err := m.Submit(ctx, f.key, sub, nil)
	require.ErrorIs(t, err, context.Canceled)
	require.Zero(t, f.post.calls)
	require.Equal(t, "released", f.current.State)
	require.Equal(t, 1, f.finishes)
	require.Nil(t, f.cmd)
}

type hubFlowDisconnect struct {
	http.ResponseWriter
	cancel context.CancelFunc
	writes int
}

func (w *hubFlowDisconnect) Write([]byte) (int, error) {
	w.writes++
	w.cancel()
	return 0, io.ErrClosedPipe
}

func TestModelHubFlowStreamDisconnect(t *testing.T) {
	const input = `{"model":"test/model","messages":[{"role":"user","content":"X"}],"stream":true}`
	m, f, sub := newHubFlow(t, "/chat/completions", input, hub.Params{Stream: true})
	start := strings.Replace(hubTextStart, "demo/text", "test/model", 1)
	_, f.post.response = hubStreamFixture(start + hubTextFinish + hubTextUsage + hubTextDone)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	dst := &hubFlowDisconnect{ResponseWriter: httptest.NewRecorder(), cancel: cancel}
	_, err := m.Submit(ctx, f.key, sub, dst)
	require.ErrorIs(t, ctx.Err(), context.Canceled)
	require.NoError(t, err)
	require.Equal(t, 1, dst.writes)
	require.Equal(t, 1, f.post.calls)
	require.Equal(t, 1, f.finishes)
	require.Equal(t, "settled", f.current.State)
	require.Equal(t, "0.0007", f.current.Cost)
	require.True(t, f.log.Stream)
	require.Equal(t, 3, f.cmd.OutputTokens)
}
