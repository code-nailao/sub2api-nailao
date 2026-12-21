package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/util/urlvalidator"
	"github.com/google/uuid"
)

// This server-managed subtree is only written by the wallet configuration CAS.
// Generic account edits must preserve the current value under their row lock.
const AccountWalletConfigExtraKey = "sources_wallet_query"

var (
	ErrWalletConfigChanged = infraerrors.New(http.StatusConflict, "wallet_config_changed", "Account or balance configuration changed; reload and test again")
	ErrWalletURLInvalid    = infraerrors.BadRequest("wallet_url_invalid", "Use HTTPS or an HTTP public IP, with an optional port and /v1 suffix")
	ErrWalletNotVerified   = infraerrors.BadRequest("wallet_not_verified", "Test this balance address again before saving")
	ErrWalletUnsupported   = infraerrors.BadRequest("wallet_unsupported", "This account does not support API-key wallet queries")
)

type AccountWalletConfigRepository interface {
	UpdateAccountWalletConfig(context.Context, *Account, map[string]any) error
}

type AccountWalletConfig struct {
	KeyMode     string `json:"key_mode"`
	HasQueryKey bool   `json:"has_query_key"`
	URL         string `json:"url"`
	CallURL     string `json:"call_url"`
	Revision    string `json:"revision"`
	Supported   bool   `json:"supported"`
}

type AccountWalletProbe struct {
	URL               string        `json:"url"`
	Wallet            AccountWallet `json:"wallet"`
	VerificationToken string        `json:"verification_token,omitempty"`
}

func walletAccountSupported(a *Account) bool {
	return a != nil && a.Type == AccountTypeAPIKey && a.Platform != PlatformAntigravity && a.ParentAccountID == nil && (a.GetCredential("api_key") != "" || accountWalletKeyCiphertext(a) != "")
}

func accountWalletCallURL(a *Account) string {
	if a.RoutesProtocolByInbound() && a.IsAdaptiveAPIProtocol() {
		return a.GetCNProtocolBaseURL(APIProtocolChatCompletions)
	}
	return a.GetCredential("base_url")
}

func accountWalletCustomURL(a *Account) string {
	config, _ := a.Extra[AccountWalletConfigExtraKey].(map[string]any)
	value, _ := config["url"].(string)
	return value
}

// DNS names still require HTTPS. A literal IP must be public before we can
// send a wallet credential over explicitly selected HTTP.
func publicWalletIP(ip netip.Addr) bool {
	if ip.Zone() != "" || ip.Is4In6() || !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}
	if ip.Is6() && !netip.MustParsePrefix("2000::/3").Contains(ip) {
		return false
	}
	for _, block := range []string{
		"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24",
		"198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4",
		"2001::/23", "2001:db8::/32", "2002::/16", "3fff::/20",
	} {
		if netip.MustParsePrefix(block).Contains(ip) {
			return false
		}
	}
	return true
}

// NormalizeAccountWalletURL deliberately accepts only the fixed Sub wallet contract.
// Network-time DNS checks are enforced by WithHTTPUpstreamPublicHostsOnly as well.
func NormalizeAccountWalletURL(raw string) (string, error) {
	if len(raw) > 2048 || strings.ContainsAny(raw, "?#\\") {
		return "", ErrWalletURLInvalid
	}
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.User != nil || u.Opaque != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawFragment != "" || u.RawPath != "" {
		return "", ErrWalletURLInvalid
	}
	if u.Path != "" && u.Path != "/" && u.Path != "/v1" && u.Path != "/v1/" {
		return "", ErrWalletURLInvalid
	}
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	if strings.HasSuffix(u.Hostname(), ".") || !strings.Contains(u.Hostname(), ".") && !strings.Contains(u.Hostname(), ":") {
		return "", ErrWalletURLInvalid
	}
	u.Path = ""
	if u.Scheme == "http" {
		authority := u.Host
		if u.Port() == "" {
			authority += ":80"
		}
		target, err := netip.ParseAddrPort(authority)
		if err != nil || target.Port() == 0 || !publicWalletIP(target.Addr()) {
			return "", ErrWalletURLInvalid
		}
		return "http://" + strings.TrimSuffix(target.String(), ":80"), nil
	}
	if u.Port() == "443" {
		u.Host = strings.TrimSuffix(u.Host, ":443")
	}
	normalized, err := urlvalidator.ValidateHTTPSURL(u.String(), urlvalidator.ValidationOptions{})
	if err != nil {
		return "", ErrWalletURLInvalid
	}
	return normalized, nil
}

func (s *AccountWalletReader) walletSignature(parts ...string) string {
	h := hmac.New(sha256.New, s.proofKey[:])
	b, _ := json.Marshal(parts)
	_, _ = h.Write(b)
	return hex.EncodeToString(h.Sum(nil))
}

func (s *AccountWalletReader) Configuration(a *Account) AccountWalletConfig {
	// The display URL must not reveal embedded credentials, query strings or fragments.
	callURL := ""
	if u, err := url.Parse(accountWalletCallURL(a)); err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" {
		u.User = nil
		u.RawQuery = ""
		u.ForceQuery = false
		u.Fragment = ""
		u.RawFragment = ""
		callURL = u.String()
	}
	keyMode := "account"
	if accountWalletKeyCiphertext(a) != "" {
		keyMode = "custom"
	}
	return AccountWalletConfig{KeyMode: keyMode, HasQueryKey: keyMode == "custom", URL: accountWalletCustomURL(a), CallURL: callURL,
		Revision: s.walletSignature("revision", AccountWalletIdentity(a)), Supported: walletAccountSupported(a)}
}

