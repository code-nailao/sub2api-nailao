package service

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai_compat"
)

const (
	capabilityTimeout       = 20 * time.Second
	capabilityCooldown      = 5 * time.Minute
	capabilityLifetime      = 30 * time.Minute
	capabilityMaxConcurrent = 2
	capabilityMaxRecords    = 1024
	capabilityMaxBody       = 128 << 10
)

var (
	capabilityKinds     = []string{"image", "audio_wav", "audio_pcm", "audio_mp3", "image_wav", "clock_call", "clock", "video_read_call", "video", "video_audio", "persistent", "persistent_disabled"}
	capabilityModelName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.:_/@+-]{0,159}$`)
	// A route identifier leaves the process. Never expose a reusable hash of a credential.
	capabilityRouteSecret = rand.Text()
)

type AccountCapabilityRequest struct {
	Ticket          string `json:"ticket,omitempty"`
	Reviewed        bool   `json:"reviewed_previous,omitempty"`
	OperatorID      int64  `json:"-"`
	ModelID         string `json:"model_id"`
	Protocol        string `json:"protocol"`
	RouteID         string `json:"route_id"`
	Capability      string `json:"capability"`
	ConfirmCost     bool   `json:"confirm_cost"`
	ConfirmMaxTurns int    `json:"confirm_max_turns"`
}

type AccountCapabilityReport struct {
	Ticket          string                    `json:"ticket,omitempty"`
	PreviousUnknown bool                      `json:"previous_unknown,omitempty"`
	RetryAfter      *time.Time                `json:"retry_after,omitempty"`
	Health          *accountCapabilityResult  `json:"health,omitempty"`
	Model           string                    `json:"model"`
	Protocol        string                    `json:"protocol"`
	RouteID         string                    `json:"route_id,omitempty"`
	Busy            bool                      `json:"busy"`
	Results         []accountCapabilityResult `json:"results"`
}

type accountCapabilityResult struct {
	Capability string     `json:"capability"`
	MaxTurns   int        `json:"max_turns"`
	Turns      int        `json:"turns,omitempty"`
	Stage      string     `json:"stage,omitempty"`
	Status     string     `json:"status"`
	Limitation string     `json:"limitation,omitempty"`
	CheckedAt  *time.Time `json:"checked_at,omitempty"`
	ExpiresAt  *time.Time `json:"expires_at,omitempty"`
	RetryAt    *time.Time `json:"retry_at,omitempty"`
	DurationMS int64      `json:"duration_ms"`
	HTTPStatus int        `json:"http_status,omitempty"`
	TimedOut   bool       `json:"timed_out,omitempty"`
}

type capabilityKey struct {
	route, kind string
}

// Owned only by the admin test service. No gateway memory, recovery, or health writes.
// Never evict a live cooldown to admit a different check.
type accountCapabilityChecks struct {
	mu      sync.Mutex
	active  map[int64]bool
	results map[capabilityKey]accountCapabilityResult
}

func (m *accountCapabilityChecks) begin(id int64, key capabilityKey, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.active == nil {
		m.active = make(map[int64]bool)
		m.results = make(map[capabilityKey]accountCapabilityResult)
	}
	if m.active[id] || len(m.active) >= capabilityMaxConcurrent {
		return infraerrors.TooManyRequests("CAPABILITY_BUSY", "A capability check is in progress")
	}
	if last, ok := m.results[key]; ok && now.Before(*last.RetryAt) {
		return infraerrors.TooManyRequests("CAPABILITY_COOLDOWN", "This check is cooling down")
	}
	if len(m.results)+len(m.active) >= capabilityMaxRecords {
		for k, r := range m.results {
			if !now.Before(*r.ExpiresAt) {
				delete(m.results, k)
			}
		}
		if len(m.results)+len(m.active) >= capabilityMaxRecords {
			return infraerrors.TooManyRequests("CAPABILITY_BUSY", "Capability history is full")
		}
	}
	m.active[id] = true
	return nil
}

func (m *accountCapabilityChecks) finish(id int64, key capabilityKey, result accountCapabilityResult, start time.Time) {
	now := time.Now().UTC()
	retry, expiry := now.Add(capabilityCooldown), now.Add(capabilityLifetime)
	result.Capability, result.CheckedAt, result.RetryAt, result.ExpiresAt = key.kind, &now, &retry, &expiry
	result.DurationMS = now.Sub(start).Milliseconds()
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.active, id)
	m.results[key] = result
}

type capabilityRoute struct {
	account                                          *Account
	model, protocol, endpoint, proxy, id, limitation string
}

// An old single-turn consent must never authorize additional billable turns.
// The client confirms the server's ceiling; it cannot configure a loop.
func capabilityMaxTurns(kind string) int {
	switch kind {
	case "clock":
		return 2
	case "video", "video_audio":
		return 3 // optional metadata, read, then answer
	default:
		return 1
	}
}

func (r capabilityRoute) restriction(kind string) string {
	if r.limitation != "" {
		return r.limitation
	}
	switch kind {
	case "health", "image", "audio_wav", "audio_mp3", "image_wav":
		return ""
	}
	if r.protocol != APIProtocolResponses {
		return "responses_only"
	}
	if (kind == "persistent" || kind == "persistent_disabled") && openai.GPT63ModelID(r.model) == "" {
		return "astra_only"
	}
	return ""
}

func (m *accountCapabilityChecks) report(r capabilityRoute) *AccountCapabilityReport {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := &AccountCapabilityReport{Model: r.model, Protocol: r.protocol, RouteID: r.id, Busy: m.active[r.account.ID] || len(m.active) >= capabilityMaxConcurrent}
	now := time.Now()
	if last, ok := m.results[capabilityKey{r.id, "health"}]; ok && now.Before(*last.ExpiresAt) {
		out.Health = &last
	}
	for _, kind := range capabilityKinds {
		limit := r.restriction(kind)
		result, ok := m.results[capabilityKey{r.id, kind}]
		if limit != "" || !ok || !now.Before(*result.ExpiresAt) {
			result = accountCapabilityResult{Capability: kind, Status: "untested", Limitation: limit}
		}
		result.MaxTurns = capabilityMaxTurns(kind)
		out.Results = append(out.Results, result)
	}
	return out
}

func capabilityModelAllowed(model string) bool {
	return capabilityModelName.MatchString(model) && !strings.Contains(model, ":/") &&
		!strings.Contains(model, "//") && !strings.Contains(model, "..")
}

// Use the configured HTTP target and the same effective model as forwarding.
// A preview performs no model discovery, credential refresh or upstream I/O.
func (s *AccountTestService) capabilityRoute(ctx context.Context, id int64, requested string) (capabilityRoute, error) {
	if id <= 0 || requested == "" || len(requested) > 160 {
		return capabilityRoute{}, infraerrors.BadRequest("CAPABILITY_MODEL", "Select a concrete model")
	}
	account, err := s.accountRepo.GetByID(ctx, id)
	if err != nil {
		return capabilityRoute{}, err
	}
	if account == nil || account.ID != id || !account.IsOpenAI() {
		return capabilityRoute{}, ErrAccountNotFound
	}
	r := capabilityRoute{account: account, model: resolveOpenAIAccountUpstreamModelForRequest(account, requested, false), protocol: APIProtocolResponses}
	if shouldForwardOpenAIResponsesViaRawChatCompletions(account) {
		r.protocol = APIProtocolChatCompletions
	}
	if account.IsSyntheticUITest() {
		r.limitation = "synthetic"
		return r, nil
	}
	if !account.IsOpenAIApiKey() || account.IsShadow() {
		r.limitation = "account"
		return r, nil
	}
	if !capabilityModelAllowed(requested) || !account.IsModelSupported(requested) || !capabilityModelAllowed(r.model) ||
		!account.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityChatCompletions) ||
		isOpenAIImageModel(lastOpenAIModelSegment(r.model)) || isGrokImageGenerationModel(r.model) || isGrokVideoGenerationModel(r.model) {
		r.limitation = "model"
		return r, nil
	}
	base, err := s.validateUpstreamBaseURL(account.GetOpenAIBaseURL())
	if err != nil || strings.TrimSpace(account.GetOpenAIProtocolAPIKey()) == "" {
		r.limitation = "configuration"
		return r, nil
	}
	r.endpoint = buildOpenAIResponsesURLForPlatform(account.Platform, base)
	if r.protocol == APIProtocolChatCompletions {
		r.endpoint = buildOpenAIChatCompletionsURL(base)
	}
	if account.ProxyID != nil {
		if account.Proxy == nil || account.Proxy.ID != *account.ProxyID || account.Proxy.URL() == "" {
			r.limitation = "configuration"
			return r, nil
		}
		r.proxy = account.Proxy.URL()
	}
	if account.GetCredential("project_id") != "" || account.GetCredential("organization_id") != "" ||
		shouldSendOpenCodeSessionHeader(account, r.endpoint) ||
		(r.protocol == APIProtocolChatCompletions && account.getExtraBool(OpenAIChatSessionIDExtraKey)) {
		r.limitation = "binding"
		return r, nil
	}
	for name, value := range account.GetHeaderOverrides() {
		switch name {
		case "openai-project", "openai-organization", "idempotency-key", "x-idempotency-key",
			"x-session-id", "x-opencode-session", "x-codex-window-id", codexParentThreadIDHeader:
			r.limitation = "binding"
			return r, nil
		}
		if headerOverrideHasVariable(value) {
			r.limitation = "binding"
			return r, nil
		}
	}
	// Include resolved proxy contents and effective headers. LastUsedAt and
	// UpdatedAt change on ordinary traffic and are not route configuration.
	mac := hmac.New(sha256.New, []byte(capabilityRouteSecret))
	err = json.NewEncoder(mac).Encode([]any{
		id, r.model, r.protocol, r.endpoint, account.GetOpenAIProtocolAPIKey(),
		account.ProxyID, r.proxy, account.GetHeaderOverrides(),
		account.IsOpenAIPassthroughEnabled(), account.IsOpenAIPassthroughModelFilterEnabled(),
		account.GetExtraString(openai_compat.ExtraKeyResponsesMode), account.Extra[openai_compat.ExtraKeyResponsesSupported],
	})
	if err != nil {
		r.limitation = "configuration"
		return r, nil
	}
	r.id = hex.EncodeToString(mac.Sum(nil))
	return r, nil
}

func (s *AccountTestService) AccountCapabilityStatus(ctx context.Context, id int64, model string) (*AccountCapabilityReport, error) {
	r, err := s.capabilityRoute(ctx, id, model)
	if err != nil {
		return nil, err
	}
	return s.capabilityChecks.report(r), nil
}

func (s *AccountTestService) CheckAccountCapability(ctx context.Context, id int64, in AccountCapabilityRequest) (*AccountCapabilityReport, error) {
	turns := capabilityMaxTurns(in.Capability)
	// Older clients did not send a turn limit. Only one-turn checks
	// may use that compatibility path.
	confirmedTurns := in.ConfirmMaxTurns == turns || (turns == 1 && in.ConfirmMaxTurns == 0)
	if !in.ConfirmCost || in.RouteID == "" || (in.Capability != "health" && !slices.Contains(capabilityKinds, in.Capability)) || !confirmedTurns {
		return nil, infraerrors.BadRequest("CAPABILITY_SELECTION", "Select one check and confirm the possible upstream cost")
	}
	r, err := s.capabilityRoute(ctx, id, in.ModelID)
	if err != nil {
		return nil, err
	}
	if in.Capability == "health" && (in.ConfirmMaxTurns != 1 || healthRetestModel(r.account) != in.ModelID) {
		return nil, infraerrors.Conflict("RETEST_UNAVAILABLE", "Account status or model changed")
	}
	if r.id != in.RouteID || r.protocol != in.Protocol || r.restriction(in.Capability) != "" {
		return nil, infraerrors.Conflict("CAPABILITY_ROUTE", "Check unavailable or route changed. Refresh the preview")
	}
	key := capabilityKey{r.id, in.Capability}
	start := time.Now()
	if err := s.capabilityChecks.begin(id, key, start); err != nil {
		return nil, err
	}
	if key.kind == "health" {
		if s.healthGate == nil {
			s.capabilityChecks.release(id)
			return nil, errRetestDown
		}
		if err = s.healthGate.claim(ctx, id, in); err != nil {
			s.capabilityChecks.release(id)
			return nil, err
		}
	}
	result := accountCapabilityResult{Status: "unknown"}
	// Publish a health verdict only after its route and durable receipt
	// have been checked. A lost response must never leave a cached success.
	finished := false
	defer func() {
		if !finished {
			result.Status = "unknown"
			s.capabilityChecks.finish(id, key, result, start)
		}
	}()
	result = s.runCapabilityCheck(ctx, r, key, in.ModelID, start)
	// A different administrator may have edited the route while this was in flight.
	// Do not display an old verdict against the replacement route.
	latest, err := s.capabilityRoute(ctx, id, in.ModelID)
	if key.kind == "health" {
		if err != nil || latest.id != r.id {
			result.Status = "unknown"
		}
		if s.healthGate.finish(in.Ticket, result) != nil {
			return nil, infraerrors.ServiceUnavailable("RETEST_UNCERTAIN", "Result unavailable. Cost may apply")
		}
	}
	if err != nil || latest.id != r.id {
		return nil, infraerrors.Conflict("CAPABILITY_RESULT_STALE", "The route changed during the check. Cost may apply")
	}
	s.capabilityChecks.finish(id, key, result, start)
	finished = true
	return s.capabilityChecks.report(latest), nil
}

func (s *AccountTestService) runCapabilityCheck(ctx context.Context, r capabilityRoute, key capabilityKey, requested string, start time.Time) (result accountCapabilityResult) {
	result.Status = "unknown"
	ctx, cancel := context.WithDeadline(ctx, start.Add(capabilityTimeout))
	defer cancel()
	defer func() {
		result.TimedOut = result.Status == "unknown" && (ctx.Err() == context.DeadlineExceeded || result.HTTPStatus == http.StatusRequestTimeout || result.HTTPStatus == http.StatusGatewayTimeout)
	}()
	challenge := newCapabilityChallenge(r.model, r.protocol, key.kind)
	ctx = WithHTTPUpstreamRedirectsDisabled(WithHTTPUpstreamProfile(ctx, HTTPUpstreamProfileOpenAI))
	remaining := capabilityMaxBody
	for turn := range capabilityMaxTurns(key.kind) {
		if turn > 0 {
			// Only a validated, completed call may reach here. Never carry its
			// receipt across a change of account configuration or protocol.
			if ctx.Err() != nil || remaining <= 0 {
				return
			}
			latest, err := s.capabilityRoute(ctx, r.account.ID, requested)
			if err != nil || latest.id != r.id {
				return
			}
			r = latest
		}
		body := s.sendCapabilityTurn(ctx, r, challenge.body, remaining, &result)
		if body == nil {
			return
		}
		remaining -= len(body)
		if result.HTTPStatus == http.StatusBadRequest && (key.kind == "persistent" || key.kind == "persistent_disabled") &&
			astraPersistentRejection(nil, r.account, r.model, challenge.body, challenge.body, result.HTTPStatus, body, false) != nil {
			result.Status = "rejected"
			return
		}
		verdict := challenge.grade(result.HTTPStatus, body)
		if ctx.Err() != nil {
			return
		}
		result.Stage = challenge.stage
		if verdict != capabilityContinue {
			result.Status = verdict
			return
		}
	}
	return result
}

func (s *AccountTestService) sendCapabilityTurn(ctx context.Context, r capabilityRoute, payload []byte, remaining int, result *accountCapabilityResult) []byte {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.endpoint, bytes.NewReader(payload))
	if err != nil || ctx.Err() != nil {
		return nil
	}
	req.GetBody = nil // no replay of a consumed POST, including HTTP/2 retries
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	req.Header.Set("Authorization", "Bearer "+r.account.GetOpenAIProtocolAPIKey())
	if r.protocol == APIProtocolResponses && !isOfficialOpenAIModelsBaseURL(r.endpoint) {
		applyOpenAICodexProbeHeaders(req.Header)
	} else if r.protocol == APIProtocolChatCompletions {
		applyOpenCodeUpstreamUserAgent(r.account, r.endpoint, req.Header)
	}
	r.account.ApplyHeaderOverrides(ctx, req.Header)
	result.Turns++
	result.HTTPStatus = 0
	resp, err := s.doOpenAIAccountTestUpstream(req, r.proxy, r.account, true)
	if err != nil || resp == nil || resp.Body == nil {
		return nil
	}
	defer func() { _ = resp.Body.Close() }()
	result.HTTPStatus = resp.StatusCode
	body, err := io.ReadAll(io.LimitReader(resp.Body, int64(remaining)+1))
	if err != nil || len(body) > remaining || ctx.Err() != nil || (resp.ContentLength > 0 && int64(len(body)) != resp.ContentLength) {
		return nil
	}
	return body
}
