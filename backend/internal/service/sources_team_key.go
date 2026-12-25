package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/sourcesteams"
	"github.com/google/uuid"
	"github.com/tidwall/gjson"
)

// '.' and ':' are outside the personal custom-key alphabet. The stored value
// cannot be presented as a credential, even to the legacy lookup path.
const teamCredentialPrefix = "sk-team."
const teamStoredPrefix = ":team:"

// AcquireTeamDepositFence excludes live personal balance reservations while a
// transfer commits and invalidates its cache. The marker is larger than every
// NUMERIC(20,8) balance and is accepted only for an empty reservation set.
// It has no effect on requests that skip native inflight reservations.
func (s *BillingCacheService) AcquireTeamDepositFence(ctx context.Context, userID int64) (func(), error) {
	if s == nil || userID <= 0 {
		return nil, ErrBillingServiceUnavailable
	}
	cache, ok := s.cache.(InflightBalanceReservationCache)
	if !ok || cache == nil {
		return nil, ErrBillingServiceUnavailable
	}
	id := uuid.NewString()
	reserveCtx, cancel := context.WithTimeout(ctx, inflightReservationReserveTimeout)
	defer cancel()
	ok, _, err := cache.ReserveInflightBalance(reserveCtx, userID, id, 1e12, 0, time.Minute)
	if err != nil {
		return nil, ErrBillingServiceUnavailable
	}
	if !ok {
		return nil, sourcesteams.ErrBusy
	}
	return sync.OnceFunc(func() {
		releaseCtx, cancel := context.WithTimeout(context.Background(), inflightReservationReleaseTimeout)
		defer cancel()
		if err := cache.ReleaseInflightBalance(releaseCtx, userID, id); err != nil {
			slog.Error("team transfer reservation release failed")
		}
	}), nil
}

func NewTeamCredential() (plain, digest, prefix string, err error) {
	var secret [32]byte
	if _, err = rand.Read(secret[:]); err != nil {
		return
	}
	plain = teamCredentialPrefix + hex.EncodeToString(secret[:])
	prefix = plain[:len(teamCredentialPrefix)+8]
	digest = teamDigest(plain)
	return
}

func teamDigest(plain string) string {
	sum := sha256.Sum256([]byte("team-key\x00" + plain))
	return teamStoredPrefix + plain[:len(teamCredentialPrefix)+8] + ":" + hex.EncodeToString(sum[:])
}

type TeamKeyBinding struct {
	TeamID, MemberID, WalletID, KeyID, GroupID int64
}

type TeamHold struct {
	TeamKeyBinding
	ID, RequestID    string
	CredentialDigest string `json:"-"`
	ExplicitZero     bool
	ReconciledBy     int64 `json:"-"`
}

type teamKeyStore interface {
	TeamKeyScope(context.Context, int64, int64) (TeamKeyBinding, float64, error)
	ReserveTeam(context.Context, TeamHold, float64) error
	DispatchTeam(context.Context, TeamHold) error
	ObserveTeam(context.Context, TeamHold, string, string, string) error
	ReleaseTeam(context.Context, TeamHold) error
}

func (s *APIKeyService) ReconcileTeamHold(ctx context.Context, tx *sql.Tx, team, actor int64, id string) (bool, error) {
	if s == nil {
		return false, ErrBillingServiceUnavailable
	}
	store, ok := s.apiKeyRepo.(interface {
		ReconcileTeamHold(context.Context, *sql.Tx, int64, int64, string) (bool, error)
	})
	if !ok {
		return false, ErrBillingServiceUnavailable
	}
	return store.ReconcileTeamHold(ctx, tx, team, actor, id)
}

// This object belongs to one authenticated request only. Neither the key nor
// the temporary active view of the non-login wallet enters either auth cache.
type teamRequest struct {
	store                               teamKeyStore
	hold                                TeamHold
	mu                                  sync.Mutex
	reserved, sent, closed, handedOff   bool
	meterSeen, meterValid, explicitZero bool
	meterConflict                       bool
	reportedOutput                      int64
	reportedInput                       int64
	visibleOutput                       bool
	pendingRejection                    string
	dispatchSequence                    uint64
}

