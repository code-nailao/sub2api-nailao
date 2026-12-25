package portal

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type IntelligenceService struct {
	Store          *IntelligenceStore
	provider       intelligenceProvider
	keyUsageClient *http.Client
	baseURL        string
	apiBaseURLs    map[int64]string
	now            func() time.Time
	tickMu         sync.Mutex
	tickActive     atomic.Bool
	configMu       sync.Mutex
}

func NewIntelligenceService(store *IntelligenceStore, mainOrigin, providerOrigin string) (*IntelligenceService, error) {
	return NewIntelligenceServiceWithAPIOrigins(store, mainOrigin, providerOrigin, "")
}

// NewIntelligenceServiceWithAPIOrigins builds the worker. providerOrigin is the
// detection service (INTELLIGENCE_PROVIDER_ORIGIN) and is required.
func NewIntelligenceServiceWithAPIOrigins(store *IntelligenceStore, mainOrigin, providerOrigin, rawOverrides string) (*IntelligenceService, error) {
	s, err := CheckIntelligenceService(store, mainOrigin, providerOrigin, rawOverrides)
	if err != nil {
		return nil, err
	}
	// The old owner has released portal.lock. An interrupted POST without a
	// durable remote ID is indeterminate, not a queue item that can be retried.
	hasInterrupted := false
	for _, r := range store.snapshot().Runs {
		hasInterrupted = hasInterrupted || r.Run.Status == "submitting"
	}
	if hasInterrupted {
		err = store.change(func(st *intelligenceState) error {
			for id, r := range st.Runs {
				if r.Run.Status == "submitting" {
					now := s.now()
					if r.Deadline.IsZero() {
						r.Deadline = r.Run.StartedAt.Add(12 * time.Minute)
					}
					r.Run.Status, r.Run.Phase, r.Run.Verdict = "unknown", "complete", "unknown"
					r.Run.ErrorCode, r.Run.FinishedAt = "submission_unknown", &now
					st.Runs[id] = r
				}
			}
			return nil
		})
	}
	return s, err
}

// CheckIntelligenceService validates the worker configuration exactly as
// NewIntelligenceServiceWithAPIOrigins does, but does not rewrite interrupted
// submissions: while the old owner still runs, a "submitting" run may be live.
// The result is never started; it holds no goroutine and makes no request.
func CheckIntelligenceService(store *IntelligenceStore, mainOrigin, providerOrigin, rawOverrides string) (*IntelligenceService, error) {
	origin, err := CanonicalOrigin(mainOrigin)
	if err != nil {
		return nil, err
	}
	provider, err := newIntelligenceProvider(providerOrigin)
	if err != nil {
		return nil, err
	}
	origins, err := intelligenceAPIOrigins(rawOverrides)
	if err != nil {
		return nil, err
	}
	return &IntelligenceService{Store: store, provider: provider, keyUsageClient: PublicClient(), baseURL: origin + "/v1", apiBaseURLs: origins, now: func() time.Time { return time.Now().UTC() }}, nil
}

func intelligenceRequestHash(plan, benchmark, request string) string {
	sum := sha256.Sum256([]byte(plan + "\n" + benchmark + "\n" + request))
	return hex.EncodeToString(sum[:])
}

// Lookup is read-only even during handoff or a storage failure. Never turn a
// missing, expired or pruned receipt into a new paid submission.
func (s *IntelligenceService) lookupManual(planID, benchmark, requestID, model string) (IntelligenceRun, error) {
	var zero IntelligenceRun
	if !intelligenceID.MatchString(planID) || (benchmark != "candy" && !intelligenceDrawing(benchmark)) {
		return zero, ErrIntelligenceInvalid
	}
	hash := intelligenceRequestHash(planID, benchmark, requestID)
	s.Store.mu.Lock()
	defer s.Store.mu.Unlock()
	st := &s.Store.state
	if _, ok := st.Plans[planID]; !ok {
		return zero, ErrNotFound
	}
	prior, ok := st.Requests[hash]
	if !ok || !prior.At.Add(7*24*time.Hour).After(s.now()) {
		return zero, ErrNotFound
	}
	row, ok := st.Runs[prior.RunID]
	if !ok {
		return zero, ErrNotFound
	}
	run := row.Run
	if row.RequestHash != hash || run.ID != prior.RunID || run.PlanID != planID || run.Trigger != "manual" || run.Benchmark != benchmark || (model != "" && run.Model != model) {
		return zero, ErrConflict
	}
	return run, nil
}

