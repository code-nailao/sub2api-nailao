package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/util/urlvalidator"
	hub "sources.local/modelhub"
)

const hubAPIBase = "/api/v1"

var (
	errHubUpstream = errors.New("hub upstream unavailable")
	hubDNSName     = regexp.MustCompile(`^(?:[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?\.)+[A-Za-z](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)
)

// Poll locations are origins, never arbitrary URLs supplied by a response.
// The transport also checks resolved IPs immediately before each request.
func validHubOrigin(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || raw != "https://"+u.Host || strings.HasSuffix(u.Host, ":") {
		return false
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 || port[0] == '0' {
			return false
		}
	}
	host := u.Hostname()
	if urlvalidator.IsBlockedHost(host) {
		return false
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.Zone() == "" && ip.Unmap().IsGlobalUnicast() && !ip.Unmap().IsPrivate()
	}
	return len(host) <= 253 && hubDNSName.MatchString(host) && !strings.ContainsAny(u.Host, "[]")
}

func hubBaseURL(a *Account) string {
	return strings.TrimSuffix(strings.TrimSpace(a.GetCredential("base_url")), "/")
}

// HubAccountRef pins the original account, endpoint and credential across
// restarts. No API key or proxy credentials are stored in task records.
func HubAccountRef(a *Account) string {
	if a == nil || a.ID <= 0 {
		return ""
	}
	base, key := hubBaseURL(a), strings.TrimSpace(a.GetCredential("api_key"))
	if base == "" || key == "" {
		return ""
	}
	sum := sha256.Sum256([]byte("model-hub\x00" + strconv.FormatInt(a.ID, 10) + "\x00" + base + "\x00" + key))
	return hex.EncodeToString(sum[:])
}

func (m *ModelHub) hubAccountBound(a *Account, groupID int64) bool {
	if m == nil || m.gateway == nil || a == nil || a.ID <= 0 || groupID <= 0 ||
		!a.IsOpenAIApiKey() || a.ParentAccountID != nil || a.IsSyntheticUITest() ||
		len(a.GroupIDs) > 1 || len(a.AccountGroups) > 1 || !a.matchesSchedulingGroup(&groupID) {
		return false
	}
	binding, ok := m.Binding(groupID)
	if !ok || !slices.Contains(binding.AccountIDs, a.ID) {
		return false
	}
	if a.ProxyID != nil && (a.Proxy == nil || a.Proxy.ID != *a.ProxyID || !a.Proxy.IsActive() || a.Proxy.IsExpired(time.Now())) {
		return false // A missing proxy must never turn into a direct request.
	}
	key, ok := a.Credentials["api_key"].(string)
	key = strings.TrimSpace(key)
	if !ok || key == "" || strings.IndexFunc(key, func(c rune) bool { return c < 33 || c > 126 }) >= 0 {
		return false
	}
	base := hubBaseURL(a)
	origin, ok := strings.CutSuffix(base, hubAPIBase)
	if !ok || !validHubOrigin(origin) {
		return false
	}
	_, err := m.gateway.validateUpstreamBaseURL(base)
	return err == nil
}

func (m *ModelHub) hubEligibleAccount(a *Account, groupID int64, model string) bool {
	if !m.hubAccountBound(a, groupID) || !a.isSchedulable() || m.gateway.isOpenAIAccountRequestRuntimeBlocked(a, model) {
		return false
	}
	if model == "" {
		return true
	}
	for _, group := range a.Groups {
		if group != nil && group.ID == groupID && group.RequirePrivacySet && !a.IsPrivacySet() {
			return false
		}
	}
	return HubAccountAllows(a, model) && a.GetModelRateLimitRemainingTime(model) == 0
}

func (m *ModelHub) hubLoadAccount(ctx context.Context, accountID int64) (*Account, error) {
	if m == nil || m.gateway == nil || m.gateway.accountRepo == nil || accountID <= 0 {
		return nil, ErrNoAvailableAccounts
	}
	a, err := m.gateway.accountRepo.GetByID(ctx, accountID)
	if err != nil || a == nil || a.ID != accountID {
		return nil, ErrNoAvailableAccounts
	}
	return a, nil
}

// EligibleAccount considers exactly one bound account for a new request.
func (m *ModelHub) EligibleAccount(ctx context.Context, groupID, accountID int64, model string) (*Account, error) {
	a, err := m.hubLoadAccount(ctx, accountID)
	if err != nil || !m.hubEligibleAccount(a, groupID, model) {
		return nil, ErrNoAvailableAccounts
	}
	return a, nil
}

func (m *ModelHub) FetchCatalog(ctx context.Context, accountID int64, path string) ([]byte, error) {
	return m.fetchCatalogPage(ctx, accountID, path, "")
}

func (m *ModelHub) fetchCatalogPage(ctx context.Context, accountID int64, path, expectedRef string) ([]byte, error) {
	if m == nil || !slices.Contains(hub.CatalogPaths(), path) {
		return nil, errHubUpstream
	}
	var groupID int64
	for _, binding := range m.Bindings() {
		if slices.Contains(binding.AccountIDs, accountID) {
			groupID = binding.GroupID
			break
		}
	}
	if groupID == 0 {
		return nil, ErrNoAvailableAccounts
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	a, err := m.EligibleAccount(ctx, groupID, accountID, "")
	if err != nil || (expectedRef != "" && expectedRef != HubAccountRef(a)) {
		return nil, ErrNoAvailableAccounts
	}
	resp, err := m.hubDo(ctx, a, http.MethodGet, hubBaseURL(a)+path, nil, "")
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	const maxBytes = 16 << 20
	if resp.StatusCode != http.StatusOK || resp.ContentLength > maxBytes {
		return nil, errHubUpstream
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil || len(b) == 0 || len(b) > maxBytes {
		return nil, errHubUpstream
	}
	return b, nil
}

// Check both on receipt before persisting the region and again at dispatch.
// A regional allowlist cannot expand the gateway's outbound policy.
func (m *ModelHub) hubPollOriginAllowed(a *Account, groupID int64, origin string) bool {
	if origin == "" {
		return true
	}
	if m == nil || m.gateway == nil || a == nil || !validHubOrigin(origin) {
		return false
	}
	binding, ok := m.Binding(groupID)
	if !ok || !slices.Contains(binding.AccountIDs, a.ID) {
		return false
	}
	base := origin + hubAPIBase
	if base != hubBaseURL(a) && !slices.Contains(binding.PollOrigins, origin) {
		return false
	}
	_, err := m.gateway.validateUpstreamBaseURL(base)
	return err == nil
}

func hubReadPath(t *HubTask, path string) bool {
	id := t.UpstreamID
	if !hub.ValidID(id) || t.Capability == "" || hub.Capability(t.Path) != t.Capability {
		return false
	}
	if path == "/generation?id="+url.QueryEscape(id) {
		return true
	}
	switch t.Path {
	case "/videos":
		index, ok := strings.CutPrefix(path, "/videos/"+id+"/content?index=")
		return path == "/videos/"+id || (ok && len(index) == 1 && index[0] >= '0' && index[0] <= '9')
	case "/images/jobs", "/audio/speech/jobs":
		return path == t.Path+"/"+id
	default:
		return false
	}
}

// hubSend reloads credentials on every attempt, including read-only recovery.
// A paused account can still reconcile an existing job with its original key.
func (m *ModelHub) hubSend(ctx context.Context, t *HubTask, method, path string, body []byte) (*http.Response, error) {
	if t == nil || t.AccountRef == "" {
		return nil, errHubUpstream
	}
	var a *Account
	var err error
	switch method {
	case http.MethodPost:
		if t.State != "sending" || t.UpstreamID != "" || t.ID == "" || t.Model == "" || t.PollOrigin != "" || len(body) == 0 ||
			path != t.Path || t.Capability == "" || hub.Capability(path) != t.Capability {
			return nil, errHubUpstream
		}
		a, err = m.EligibleAccount(ctx, t.GroupID, t.AccountID, t.Model)
	case http.MethodGet:
		if len(body) != 0 || !hubReadPath(t, path) {
			return nil, errHubUpstream
		}
		a, err = m.hubLoadAccount(ctx, t.AccountID)
		if err == nil && !m.hubAccountBound(a, t.GroupID) {
			return nil, ErrNoAvailableAccounts
		}
	default:
		return nil, errHubUpstream
	}
	if err != nil || HubAccountRef(a) != t.AccountRef {
		return nil, ErrNoAvailableAccounts
	}
	base := hubBaseURL(a)
	if t.PollOrigin != "" {
		if !m.hubPollOriginAllowed(a, t.GroupID, t.PollOrigin) {
			return nil, errHubUpstream
		}
		base = t.PollOrigin + hubAPIBase
	}
	return m.hubDo(ctx, a, method, base+path, body, t.ID)
}

func (m *ModelHub) hubDo(ctx context.Context, a *Account, method, endpoint string, body []byte, taskID string) (*http.Response, error) {
	ctx = WithHTTPUpstreamRedirectsDisabled(WithHTTPUpstreamPublicHostsOnly(ctx))
	ctx = WithHTTPUpstreamProfile(ctx, HTTPUpstreamProfileOpenAI)
	var payload io.Reader
	if method == http.MethodPost {
		payload = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, payload)
	if err != nil || m.gateway.httpUpstream == nil {
		return nil, errHubUpstream
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(a.GetOpenAIApiKey()))
	if method == http.MethodPost {
		// bytes.Reader installs a rewind function. With Idempotency-Key,
		// net/http could then replay a paid POST on a stale pooled connection.
		req.GetBody = nil
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", taskID)
	}
	var proxyURL string
	if a.ProxyID != nil {
		proxyURL = a.Proxy.URL()
	}
	resp, err := m.gateway.httpUpstream.Do(req, proxyURL, a.ID, a.Concurrency)
	if err != nil || resp == nil || resp.Body == nil || (resp.StatusCode >= 300 && resp.StatusCode < 400) {
		if resp != nil && resp.Body != nil {
			_ = resp.Body.Close()
		}
		return nil, errHubUpstream
	}
	return resp, nil
}