func (k *APIKey) IsTeamKey() bool { return k != nil && k.team != nil }
func (t *teamRequest) matches(k *APIKey, u *User, g *Group) bool {
	return k != nil && u != nil && g != nil && k.GroupID != nil && t.hold.KeyID == k.ID &&
		t.hold.WalletID == k.UserID && k.UserID == u.ID && u.Role == "team_wallet" &&
		t.hold.GroupID == g.ID && g.ID == *k.GroupID && g.SubscriptionType == SubscriptionTypeStandard
}

func (s *APIKeyService) lookupTeamCredential(ctx context.Context, key string) (*APIKey, error) {
	store, ok := s.apiKeyRepo.(teamKeyStore)
	if !ok || s.cfg == nil || s.cfg.RunMode == config.RunModeSimple || len(key) != len(teamCredentialPrefix)+64 {
		return nil, ErrAPIKeyNotFound
	}
	digest := teamDigest(key)
	k, err := s.lookupAPIKeyForAuth(ctx, digest)
	if err != nil {
		return nil, err
	}
	if k == nil || k.User == nil || k.User.Role != "team_wallet" || k.User.Status != "disabled" || !k.IsActive() || k.GroupID == nil || k.IsSmartRouting() || k.HasRateLimits() {
		return nil, ErrAPIKeyNotFound
	}
	binding, available, err := store.TeamKeyScope(ctx, k.ID, *k.GroupID)
	if err != nil {
		return nil, err
	}
	t := &teamRequest{store: store, hold: TeamHold{TeamKeyBinding: binding, CredentialDigest: digest}}
	if !t.matches(k, k.User, k.Group) {
		return nil, ErrAPIKeyNotFound
	}
	k.team = t
	k.Key = key
	k.User.Status = StatusActive
	k.User.Balance = available
	s.compileAPIKeyIPRules(k)
	return k, nil
}

type teamContextKey struct{}

func (k *APIKey) WithTeamRequest(ctx context.Context, idempotencyKey string) context.Context {
	if !k.IsTeamKey() {
		return ctx
	}
	if idempotencyKey != "" {
		sum := sha256.Sum256([]byte(idempotencyKey))
		k.team.hold.RequestID = "team:" + hex.EncodeToString(sum[:28])
	} else {
		k.team.hold.RequestID = resolveUsageBillingRequestID(ctx, "")
	}
	return context.WithValue(ctx, teamContextKey{}, k.team)
}
func teamFromContext(ctx context.Context) *teamRequest {
	if ctx == nil {
		return nil
	}
	t, _ := ctx.Value(teamContextKey{}).(*teamRequest)
	return t
}
func IsTeamRequest(ctx context.Context) bool { return teamFromContext(ctx) != nil }