func (s *IntelligenceService) Enqueue(planID, benchmark, requestID string, manual bool) (IntelligenceRun, error) {
	return s.enqueue(planID, benchmark, requestID, manual, "")
}

func (s *IntelligenceService) enqueue(planID, benchmark, requestID string, manual bool, expectedModel string) (IntelligenceRun, error) {
	var result IntelligenceRun
	if !intelligenceID.MatchString(planID) || (benchmark != "candy" && !intelligenceDrawing(benchmark)) || len(requestID) < 8 || len(requestID) > 160 {
		return result, ErrIntelligenceInvalid
	}
	now := s.now()
	hash := intelligenceRequestHash(planID, benchmark, requestID)
	replayed := errors.New("existing_intelligence_request")
	err := s.Store.change(func(st *intelligenceState) error {
		if prior, ok := st.Requests[hash]; ok {
			if r, ok := st.Runs[prior.RunID]; ok {
				if manual && (r.Run.Trigger != "manual" || r.Run.Benchmark != benchmark || r.Run.PlanID != planID || r.RequestHash != hash) {
					return ErrConflict
				}
				result = r.Run
				return replayed
			}
			// A retained tombstone must not cause a paid replay after history pruning.
			return ErrConflict
		}
		if st.Version != intelligenceModelVersion {
			return errModelGuard
		}
		p, ok := st.Plans[planID]
		if !ok {
			return ErrNotFound
		}
		// Check only after replay lookup. A lost acknowledgement still belongs
		// to the original run even if the plan has since changed.
		if expectedModel != "" && expectedModel != p.Plan.Model {
			return ErrConflict
		}
		if !intelligenceModelAllowed(p.Plan.Model) {
			return errIntelligenceModel
		}
		if p.Plan.LimitsNeedReview {
			return errLimitsReview
		}
		if p.Plan.LimitsResumeRequired || p.Plan.KeyStatus != "active" || p.Secret == "" || intelligenceKeyExpired(p.Plan.ExpiresAt, now) || (!manual && !p.Plan.Enabled) {
			return ErrCredential
		}
		seconds := p.Plan.CandySeconds
		if intelligenceDrawing(benchmark) {
			seconds = p.Plan.PelicanSeconds
		}
		if seconds == 0 {
			return ErrIntelligenceInvalid
		}
		for _, r := range st.Runs {
			if r.Run.PlanID == planID && intelligenceCategory(r.Run.Benchmark) == intelligenceCategory(benchmark) && intelligenceInFlight(r, now) {
				return ErrBusy
			}
		}
		trigger := "scheduled"
		if manual {
			trigger = "manual"
		}
		// Choose and persist the scheduled type inside the same transaction as
		// its queue item. Retrying the original operation returns before advancing.
		selected := benchmark
		if !manual && intelligenceDrawing(benchmark) {
			selected = intelligenceNextDrawing(p.Plan)
		}
		result = IntelligenceRun{ID: randomID(), PlanID: planID, Name: p.Plan.Name, Benchmark: selected, Model: p.Plan.Model, Effort: p.Plan.Effort, Status: "queued", Phase: "queued", Verdict: "unknown", StartedAt: now, Trigger: trigger}
		st.Runs[result.ID] = intelligenceRunRecord{Run: result, RequestHash: hash}
		st.Requests[hash] = intelligenceRequest{RunID: result.ID, At: now}
		if !manual {
			next := now.Add(time.Duration(seconds) * time.Second)
			if benchmark == "candy" {
				p.Plan.NextCandy = next
			} else {
				p.Plan.NextPelican = next
				if p.Plan.CreativeEveryFive {
					p.Plan.DrawingSequence++
				}
			}
			st.Plans[planID] = p
		}
		return nil
	})
	if err == replayed {
		return result, nil
	}
	return result, err
}

func (s *IntelligenceService) schedule() {
	if s.Store.ModelGuard() {
		return
	}
	now := s.now()
	for id, p := range s.Store.snapshot().Plans {
		if p.Plan.limitsBlocked() {
			continue
		}
		if p.Plan.KeyStatus == "active" && intelligenceKeyExpired(p.Plan.ExpiresAt, now) {
			_ = s.Store.change(func(st *intelligenceState) error {
				row, exists := st.Plans[id]
				if !exists || row.Plan.KeyStatus != "active" || !intelligenceKeyExpired(row.Plan.ExpiresAt, now) {
					return ErrConflict
				}
				row.Plan.Enabled, row.Plan.KeyStatus = false, "expired"
				row.Plan.Revision++
				st.Plans[id] = row
				return nil
			})
			continue
		}
		if !p.Plan.Enabled || p.Plan.KeyStatus != "active" || !intelligenceModelAllowed(p.Plan.Model) {
			continue
		}
		for _, kind := range []struct {
			name    string
			next    time.Time
			seconds int
		}{{"candy", p.Plan.NextCandy, p.Plan.CandySeconds}, {"pelican", p.Plan.NextPelican, p.Plan.PelicanSeconds}} {
			if kind.seconds > 0 && !kind.next.After(now) {
				request := "scheduled-" + id + "-" + kind.name + "-" + kind.next.UTC().Format(time.RFC3339Nano)
				_, _ = s.Enqueue(id, kind.name, request, false)
			}
		}
	}
}

