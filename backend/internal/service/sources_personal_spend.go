package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/google/uuid"
	"github.com/tidwall/gjson"
)

func (s *APIKeyService) TeamSimpleMode() bool {
	return s != nil && s.cfg != nil && s.cfg.RunMode == config.RunModeSimple
}

// A marker spans the handler and every detached billing task. Its owner is
// shared across the process, never a per-request transaction or user lock.
type personalSpendStore interface {
	RegisterPersonalSpend(context.Context, int64, string, int64, string) (bool, int, func(bool), error)
	FinishPersonalSpend(context.Context, int64, string, bool) error
	DispatchPersonalSpend(context.Context, int64, string, int64, int) error
	ObservePersonalSpend(context.Context, int64, string, int64, string, int) error
	CheckPersonalEstimate(context.Context, int64, string, float64) error
}
type personalSpendKey struct{}
type personalSpend struct {
	store    personalSpendStore
	user     int64
	ownerPID int
	id       string
	refs     atomic.Int64
	funded   bool
	release  func(bool)
	mu       sync.Mutex
	sequence int64
	outcome  string
	consumed bool
	queued   atomic.Bool
}

func (p *personalSpend) done() {
	if p.refs.Add(-1) != 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	p.mu.Lock()
	rejected := (p.outcome == "rejected" || p.outcome == "unsent") && !p.consumed && !p.queued.Load()
	p.mu.Unlock()
	err := p.store.FinishPersonalSpend(ctx, p.user, p.id, rejected)
	if err != nil && ctx.Err() == nil {
		err = p.store.FinishPersonalSpend(ctx, p.user, p.id, rejected)
	}
	p.release(err != nil)
	if err != nil {
		logger.LegacyPrintf("service.billing_cache", "personal spend cleanup deferred for reconciliation")
	}
}

// Copy only the billing identity to worker contexts. The original request
// object and its potentially large body must not cross the queue boundary.
func CarryPersonalSpend(parent, base context.Context) context.Context {
	if p := personalSpendFrom(parent); p != nil {
		p.queued.Store(true)
		base = context.WithValue(base, personalSpendKey{}, p)
		return context.WithValue(base, personalSequenceKey{}, PersonalDispatchSequence(parent))
	}
	return base
}

type personalSequenceKey struct{}