func (k *APIKey) ReserveTeamRequest(ctx context.Context, amount float64) (context.Context, func(), error) {
	t := teamFromContext(ctx)
	if t == nil || k.team != t || !t.matches(k, k.User, k.Group) || !validCost(amount) {
		return ctx, noopRelease, ErrBillingServiceUnavailable
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.reserved || t.closed {
		return ctx, noopRelease, ErrBillingServiceUnavailable
	}
	t.hold.ID = uuid.NewString()
	if err := t.store.ReserveTeam(ctx, t.hold, amount); err != nil {
		return ctx, noopRelease, err
	}
	t.reserved = true
	return ctx, t.finish, nil
}

// The transport is the final admission point after the account queue. Only an
// explicit rejection permits a second attempt. A timeout or interrupted stream
// leaves the durable hold in place for reconciliation.
func BeginTeamUpstream(ctx context.Context) error {
	t := teamFromContext(ctx)
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.reserved || t.sent || t.closed {
		return ErrBillingServiceUnavailable
	}
	if t.pendingRejection != "" {
		if t.handedOff || !t.observe("rejected", t.pendingRejection, "") {
			return ErrBillingServiceUnavailable
		}
		t.pendingRejection = ""
	}
	if err := t.store.DispatchTeam(ctx, t.hold); err != nil {
		return err
	}
	t.sent = true
	t.dispatchSequence++
	t.meterSeen, t.meterValid, t.explicitZero = false, false, false
	t.meterConflict, t.reportedOutput, t.reportedInput = false, 0, 0
	t.visibleOutput = false
	return nil
}

func ObserveTeamResponse(ctx context.Context, status int, upstreamRef ...string) {
	t := teamFromContext(ctx)
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.observeResponseLocked(status, upstreamRef...)
}

func (t *teamRequest) observeResponseLocked(status int, upstreamRef ...string) {
	if !t.sent || t.closed {
		return
	}
	phase, reason := "sent", "response_headers"
	switch status {
	case 400, 401, 403, 404, 405, 413, 415, 422, 429:
		phase, reason = "rejected", "http_"+strconv.Itoa(status)
	default:
		if status < 200 || status >= 300 {
			phase, reason = "unknown", "http_"+strconv.Itoa(status)
		}
	}
	ref := ""
	if len(upstreamRef) > 0 {
		ref = upstreamRef[0]
	}
	if phase == "rejected" {
		// Status alone arrives before usage in a possible paid error body.
		// Do not authorize a release until the handler confirms no billing.
		if t.observe("sent", reason, ref) {
			t.sent = false
			t.pendingRejection = reason
		}
		return
	}
	t.observe(phase, reason, ref)
}

// Each transport observer belongs to one dispatched generation and is idempotent.
func TraceTeamResponse(ctx context.Context) func(int, string) {
	t := teamFromContext(ctx)
	if t == nil {
		return func(int, string) {}
	}
	t.mu.Lock()
	seq := t.dispatchSequence
	t.mu.Unlock()
	var once sync.Once
	return func(status int, ref string) {
		once.Do(func() {
			t.mu.Lock()
			defer t.mu.Unlock()
			if t.dispatchSequence != seq {
				return
			}
			t.observeResponseLocked(status, ref)
		})
	}
}

func (t *teamRequest) observe(phase, reason, ref string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := t.store.ObserveTeam(ctx, t.hold, phase, reason, ref); err != nil {
		slog.Error("team request evidence write failed")
		return false
	}
	return true
}

// Read the raw frame before protocol conversion synthesizes empty counters.
// Never retain the response body. Only a complete numeric zero report at
// completion is evidence of an explicitly unmetered response.
func (t *teamRequest) observeMeter(body []byte, event string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.visibleOutput {
		t.visibleOutput = openAIStreamDataStartsVisibleOutput(openAIWSPayloadStringView(body), event)
		if event == "" {
			t.visibleOutput = t.visibleOutput || openAIResponsesOutputHasVisibleProduct(gjson.GetBytes(body, "output")) ||
				gjson.GetBytes(body, "choices.0.delta.content").String() != "" || gjson.GetBytes(body, "choices.0.message.content").String() != ""
		}
	}
	terminal := event == "response.completed" || event == "response.done" || event == ""
	if !terminal && !isUpstreamResponseModelTerminalEvent(event) {
		return
	}
	var valid, zero bool
	var reported int64
	if gjson.ValidBytes(body) {
		for _, path := range []string{"usage", "response.usage", "data.usage", "data.response.usage"} {
			v := gjson.GetBytes(body, path)
			if !v.IsObject() {
				continue
			}
			var input int64
			input, reported, valid = teamTokenCounts(v)
			zero = terminal && valid && input == 0 && reported == 0
			if !valid || (t.meterValid && (t.reportedOutput != reported || t.reportedInput != input)) {
				t.meterConflict = true
			}
			t.reportedInput = input
			if valid {
				t.meterValid = true
				t.reportedOutput = reported
			}
		}
	}
	t.meterSeen = true
	if valid {
		t.meterValid = true
		t.explicitZero = zero
		t.reportedOutput = reported
	}
}

// Responses and Chat use different names for the same two counters. A
// provider may count reasoning inside output or separately. An independent
// reasoning count must explain the entire difference, never part of it.
func teamTokenCounts(v gjson.Result) (int64, int64, bool) {
	counter := func(paths ...string) (int64, bool) {
		var n int64
		found := false
		for _, path := range paths {
			field := v.Get(path)
			if !field.Exists() {
				continue
			}
			value, err := strconv.ParseUint(field.Raw, 10, 31)
			if field.Type != gjson.Number || err != nil || (found && n != int64(value)) {
				return 0, false
			}
			n, found = int64(value), true
		}
		return n, found
	}
	input, hasInput := counter("input_tokens", "prompt_tokens")
	output, hasOutput := counter("output_tokens", "completion_tokens")
	if !hasInput || !hasOutput {
		return 0, 0, false
	}
	reasoning := int64(0)
	if v.Get("output_tokens_details.reasoning_tokens").Exists() || v.Get("completion_tokens_details.reasoning_tokens").Exists() {
		var ok bool
		reasoning, ok = counter("output_tokens_details.reasoning_tokens", "completion_tokens_details.reasoning_tokens")
		if !ok {
			return 0, 0, false
		}
	}
	if v.Get("total_tokens").Exists() {
		total, ok := counter("total_tokens")
		if !ok {
			return 0, 0, false
		}
		if total != input+output {
			if reasoning <= 0 || total != input+output+reasoning {
				return 0, 0, false
			}
			return input, output + reasoning, true
		}
	}
	return input, output, reasoning <= output
}

func AcquireTeamUsage(ctx context.Context) {
	if t := teamFromContext(ctx); t != nil {
		t.mu.Lock()
		t.handedOff = true
		t.mu.Unlock()
	}
}

func (t *teamRequest) finish() {
	t.mu.Lock()
	if t.closed || !t.reserved {
		t.mu.Unlock()
		return
	}
	t.closed = true
	release := !t.sent && !t.handedOff
	unknown := t.sent && !t.handedOff
	rejection := t.pendingRejection
	t.mu.Unlock()
	if unknown {
		t.observe("unknown", "no_final_receipt", "")
	}
	if release {
		if rejection != "" && !t.observe("rejected", rejection, "") {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := t.store.ReleaseTeam(ctx, t.hold); err != nil {
			slog.Error("team reservation release failed")
		}
	}
}

func (t *teamRequest) billingHold(p *postUsageBillingParams, log *UsageLog) (*TeamHold, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.reserved || log == nil || p.User == nil || p.APIKey == nil || !t.matches(p.APIKey, p.User, p.APIKey.Group) ||
		log.UserID != t.hold.WalletID || log.APIKeyID != t.hold.KeyID || log.GroupID == nil || *log.GroupID != t.hold.GroupID ||
		p.IsSubscriptionBill || p.Subscription != nil || p.SimpleModeKeyRateLimitOnly || p.BalanceAlreadyReserved || p.DeepSeekTools != nil ||
		p.UpstreamRejectionReservationID != "" || p.Cost == nil || (p.Cost.ActualCost != 0 && !validCost(p.Cost.ActualCost)) ||
		strings.TrimSpace(t.hold.RequestID) == "" {
		return nil, errors.New("invalid team settlement")
	}
	h := t.hold
	h.ExplicitZero = t.explicitZero && !t.visibleOutput
	if t.meterConflict || (t.meterSeen && (!t.meterValid || t.reportedOutput != int64(log.OutputTokens) ||
		t.reportedInput != int64(log.InputTokens)+int64(log.CacheReadTokens)+int64(log.CacheCreationTokens))) ||
		(t.visibleOutput && log.OutputTokens <= 0) || (log.TotalTokens() == 0 && !h.ExplicitZero && p.Cost.ActualCost == 0) {
		t.observe("unknown", "missing_usage", "")
		return nil, ErrBillingServiceUnavailable
	}
	return &h, nil
}