func (s *IntelligenceService) Run(ctx context.Context) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		s.tick()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// RoundActive reports whether the worker is finishing a round, without waiting
// for its mutex or exposing task identities or results to shutdown logs.
func (s *IntelligenceService) RoundActive() bool {
	return s != nil && s.tickActive.Load()
}

func (s *IntelligenceService) tick() {
	s.tickMu.Lock()
	defer s.tickMu.Unlock()
	if s.Store.ModelGuard() {
		return
	}
	s.tickActive.Store(true)
	defer s.tickActive.Store(false)
	s.schedule()
	state := s.Store.snapshot()
	rows := make([]intelligenceRunRecord, 0, len(state.Runs))
	active := 0
	for _, r := range state.Runs {
		if r.Run.Status == "running" || r.Run.Status == "submitting" || r.Run.Status == "unknown" && r.Deadline.After(s.now()) {
			active++
		}
		if r.Run.Status == "running" && !r.NextPoll.After(s.now()) || r.Run.Status == "queued" && !state.Plans[r.Run.PlanID].Plan.limitsBlocked() {
			rows = append(rows, r)
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Run.StartedAt.Before(rows[j].Run.StartedAt) })
	var wg sync.WaitGroup
	for _, row := range rows {
		if row.Run.Status == "queued" {
			if active >= 2 || state.SubmitAfter.After(s.now()) {
				continue
			}
			active++
		}
		wg.Add(1)
		go func(r intelligenceRunRecord) {
			defer wg.Done()
			// Stop dispatching on shutdown; let already-started bounded HTTP calls
			// finish so accepted IDs/results can be persisted before lock release.
			ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
			defer cancel()
			if r.Run.Status == "queued" {
				s.submit(ctx, r.Run.ID)
			} else {
				s.poll(ctx, r)
			}
		}(row)
	}
	wg.Wait()
}

func (s *IntelligenceService) submit(ctx context.Context, id string) {
	var run intelligenceRunRecord
	var plan intelligencePlanRecord
	err := s.Store.change(func(st *intelligenceState) error {
		var ok bool
		run, ok = st.Runs[id]
		if st.Version != intelligenceModelVersion {
			return errModelGuard
		}
		if !ok || run.Run.Status != "queued" {
			return ErrConflict
		}
		if !intelligenceModelAllowed(run.Run.Model) || (run.Run.Benchmark != "candy" && !intelligenceDrawing(run.Run.Benchmark)) {
			now := s.now()
			run.Run.Status, run.Run.Phase, run.Run.ErrorCode, run.Run.FinishedAt = "failed", "complete", "unsupported_model", &now
			st.Runs[id] = run
			return nil
		}
		plan, ok = st.Plans[run.Run.PlanID]
		if plan.Plan.limitsBlocked() {
			return errLimitsReview
		}
		if !ok || plan.Secret == "" || plan.Plan.KeyStatus != "active" || intelligenceKeyExpired(plan.Plan.ExpiresAt, s.now()) || (!plan.Plan.Enabled && run.Run.Trigger != "manual") {
			now := s.now()
			run.Run.Status, run.Run.Phase, run.Run.ErrorCode, run.Run.FinishedAt = "failed", "complete", "test_paused", &now
			st.Runs[id] = run
			return nil
		}
		run.Run.Status, run.Run.Phase = "submitting", "generating"
		run.Deadline = s.now().Add(12 * time.Minute)
		st.Runs[id] = run
		return nil
	})
	if err != nil || run.Run.Status != "submitting" {
		return
	}
	key, err := s.Store.decrypt(plan)
	if err != nil {
		s.fail(id, "failed", "key_unreadable")
		return
	}
	out, err := s.provider.Submit(ctx, intelligenceSubmission{Benchmark: run.Run.Benchmark, BaseURL: s.apiBaseURL(plan.Plan.GroupID), APIKey: key, Model: run.Run.Model, Effort: run.Run.Effort}, "sources-"+id)
	if err != nil {
		code, definitive, delay := intelligenceErrorCode(err)
		if code == "test_service_busy" {
			_ = s.Store.change(func(st *intelligenceState) error {
				st.SubmitAfter = s.now().Add(delay)
				return nil
			})
		}
		if definitive {
			s.failProvider(ctx, id, code)
		} else {
			s.fail(id, "unknown", code)
		}
		return
	}
	if !intelligenceRemoteID.MatchString(out.ID) {
		s.fail(id, "unknown", "response_uncertain")
		return
	}
	mismatch := out.mismatch(run.Run)
	err = s.Store.change(func(st *intelligenceState) error {
		r := st.Runs[id]
		if r.Run.Status != "submitting" {
			return ErrConflict
		}
		r.RemoteID = out.ID
		if mismatch != "" {
			// Preserve the validated ID privately, never poll or credit a
			// response associated with a different model or benchmark.
			now := s.now()
			r.Run.Status, r.Run.Phase, r.Run.ErrorCode, r.Run.FinishedAt = "unknown", "complete", mismatch, &now
			st.Runs[id] = r
			return nil
		}
		r.Run.Status, r.NextPoll = "running", s.now().Add(5*time.Second)
		if !out.ExpiresAt.IsZero() && out.ExpiresAt.Before(r.Deadline) {
			r.Deadline = out.ExpiresAt
		}
		st.Runs[id] = r
		return nil
	})
	if err == nil && mismatch == "" {
		s.consume(ctx, id, out)
	}
}

