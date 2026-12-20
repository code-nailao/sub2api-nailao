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
	capabilityKinds     = []string{"image", "audio_wav", "audio_pcm", "image_wav", "clock_call", "video_read_call", "audio_mp3", "video", "clock", "persistent"}
	capabilityModelName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.:_/@+-]{0,159}$`)
	// A route identifier leaves the process. Never expose a reusable hash of a credential.
	capabilityRouteSecret = rand.Text()
)

type AccountCapabilityRequest struct {
	ModelID     string `json:"model_id"`
	Protocol    string `json:"protocol"`
	RouteID     string `json:"route_id"`
	Capability  string `json:"capability"`
	ConfirmCost bool   `json:"confirm_cost"`
}

type AccountCapabilityReport struct {
	Model    string                    `json:"model"`
	Protocol string                    `json:"protocol"`
	RouteID  string                    `json:"route_id,omitempty"`
	Busy     bool                      `json:"busy"`
	Results  []accountCapabilityResult `json:"results"`
}

type accountCapabilityResult struct {
	Capability string     `json:"capability"`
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

func (r capabilityRoute) restriction(kind string) string {
	switch kind {
	case "audio_mp3", "video", "clock", "persistent":
		return kind
	case "audio_pcm", "clock_call", "video_read_call":
		if r.protocol != APIProtocolResponses {
			return "responses_only"
		}
	}
	return r.limitation
}

func (m *accountCapabilityChecks) report(r capabilityRoute) *AccountCapabilityReport {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := &AccountCapabilityReport{Model: r.model, Protocol: r.protocol, RouteID: r.id, Busy: m.active[r.account.ID] || len(m.active) >= capabilityMaxConcurrent}
	now := time.Now()
	for _, kind := range capabilityKinds {
		limit := r.restriction(kind)
		result, ok := m.results[capabilityKey{r.id, kind}]
		if limit != "" || !ok || !now.Before(*result.ExpiresAt) {
			result = accountCapabilityResult{Capability: kind, Status: "untested", Limitation: limit}
		}
		out.Results = append(out.Results, result)
	}
	return out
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
	if !capabilityModelName.MatchString(requested) || !account.IsModelSupported(requested) || !capabilityModelName.MatchString(r.model) ||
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
		shouldSendOpenCodeSessionHeader(account, r.endpoint) {
		r.limitation = "binding"
		return r, nil
	}
	for name, value := range account.GetHeaderOverrides() {
		if headerOverrideHasVariable(value) || name == "openai-project" || name == "openai-organization" || name == "idempotency-key" || name == "x-idempotency-key" {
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
	if !in.ConfirmCost || in.RouteID == "" || !slices.Contains(capabilityKinds, in.Capability) {
		return nil, infraerrors.BadRequest("CAPABILITY_SELECTION", "Select one check and confirm the possible upstream cost")
	}
	r, err := s.capabilityRoute(ctx, id, in.ModelID)
	if err != nil {
		return nil, err
	}
	if r.id != in.RouteID || r.protocol != in.Protocol || r.restriction(in.Capability) != "" {
		return nil, infraerrors.Conflict("CAPABILITY_ROUTE", "Check unavailable or route changed. Refresh the preview")
	}
	key := capabilityKey{r.id, in.Capability}
	start := time.Now()
	if err := s.capabilityChecks.begin(id, key, start); err != nil {
		return nil, err
	}
	s.runCapabilityCheck(ctx, r, key, start)
	// A different administrator may have edited the route while this was in flight.
	// Do not display an old verdict against the replacement route.
	latest, err := s.capabilityRoute(ctx, id, in.ModelID)
	if err != nil || latest.id != r.id {
		return nil, infraerrors.Conflict("CAPABILITY_RESULT_STALE", "The route changed during the check. Cost may apply")
	}
	return s.capabilityChecks.report(latest), nil
}

func (s *AccountTestService) runCapabilityCheck(ctx context.Context, r capabilityRoute, key capabilityKey, start time.Time) {
	result := accountCapabilityResult{Status: "unknown"}
	ctx, cancel := context.WithTimeout(ctx, capabilityTimeout)
	defer cancel()
	defer func() {
		result.TimedOut = result.Status == "unknown" && (ctx.Err() == context.DeadlineExceeded || result.HTTPStatus == http.StatusRequestTimeout || result.HTTPStatus == http.StatusGatewayTimeout)
		s.capabilityChecks.finish(r.account.ID, key, result, start)
	}()
	challenge := newCapabilityChallenge(r.model, r.protocol, key.kind)
	ctx = WithHTTPUpstreamRedirectsDisabled(WithHTTPUpstreamProfile(ctx, HTTPUpstreamProfileOpenAI))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.endpoint, bytes.NewReader(challenge.body))
	if err != nil || ctx.Err() != nil {
		return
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
	resp, err := s.doOpenAIAccountTestUpstream(req, r.proxy, r.account, true)
	if err != nil || resp == nil || resp.Body == nil {
		return
	}
	defer func() { _ = resp.Body.Close() }()
	result.HTTPStatus = resp.StatusCode
	body, err := io.ReadAll(io.LimitReader(resp.Body, capabilityMaxBody+1))
	if err != nil || len(body) > capabilityMaxBody || ctx.Err() != nil {
		return
	}
	result.Status = challenge.grade(resp.StatusCode, body)
}
