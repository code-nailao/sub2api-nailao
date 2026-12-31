package service

import (
	"encoding/json"
	"hash/maphash"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/processrole"
)

// Only literal request ID names can leave the observer. Neither a configured
// custom name nor a similarly named response header extends this list.
var requestIDHeaderNames = [...]string{
	"X-Request-ID", "Request-ID", "X-RequestId", "X-Client-Request-ID",
	"X-Oneapi-Request-Id", "X-Goog-Request-ID", "XAI-Request-ID",
}

const (
	requestIDSourceGateway = "gateway"
	requestIDSourceTest    = "account_test"
	requestIDHeaderTTL     = 15 * time.Minute
)

// UpstreamRequestIDHeaderSuggestion describes one response. Comparing values
// across requests would turn normal request ID rotation into a conflict.
type UpstreamRequestIDHeaderSuggestion struct {
	Names    []string `json:"names"`
	Source   string   `json:"source"`
	Conflict bool     `json:"conflict"`
}

var (
	requestIDHeaderCache = sessionMemoryCache{maxEntries: 2048, maxBytes: 2 << 20}
	requestIDRouteSeed   = maphash.MakeSeed()
)

// Account usage also changes UpdatedAt. Bind the observation to the saved
// upstream instead, keeping only a process-local fingerprint in memory.
func requestIDHeaderRoute(a *Account) uint64 {
	var route maphash.Hash
	route.SetSeed(requestIDRouteSeed)
	maphash.WriteComparable(&route, [...]string{
		a.Platform, a.Type, a.GetCustomBaseURL(), a.GetExtraString("anthropic_apikey_auth_scheme"),
		a.GetExtraString("openai_responses_mode"),
	})
	maphash.WriteComparable(&route, [...]bool{
		a.IsCustomBaseURLEnabled(), a.IsHeaderOverrideEnabled(), a.IsTLSFingerprintEnabled(),
		a.IsOpenAIPassthroughEnabled(), a.IsChatGPTAccountFedRAMP(), a.getExtraBool("anthropic_passthrough"),
		a.getExtraBool("openai_responses_supported"),
	})
	maphash.WriteComparable(&route, a.GetTLSFingerprintProfileID())
	if a.ProxyID != nil {
		maphash.WriteComparable(&route, *a.ProxyID)
		if p := a.Proxy; p != nil {
			maphash.WriteComparable(&route, [...]string{p.Protocol, p.Host, p.Username, p.Password})
			maphash.WriteComparable(&route, p.Port)
		}
	}
	for _, key := range []string{
		"base_url", "account_mode", "api_protocol", "auth_mode", "openai_auth_mode", "oauth_type",
		"project_id", "location", "vertex_location", "client_email", "antigravity_project_id",
		"aws_region", "aws_force_global", "aws_access_key_id", "zhipu_organization", "zhipu_project",
		"organization_id", "chatgpt_account_id", "team_id",
	} {
		maphash.WriteComparable(&route, a.GetCredential(key))
	}
	for _, key := range SensitiveCredentialKeys {
		maphash.WriteComparable(&route, a.GetCredential(key))
	}
	// These are structured in stored accounts. The stable map order matters
	// across two independent account reads. Never retain the encoded values.
	for _, key := range []string{
		"api_base_urls", "protocol_rules", "vertex_model_locations", "openai_capabilities",
		credKeyHeaderOverrides, "service_account", "service_account_json",
	} {
		v := a.Credentials[key]
		if v == nil {
			continue
		}
		if _, scalar := v.(string); scalar && IsSensitiveCredentialKey(key) {
			continue // already included above
		}
		maphash.WriteComparable(&route, key)
		if err := json.NewEncoder(&route).Encode(v); err != nil {
			return 0
		}
	}
	return route.Sum64()
}

// A value copy contains only fixed-size data and a constant source label.
type requestIDHeaderSample struct {
	present  [len(requestIDHeaderNames)]bool
	conflict bool
	source   string
	route    uint64
	expires  time.Time
}