func (s *IntelligenceService) poll(ctx context.Context, r intelligenceRunRecord) {
	if !r.Deadline.After(s.now()) {
		s.fail(r.Run.ID, "unknown", "result_timeout")
		return
	}
	out, err := s.provider.Poll(ctx, r.RemoteID)
	if err != nil {
		code, definitive, delay := intelligenceErrorCode(err)
		if definitive && code == "task_unavailable" {
			s.fail(r.Run.ID, "unknown", code)
			return
		}
		if delay < 5*time.Second {
			delay = 5 * time.Second
		}
		_ = s.Store.change(func(st *intelligenceState) error {
			row := st.Runs[r.Run.ID]
			row.NextPoll = s.now().Add(delay)
			st.Runs[r.Run.ID] = row
			return nil
		})
		return
	}
	if out.ID != r.RemoteID {
		s.fail(r.Run.ID, "unknown", "response_uncertain")
		return
	}
	if code := out.mismatch(r.Run); code != "" {
		s.fail(r.Run.ID, "unknown", code)
		return
	}
	s.consume(ctx, r.Run.ID, out)
}

func nonnegativeMetric(v *int64) *int64 {
	if v == nil || *v < 0 || *v > 1e12 {
		return nil
	}
	n := *v
	return &n
}

func (s *IntelligenceService) consume(ctx context.Context, id string, out intelligenceRemoteResult) {
	if out.Status == "queued" || out.Status == "running" {
		_ = s.Store.change(func(st *intelligenceState) error {
			r := st.Runs[id]
			r.Run.Phase = "generating"
			if out.Phase == "classifying" {
				r.Run.Phase = "classifying"
			}
			r.NextPoll = s.now().Add(5 * time.Second)
			st.Runs[id] = r
			return nil
		})
		return
	}
	if out.Status == "failed" {
		s.failProvider(ctx, id, out.failureCode)
		return
	}
	if out.Status == "cancelled" {
		s.fail(id, "failed", "test_failed")
		return
	}
	if out.Status != "succeeded" {
		s.fail(id, "unknown", "response_uncertain")
		return
	}
	r, ok := s.Store.snapshot().Runs[id]
	if !ok || r.Run.Status != "running" {
		return
	}
	result := IntelligenceResult{}
	verdict := "unknown"
	var duration, input, output *int64
	if r.Run.Benchmark == "candy" {
		result.Answer = out.Candy.Answer
		if strings.TrimSpace(result.Answer) != "" && (out.Candy.Status == "passed" || out.Candy.Status == "incorrect") {
			verdict = out.Candy.Status
		}
		duration, input, output = out.Candy.DurationMS, out.Candy.InputTokens, out.Candy.OutputTokens
	} else {
		if strings.TrimSpace(out.Result.HTML) != "" {
			result.HTML = out.Result.HTML
			switch {
			case r.Run.Model != intelligenceLegacyModel || strings.Contains(out.Assessment.Label, "仅供参考"):
				verdict = "reference"
			case out.Assessment.Quality == "normal":
				verdict = "normal"
			case out.Assessment.Quality == "degraded" || out.Assessment.Quality == "suspicious":
				verdict = "degraded"
			}
		}
		duration, input, output = out.Result.DurationMS, out.Result.InputTokens, out.Result.OutputTokens
	}
	if err := s.Store.saveResult(id, result); err != nil {
		if errors.Is(err, ErrUnsafeIntelligenceResult) {
			s.fail(id, "failed", "result_unavailable")
		}
		// The remote ID remains durable; retry only the GET and result persistence.
		return
	}
	err := s.Store.change(func(st *intelligenceState) error {
		row := st.Runs[id]
		if row.Run.Status != "running" {
			return ErrConflict
		}
		now := s.now()
		row.Run.Status, row.Run.Phase, row.Run.Verdict = "succeeded", "complete", verdict
		row.Run.FinishedAt = &now
		row.Run.DurationMS, row.Run.InputTokens, row.Run.OutputTokens = nonnegativeMetric(duration), nonnegativeMetric(input), nonnegativeMetric(output)
		row.Run.HasResult, row.Run.HasHTML = true, result.HTML != ""
		if verdict == "unknown" {
			row.Run.ErrorCode = "assessment_unknown"
		}
		st.Runs[id] = row
		return nil
	})
	if err == nil {
		_ = s.Store.prune(s.now())
	}
}