func PersonalDispatchSequence(ctx context.Context) int64 {
	p := personalSpendFrom(ctx)
	if p == nil {
		return 0
	}
	if seq, ok := ctx.Value(personalSequenceKey{}).(int64); ok {
		return seq
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.sequence
}

func HasPersonalSpend(ctx context.Context) bool { return personalSpendFrom(ctx) != nil }

func PersonalDispatchBlocked(ctx context.Context) bool {
	p := personalSpendFrom(ctx)
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.outcome == "unknown" || p.outcome == "sent" || p.outcome == "received"
}

func PersonalSpendID(ctx context.Context, user int64) string {
	if p := personalSpendFrom(ctx); p != nil && p.user == user {
		return p.id
	}
	return ""
}

func BeginPersonalDispatch(ctx context.Context) error {
	p := personalSpendFrom(ctx)
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.refs.Load() <= 0 {
		return ErrBillingServiceUnavailable
	}
	switch p.outcome {
	case "", "rejected", "unsent", "next":
	default:
		return ErrPersonalDispatchBlocked
	}
	if err := p.store.DispatchPersonalSpend(ctx, p.user, p.id, p.sequence+1, p.ownerPID); err != nil {
		p.outcome = "unknown"
		return err
	}
	p.sequence++
	p.outcome = "sent"
	return nil
}

var ErrPersonalDispatchBlocked = errors.New("previous upstream submission has no verified retry authorization")

func ObservePersonalDispatch(ctx context.Context, status int) {
	outcome := "unknown"
	switch status {
	case 400, 401, 402, 403, 404, 405, 413, 415, 422, 429:
		outcome = "rejected"
	default:
		if status >= 200 && status < 300 {
			outcome = "received"
		}
	}
	observePersonalAttempt(ctx, outcome, status)
}

// A successful HTTP response is not permission to repeat an inference.
// Only the protocol owner may advance after validating a completed step.
func completePersonalStep(ctx context.Context) {
	observePersonalAttempt(ctx, "next", 0)
}

func explicitPersonalRateRejection(payload []byte) bool {
	if !gjson.ValidBytes(payload) || !uniqueRejectionJSON(payload) {
		return false
	}
	root := gjson.ParseBytes(payload)
	if status := root.Get("response.status"); status.Exists() && status.String() != "failed" {
		return false
	}
	if root.Get("usage").Exists() || root.Get("response.usage").Exists() ||
		root.Get("response.output.#").Int() != 0 || root.Get("output.#").Int() != 0 || root.Get("choices").Exists() || root.Get("response.choices").Exists() {
		return false
	}
	for _, path := range []string{"error", "response.error"} {
		e := root.Get(path)
		if e.Get("status").Int() == 429 || e.Get("status_code").Int() == 429 || e.Get("code").String() == "rate_limit_exceeded" {
			resp := &http.Response{StatusCode: 429, Body: io.NopCloser(strings.NewReader(`{"error":` + e.Raw + `}`))}
			return VerifiedRejectionStatus(resp) == 429
		}
	}
	return false
}

// The HTTP transport must distinguish pre-connect failures from a broken
// connection after a write. A zero status by itself proves neither case.
func TracePersonalDispatch(req *http.Request) (*http.Request, func(*http.Response, error)) {
	if !HasPersonalSpend(req.Context()) {
		return req, nil
	}
	traced, delivery := traceHTTPUpstreamDelivery(req)
	sequence := PersonalDispatchSequence(req.Context())
	bound := context.WithValue(req.Context(), personalSequenceKey{}, sequence)
	var once sync.Once
	return traced, func(resp *http.Response, err error) {
		once.Do(func() {
			switch {
			case err == nil && resp != nil:
				if OpenAIImagesEndpointFromContext(bound) && verifiedImageCapacityRejection(resp) {
					observePersonalAttempt(bound, "rejected", resp.StatusCode)
				} else {
					ObservePersonalDispatch(bound, VerifiedRejectionStatus(resp))
				}
			case err != nil && resp == nil && openAIUpstreamAttemptDefinitelyUnsent(delivery, err):
				observePersonalAttempt(bound, "unsent", 0)
			default:
				ObservePersonalDispatch(bound, 0)
			}
		})
	}
}

func observePersonalAttempt(ctx context.Context, outcome string, status int) {
	p := personalSpendFrom(ctx)
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if seq, ok := ctx.Value(personalSequenceKey{}).(int64); ok && seq != p.sequence {
		return
	}
	if outcome == "next" || outcome == "stream_rejected" {
		if outcome == "stream_rejected" {
			// HTTP 200 accepted this whole turn. No single SSE frame proves that
			// earlier frames or unrecognized protocol extensions consumed nothing.
			// Keep the original attempt and let only its verified bill settle it.
			return
		}
		if p.outcome != "received" {
			return
		}
		if outcome == "next" {
			p.consumed = true
		}
	} else if p.outcome != "sent" {
		return
	}
	write, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
	defer cancel()
	if err := p.store.ObservePersonalSpend(write, p.user, p.id, p.sequence, outcome, status); err != nil {
		p.outcome = "unknown"
		logger.LegacyPrintf("service.billing_cache", "personal attempt requires reconciliation")
		return
	}
	if outcome == "stream_rejected" {
		outcome = "rejected"
	}
	p.outcome = outcome
}

func personalSpendFrom(ctx context.Context) *personalSpend {
	if ctx == nil {
		return nil
	}
	p, _ := ctx.Value(personalSpendKey{}).(*personalSpend)
	return p
}

// AcquirePersonalSpend must be called before the handler yields its reference.
func AcquirePersonalSpend(ctx context.Context) func() {
	p := personalSpendFrom(ctx)
	if p == nil {
		return noopRelease
	}
	for n := p.refs.Load(); n > 0; n = p.refs.Load() {
		if p.refs.CompareAndSwap(n, n+1) {
			return sync.OnceFunc(p.done)
		}
	}
	return noopRelease
}

func beginPersonalSpend(ctx context.Context, users UserRepository, userID int64, keyID ...int64) (context.Context, func(), error) {
	store, ok := users.(personalSpendStore)
	if !ok || ctx == nil {
		return ctx, noopRelease, nil
	}
	if p := personalSpendFrom(ctx); p != nil {
		if p.user != userID || p.refs.Load() <= 0 {
			return ctx, noopRelease, ErrBillingServiceUnavailable
		}
		return ctx, AcquirePersonalSpend(ctx), nil
	}
	p := &personalSpend{store: store, user: userID, id: uuid.NewString()}
	p.refs.Store(1)
	var err error
	var key int64
	if len(keyID) > 0 {
		key = keyID[0]
	}
	p.funded, p.ownerPID, p.release, err = store.RegisterPersonalSpend(ctx, userID, p.id, key, resolveUsageBillingRequestID(ctx, ""))
	if err != nil {
		return ctx, noopRelease, err
	}
	return context.WithValue(ctx, personalSpendKey{}, p), sync.OnceFunc(p.done), nil
}

func PersonalEstimateRequired(ctx context.Context) bool {
	p := personalSpendFrom(ctx)
	return p != nil && p.funded
}

func (s *APIKeyService) BeginPersonalSpend(ctx context.Context, userID int64, keyID ...int64) (context.Context, func(), error) {
	if s == nil || s.TeamSimpleMode() {
		return ctx, noopRelease, nil
	}
	return beginPersonalSpend(ctx, s.userRepo, userID, keyID...)
}

// Error status is only a candidate rejection. Inspect a bounded complete body
// before authorizing another paid submission; preserve every byte for the owner.
func VerifiedRejectionStatus(resp *http.Response) int {
	if resp == nil {
		return 0
	}
	switch resp.StatusCode {
	case 400, 401, 402, 403, 404, 405, 413, 415, 422, 429:
	default:
		return resp.StatusCode
	}
	return inspectRejectionBody(resp, verifiedRejectionBody)
}

// Unlike 4xx responses, an overloaded proxy may have already sent the request.
// Only explicit refusal codes in a complete error-only image response qualify.
func verifiedImageCapacityRejection(resp *http.Response) bool {
	if resp.StatusCode != http.StatusBadGateway && resp.StatusCode != http.StatusServiceUnavailable {
		return false
	}
	return inspectRejectionBody(resp, func(status int, body []byte) int {
		if verifiedRejectionBody(status, body) != status {
			return 0
		}
		switch gjson.GetBytes(body, "error.code").String() {
		case "server_is_overloaded", "slow_down", "rate_limit_exceeded", "no_available_channel", "no_available_accounts", "model_not_found":
			return status
		}
		return 0
	}) != 0
}

func inspectRejectionBody(resp *http.Response, verify func(int, []byte) int) int {
	if resp.Body == nil {
		return 0
	}
	original := resp.Body
	const limit = 1 << 20
	timer := time.AfterFunc(3*time.Second, func() { _ = original.Close() })
	body, err := io.ReadAll(io.LimitReader(original, limit+1))
	timer.Stop()
	resp.Body = &rejectionReplayBody{Reader: io.MultiReader(bytes.NewReader(body), original), Closer: original}
	if err != nil || len(body) > limit {
		return 0
	}
	return verify(resp.StatusCode, body)
}

// Callers must separately establish that the entire response was read.
func verifiedRejectionBody(status int, body []byte) int {
	if !gjson.ValidBytes(body) || !uniqueRejectionJSON(body) {
		return 0
	}
	root := gjson.ParseBytes(body)
	if !root.IsObject() || !root.Get("error").IsObject() {
		return 0
	}
	// Unknown fields may encode provider-specific usage or generated artifacts.
	// Trust only the common error envelope, never a contradictory success shape.
	safe := true
	root.ForEach(func(key, value gjson.Result) bool {
		switch key.String() {
		case "error":
		case "type", "object":
			if value.Type != gjson.String || value.String() != "error" {
				safe = false
			}
		case "request_id":
			if value.Type != gjson.String {
				safe = false
			}
		default:
			safe = false
		}
		return safe
	})
	if !safe {
		return 0
	}
	e := root.Get("error")
	e.ForEach(func(key, value gjson.Result) bool {
		switch key.String() {
		case "message", "type", "code", "param", "status", "status_code":
			if value.IsObject() || value.IsArray() {
				safe = false
			}
		default:
			safe = false
		}
		return safe
	})
	for _, path := range []string{"error.status", "error.status_code"} {
		if v := root.Get(path); v.Exists() && (v.Type != gjson.Number || v.Float() != float64(status)) {
			safe = false
		}
	}
	if !safe || !validRejectionSignal(e, status) {
		return 0
	}
	return status
}

type rejectionReplayBody struct {
	io.Reader
	io.Closer
}

// JSON duplicate members are ambiguous evidence even when a parser accepts them.
func uniqueRejectionJSON(body []byte) bool {
	d := json.NewDecoder(bytes.NewReader(body))
	var walk func() bool
	walk = func() bool {
		token, err := d.Token()
		if err != nil {
			return false
		}
		delim, ok := token.(json.Delim)
		if !ok {
			return true
		}
		switch delim {
		case '{':
			seen := map[string]bool{}
			for d.More() {
				k, err := d.Token()
				if err != nil {
					return false
				}
				name, ok := k.(string)
				if !ok || seen[name] {
					return false
				}
				seen[name] = true
				if !walk() {
					return false
				}
			}
		case '[':
			for d.More() {
				if !walk() {
					return false
				}
			}
		default:
			return false
		}
		_, err = d.Token()
		return err == nil
	}
	return walk()
}

// Status and field presence alone never prove that an inference was rejected.
func validRejectionSignal(e gjson.Result, status int) bool {
	valid := false
	for _, name := range []string{"message", "type", "code"} {
		v := e.Get(name)
		if !v.Exists() {
			continue
		}
		if v.Type == gjson.Number {
			if name != "code" || v.Float() != float64(status) {
				return false
			}
			valid = true
			continue
		}
		if v.Type != gjson.String {
			continue
		}
		text := strings.TrimSpace(v.String())
		if text == "" {
			continue
		}
		switch strings.ToLower(text) {
		case "success", "successful", "ok", "completed", "200", "201", "202", "0":
			return false
		}
		if name == "code" {
			if code, err := strconv.ParseFloat(text, 64); err == nil && code != float64(status) {
				return false
			}
		}
		valid = true
	}
	return valid
}

// The same deadline covers decompressor initialization and refusal validation.
// Closing the original wire body interrupts gzip.NewReader as well as reads.
func StartProtectedResponseInspection(ctx context.Context, resp *http.Response) func() {
	if resp == nil || resp.Body == nil || (!HasPersonalSpend(ctx) && !IsTeamRequest(ctx)) {
		return func() {}
	}
	switch resp.StatusCode {
	case 400, 401, 402, 403, 404, 405, 413, 415, 422, 429:
	default:
		return func() {}
	}
	body := resp.Body
	timer := time.AfterFunc(3*time.Second, func() { _ = body.Close() })
	return func() { timer.Stop() }
}