func (s requestIDHeaderSample) sessionExpiresAt() time.Time           { return s.expires }
func (s requestIDHeaderSample) sessionCost() int                      { return 64 }
func (s requestIDHeaderSample) cloneSessionValue() sessionMemoryValue { return s }

func requestIDHeaderIndex(key string) int {
	for i, name := range requestIDHeaderNames {
		if len(key) == len(name) && strings.EqualFold(key, name) {
			return i
		}
	}
	return -1
}

func inspectRequestIDHeaders(a *Account, h http.Header) requestIDHeaderSample {
	var sample requestIDHeaderSample
	var seen [len(requestIDHeaderNames)]bool
	var ids [len(requestIDHeaderNames)]string
	// Header.Get would silently pick one line and miss mixed-case duplicates.
	for key, values := range h {
		i := requestIDHeaderIndex(key)
		if i < 0 {
			continue
		}
		if seen[i] || len(values) > 1 {
			ids[i] = ""
			sample.conflict = true
		} else if len(values) == 1 && len(values[0]) <= maxUsageUpstreamRequestIDLen {
			id := strings.Trim(values[0], " \t")
			if strings.Contains(id, ",") {
				sample.conflict = true
			} else {
				ids[i] = accountSafeRequestID(a, evidenceID(id))
			}
		}
		seen[i] = true
	}
	var first string
	for i, id := range ids {
		if id != "" {
			sample.present[i] = true
			if first != "" && first != id {
				sample.conflict = true
			}
			first = id
		}
	}
	return sample
}

func observeRequestIDHeaders(a *Account, h http.Header, source string) {
	// A serving-only process cannot answer account detail requests. In split
	// mode use the admin process's existing connection tests, with no extra IO.
	if !processrole.BackgroundEnabled() || a == nil || a.ID <= 0 || a.IsShadow() || h == nil || len(h) > 128 {
		return
	}
	sample := inspectRequestIDHeaders(a, h)
	key := strconv.FormatInt(a.ID, 10)
	if !sample.conflict && sample.present == [len(requestIDHeaderNames)]bool{} {
		requestIDHeaderCache.Delete(key)
		return
	}
	sample.route, sample.source = requestIDHeaderRoute(a), source
	if sample.route == 0 {
		return
	}
	if current, ok := requestIDHeaderCache.Load(key); ok {
		last, valid := current.(requestIDHeaderSample)
		if valid && last.route == sample.route && last.source == source && last.present == sample.present &&
			last.conflict == sample.conflict && time.Until(last.expires) > requestIDHeaderTTL-time.Minute {
			return
		}
	}
	sample.expires = time.Now().Add(requestIDHeaderTTL)
	requestIDHeaderCache.Store(key, sample)
}

// Keep the original success decision, errors, and SSE output untouched.
func observeTestRequestIDHeaders(a *Account, resp *http.Response, err error) error {
	if err == nil && resp != nil && resp.StatusCode == http.StatusOK {
		observeRequestIDHeaders(a, accountSafeIDResponse(a, resp.Request, resp).Header, requestIDSourceTest)
	}
	return err
}

// RequestIDHeaderSuggestion reads only this node's last observation. A cache
// miss is normal after a restart, a route change or expiry.
func RequestIDHeaderSuggestion(a *Account) *UpstreamRequestIDHeaderSuggestion {
	out := &UpstreamRequestIDHeaderSuggestion{Names: []string{}}
	if a == nil || a.ID <= 0 || a.IsShadow() {
		return out
	}
	value, ok := requestIDHeaderCache.Load(strconv.FormatInt(a.ID, 10))
	if !ok {
		return out
	}
	sample, valid := value.(requestIDHeaderSample)
	if !valid || sample.route != requestIDHeaderRoute(a) {
		return out
	}
	out.Source, out.Conflict = sample.source, sample.conflict
	for i, present := range sample.present {
		if present {
			out.Names = append(out.Names, requestIDHeaderNames[i])
		}
	}
	return out
}