func (s *IntelligenceService) failProvider(ctx context.Context, id, code string) {
	if code == "" {
		code = "test_failed"
	}
	st := s.Store.snapshot()
	run, ok := st.Runs[id]
	plan := st.Plans[run.Run.PlanID]
	if ok && plan.Plan.KeyStatus == "active" && plan.Secret != "" {
		if key, err := s.Store.decrypt(plan); err == nil {
			s.finishFailure(id, "failed", code, plan, s.readKeyFailure(ctx, key))
			return
		}
	}
	s.fail(id, "failed", code)
}

func (s *IntelligenceService) fail(id, status, code string) {
	s.finishFailure(id, status, code, intelligencePlanRecord{}, intelligenceKeyFailure{})
}

func (s *IntelligenceService) finishFailure(id, status, code string, checked intelligencePlanRecord, keyFailure intelligenceKeyFailure) {
	err := s.Store.change(func(st *intelligenceState) error {
		r, ok := st.Runs[id]
		if !ok || !intelligenceActive(r.Run.Status) {
			return ErrConflict
		}
		now := s.now()
		if keyFailure.code != "" {
			p, exists := st.Plans[r.Run.PlanID]
			// A concurrent edit may have changed limits or recovered the Key
			// while the read was in flight. Apply evidence only to that revision.
			if exists && p.Plan.Revision == checked.Plan.Revision && p.Plan.KeyID == checked.Plan.KeyID && p.Secret == checked.Secret {
				if keyFailure.status != "" {
					code = keyFailure.code
					p.Plan.Enabled, p.Plan.KeyStatus = false, keyFailure.status
					p.Plan.Revision++
				} else if keyFailure.resetAt.After(now) {
					code = keyFailure.code
					if p.Plan.CandySeconds > 0 && p.Plan.NextCandy.Before(keyFailure.resetAt) {
						p.Plan.NextCandy = keyFailure.resetAt
					}
					if p.Plan.PelicanSeconds > 0 && p.Plan.NextPelican.Before(keyFailure.resetAt) {
						p.Plan.NextPelican = keyFailure.resetAt
					}
					// Close unsubmitted rounds in the same transaction so that
					// workers holding an earlier snapshot cannot send them early.
					for pendingID, pending := range st.Runs {
						if pending.Run.PlanID != r.Run.PlanID || pending.Run.Status != "queued" || pending.Run.Trigger != "scheduled" {
							continue
						}
						pending.Run.Status, pending.Run.Phase, pending.Run.Verdict = "failed", "complete", "unknown"
						pending.Run.ErrorCode, pending.Run.FinishedAt = code, &now
						st.Runs[pendingID] = pending
					}
				}
				st.Plans[r.Run.PlanID] = p
			}
		}
		r.Run.Status, r.Run.Phase, r.Run.Verdict = status, "complete", "unknown"
		r.Run.ErrorCode, r.Run.FinishedAt = code, &now
		st.Runs[id] = r
		return nil
	})
	if err == nil || errors.Is(err, ErrConflict) {
		_ = s.Store.prune(s.now())
	}
}