func walletCandidate(a *Account, target string) *Account {
	copy := *a
	copy.Extra = make(map[string]any, len(a.Extra)+1)
	for k, v := range a.Extra {
		copy.Extra[k] = v
	}
	copy.Extra[AccountWalletConfigExtraKey] = map[string]any{"url": target, "version": "probe"}
	return &copy
}

func (s *AccountWalletReader) ProbeConfiguration(ctx context.Context, a *Account, rawURL, revision string, options ...WalletQueryCredential) (AccountWalletProbe, error) {
	if !walletAccountSupported(a) {
		return AccountWalletProbe{}, ErrWalletUnsupported
	}
	if !hmac.Equal([]byte(revision), []byte(s.Configuration(a).Revision)) {
		return AccountWalletProbe{}, ErrWalletConfigChanged
	}
	target, err := NormalizeAccountWalletURL(rawURL)
	if err != nil {
		return AccountWalletProbe{}, err
	}
	mode, key, err := s.queryCredentialForTarget(a, target, options...)
	if err != nil {
		return AccountWalletProbe{}, err
	}
	if key == "" {
		return AccountWalletProbe{}, ErrWalletQueryKeyInvalid
	}
	candidate := walletCandidate(a, target)
	candidate.Credentials = make(map[string]any, len(a.Credentials)+1)
	for k, v := range a.Credentials {
		candidate.Credentials[k] = v
	}
	candidate.Credentials["api_key"] = key
	wallet := s.readMemory(ctx, candidate, true)
	result := AccountWalletProbe{URL: target, Wallet: wallet}
	if wallet.Status == "ready" && !wallet.Stale && wallet.CheckedAt != nil {
		expires := strconv.FormatInt(wallet.CheckedAt.Add(5*time.Minute).Unix(), 10)
		result.VerificationToken = expires + "." + s.queryProof(a, target, expires, mode, key)
	}
	return result, nil
}

func (s *AccountWalletReader) SaveConfiguration(ctx context.Context, a *Account, rawURL, revision, token string, options ...WalletQueryCredential) (AccountWalletConfig, error) {
	current := s.Configuration(a)
	if !hmac.Equal([]byte(revision), []byte(current.Revision)) {
		return AccountWalletConfig{}, ErrWalletConfigChanged
	}
	if rawURL == "" && len(options) > 0 && (options[0].Key != "" || options[0].Mode != "" && options[0].Mode != "account") {
		return AccountWalletConfig{}, ErrWalletQueryKeyInvalid
	}
	target := ""
	mode, key := "account", ""
	if rawURL != "" {
		if !walletAccountSupported(a) {
			return AccountWalletConfig{}, ErrWalletUnsupported
		}
		var err error
		target, err = NormalizeAccountWalletURL(rawURL)
		if err != nil {
			return AccountWalletConfig{}, err
		}
		mode, key, err = s.queryCredentialForTarget(a, target, options...)
		if err != nil {
			return AccountWalletConfig{}, err
		}
		expires, signature, ok := strings.Cut(token, ".")
		deadline, err := strconv.ParseInt(expires, 10, 64)
		if !ok || err != nil || deadline <= time.Now().Unix() || deadline > time.Now().Add(5*time.Minute).Unix() ||
			!hmac.Equal([]byte(signature), []byte(s.queryProof(a, target, expires, mode, key))) {
			return AccountWalletConfig{}, ErrWalletNotVerified
		}
	}
	// Rewriting either the version or the ciphertext would invalidate snapshots
	// and shared membership even though the query configuration is unchanged.
	if mode == current.KeyMode {
		savedTarget := current.URL
		var err error
		if savedTarget != "" {
			savedTarget, err = NormalizeAccountWalletURL(savedTarget)
		}
		if err == nil && savedTarget == target {
			if mode == "account" {
				return current, nil
			}
			_, savedKey, err := s.queryCredential(a)
			if err == nil && hmac.Equal([]byte(savedKey), []byte(key)) {
				return current, nil
			}
		}
	}
	if s.test == nil {
		return AccountWalletConfig{}, infraerrors.New(http.StatusServiceUnavailable, "wallet_unavailable", "Balance configuration unavailable")
	}
	repo, ok := s.test.accountRepo.(AccountWalletConfigRepository)
	if !ok {
		return AccountWalletConfig{}, infraerrors.New(http.StatusServiceUnavailable, "wallet_unavailable", "Balance configuration unavailable")
	}
	config := map[string]any{"url": target, "version": uuid.NewString()}
	if mode == "custom" {
		encrypted, err := s.encryptor.Encrypt(walletKeyPrefix(a) + key)
		if err != nil {
			return AccountWalletConfig{}, ErrWalletQueryKeyUnavailable
		}
		config[walletQueryKeyField] = encrypted
	}
	if err := repo.UpdateAccountWalletConfig(ctx, a, config); err != nil {
		return AccountWalletConfig{}, err
	}
	updated := walletCandidate(a, target)
	updated.Extra[AccountWalletConfigExtraKey] = config
	return s.Configuration(updated), nil
}
