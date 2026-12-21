package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type walletConfigRepository struct {
	AccountRepository
	calls  int
	config map[string]any
	err    error
}

func (r *walletConfigRepository) UpdateAccountWalletConfig(_ context.Context, _ *Account, config map[string]any) error {
	r.calls++
	r.config = config
	return r.err
}

// Documentation prefixes are intentionally rejected. Build synthetic public
// literals for the in-memory transport without contacting any external host.
var (
	walletTestIPv4       = netip.AddrFrom4([4]byte{23, 45, 67, 89}).String()
	walletTestIPv6       = netip.AddrFrom16([16]byte{0x29, 0x10, 0xab, 0xcd, 15: 1}).String()
	walletTestHTTPOrigin = "http://" + walletTestIPv4 + ":8123"
)

func TestWalletURLAcceptsHTTPSAndExplicitPublicHTTPIP(t *testing.T) {
	for raw, want := range map[string]string{
		" HTTP://" + walletTestIPv4 + ":8123/v1/ ": walletTestHTTPOrigin,
		"http://" + walletTestIPv4 + ":80/":        "http://" + walletTestIPv4,
		"http://" + walletTestIPv4 + ":443":        "http://" + walletTestIPv4 + ":443",
		"https://" + walletTestIPv4 + ":80/v1":     "https://" + walletTestIPv4 + ":80",
		"http://[" + walletTestIPv6 + "]:8123/":    "http://[" + walletTestIPv6 + "]:8123",
		" https://Sub.Example.COM/v1/ ":            "https://sub.example.com",
		"https://sub.example.com:443/":             "https://sub.example.com",
		"https://sub.example.com:8443/v1":          "https://sub.example.com:8443",
	} {
		got, err := NormalizeAccountWalletURL(raw)
		require.NoError(t, err)
		require.Equal(t, want, got)
	}
	for _, raw := range []string{"", "http://example.com", "https://localhost", "https://foo.localhost", "https://127.0.0.1", "https://10.0.0.1", "https://[::1]", "https://example.com./", "https://user:secret@example.com", "https://example.com/path", "https://example.com/v1/usage", "https://example.com?secret=1", "https://example.com?", "https://example.com#fragment", "https://example.com/%76%31", "https://example.com:99999", strings.Repeat("a", 2049)} {
		_, err := NormalizeAccountWalletURL(raw)
		require.ErrorIs(t, err, ErrWalletURLInvalid, raw)
	}
	for _, raw := range []string{
		"http://127.0.0.1", "http://10.0.0.1", "http://100.64.0.1", "http://169.254.169.254",
		"http://[::ffff:127.0.0.1]", "http://[::1]", "http://[fc00::1]", "http://[64:ff9b::a00:1]",
		"http://0.0.0.1", "http://[2002::1]", "http://[3fff::1]", "http://[2001:db8::1]",
		"http://[" + walletTestIPv6 + "%25eth0]", "http://" + walletTestIPv4 + ":", "http://" + walletTestIPv4 + ":65536",
		"http://user@" + walletTestIPv4, "http://" + walletTestIPv4 + "/v1?x", "http://" + walletTestIPv4 + "/path", "http://" + walletTestIPv4 + "/#",
	} {
		_, err := NormalizeAccountWalletURL(raw)
		require.ErrorIs(t, err, ErrWalletURLInvalid, raw)
	}
}

func TestWalletHTTPIPProbeSaveAndScheduledRefresh(t *testing.T) {
	site := walletTestHTTPOrigin
	for _, mode := range []string{"automatic", "custom"} {
		t.Run(mode, func(t *testing.T) {
			calls := 0
			reader, a := walletFixture(walletTransport{call: func(r *http.Request, _ string, _ int64) (*http.Response, error) {
				calls++
				require.Equal(t, site+"/v1/usage?days=1", r.URL.String())
				require.Equal(t, http.MethodGet, r.Method)
				require.Equal(t, "Bearer private-key", r.Header.Get("Authorization"))
				require.True(t, HTTPUpstreamRedirectsDisabled(r.Context()))
				if mode == "custom" {
					require.True(t, HTTPUpstreamPublicHostsOnly(r.Context()))
				}
				return walletResponse(`{"mode":"unrestricted","isValid":true,"balance":0,"unit":"USD"}`), nil
			}})
			t.Cleanup(reader.Stop)
			reader.test.cfg.Security.URLAllowlist.AllowInsecureHTTP = true
			store := &walletSnapshotFixture{}
			reader.store, reader.accounts = store, &walletAccountFixture{account: a}
			if mode == "automatic" {
				a.Credentials["base_url"] = site + "/v1/"
			} else {
				repo := &walletConfigRepository{}
				reader.test.accountRepo = repo
				rev := reader.Configuration(a).Revision
				probe, err := reader.ProbeConfiguration(t.Context(), a, site+"/v1/", rev)
				require.NoError(t, err)
				require.Equal(t, site, probe.URL)
				require.NotEmpty(t, probe.VerificationToken)
				for _, other := range []string{strings.Replace(site, "http:", "https:", 1), "http://" + walletTestIPv4} {
					_, err = reader.SaveConfiguration(t.Context(), a, other, rev, probe.VerificationToken)
					require.ErrorIs(t, err, ErrWalletNotVerified)
				}
				saved, err := reader.SaveConfiguration(t.Context(), a, site+"/", rev, probe.VerificationToken)
				require.NoError(t, err)
				require.Equal(t, site, saved.URL)
				a.Extra = map[string]any{AccountWalletConfigExtraKey: repo.config}
			}
			require.True(t, reader.Read(t.Context(), a, true).AutoRefresh)
			before := calls
			store.due = true
			reader.refreshDue(t.Context())
			require.Equal(t, before+1, calls)
			reader.test.cfg.Security.URLAllowlist.AllowInsecureHTTP = false
			require.Equal(t, "invalid_base_url", reader.fetch(t.Context(), a).Error)
			require.Equal(t, before+1, calls)
			reader.test.cfg.Security.URLAllowlist.AllowInsecureHTTP = true
			reader.test.cfg.Security.URLAllowlist.Enabled = true
			require.Equal(t, "invalid_base_url", reader.fetch(t.Context(), a).Error)
			require.Equal(t, before+1, calls)
		})
	}
}

func TestWalletHTTPIPCannotReuseSavedKeyAcrossSchemeOrPort(t *testing.T) {
	reader, a := walletFixture(walletTransport{})
	t.Cleanup(reader.Stop)
	a.Extra = map[string]any{AccountWalletConfigExtraKey: map[string]any{"url": walletTestHTTPOrigin, walletQueryKeyField: "stored"}}
	for _, target := range []string{"https://" + walletTestIPv4 + ":8123", "http://" + walletTestIPv4} {
		_, err := reader.ProbeConfigurationAsync(t.Context(), a, target, reader.Configuration(a).Revision, "wallet-probe-fixture", WalletQueryCredential{Mode: "custom"})
		require.ErrorIs(t, err, ErrWalletQueryKeyInvalid)
	}
}

func TestWalletCustomURLUsesSavedKeyAndMinimalHeadersWithoutChangingModelURL(t *testing.T) {
	reader, a := walletFixture(walletTransport{call: func(r *http.Request, _ string, id int64) (*http.Response, error) {
		require.Equal(t, "https://wallet.example.com/v1/usage?days=1", r.URL.String())
		require.Equal(t, "Bearer private-key", r.Header.Get("Authorization"))
		require.Empty(t, r.Header.Get("Host"))
		require.Empty(t, r.Header.Get("Cookie"))
		require.Empty(t, r.Header.Get("X-Original-Secret"))
		require.True(t, HTTPUpstreamRedirectsDisabled(r.Context()))
		require.True(t, HTTPUpstreamPublicHostsOnly(r.Context()))
		require.Equal(t, int64(1), id)
		return walletResponse(`{"mode":"unrestricted","isValid":true,"balance":0,"unit":"USD"}`), nil
	}})
	a.Credentials["header_overrides_enabled"] = true
	a.Credentials["header_overrides"] = map[string]any{"Authorization": "other-key", "Cookie": "secret", "Host": "direct.example", "X-Original-Secret": "private"}
	repo := &walletConfigRepository{}
	reader.test.accountRepo = repo
	before, _ := json.Marshal(a)
	config := reader.Configuration(a)
	probe, err := reader.ProbeConfiguration(t.Context(), a, "https://wallet.example.com/v1", config.Revision)
	require.NoError(t, err)
	require.Equal(t, "0", probe.Wallet.Remaining)
	require.NotEmpty(t, probe.VerificationToken)
	require.Zero(t, repo.calls, "testing never saves")
	after, _ := json.Marshal(a)
	require.Equal(t, before, after)
	saved, err := reader.SaveConfiguration(t.Context(), a, probe.URL, config.Revision, probe.VerificationToken)
	require.NoError(t, err)
	require.Equal(t, probe.URL, saved.URL)
	require.NotEqual(t, config.Revision, saved.Revision)
	require.Equal(t, "https://upstream.example/v1", a.GetCredential("base_url"))
	require.Equal(t, map[string]any{"url": probe.URL, "version": repo.config["version"]}, repo.config)
	require.NotEmpty(t, repo.config["version"])
	public, _ := json.Marshal(saved)
	require.NotContains(t, string(public), "private-key")
}

func TestWalletSaveRequiresSuccessfulUnexpiredProbeOfExactIdentity(t *testing.T) {
	for _, change := range []string{"missing-proof", "url", "key", "proxy", "configuration", "expired", "forged", "restart", "cas"} {
		t.Run(change, func(t *testing.T) {
			reader, a := walletFixture(walletTransport{call: func(*http.Request, string, int64) (*http.Response, error) {
				return walletResponse(`{"mode":"unrestricted","isValid":true,"balance":1,"unit":"USD"}`), nil
			}})
			repo := &walletConfigRepository{}
			reader.test.accountRepo = repo
			revision := reader.Configuration(a).Revision
			probe, err := reader.ProbeConfiguration(t.Context(), a, "https://wallet.example.com", revision)
			require.NoError(t, err)
			target, token := probe.URL, probe.VerificationToken
			switch change {
			case "missing-proof":
				token = ""
			case "url":
				target = "https://other.example.com"
			case "key":
				a.Credentials["api_key"] = "rotated"
			case "proxy":
				id := int64(8)
				a.ProxyID = &id
			case "configuration":
				a.Extra = map[string]any{AccountWalletConfigExtraKey: map[string]any{"url": target, "version": "new"}}
			case "expired":
				expires := strconv.FormatInt(time.Now().Add(-time.Minute).Unix(), 10)
				token = expires + "." + reader.walletSignature("probe", AccountWalletIdentity(a), target, expires)
			case "forged":
				token += "0"
			case "restart":
				reader = NewAccountWalletReader(reader.test)
			case "cas":
				repo.err = ErrWalletConfigChanged
			}
			_, err = reader.SaveConfiguration(t.Context(), a, target, revision, token)
			require.Error(t, err)
			if change != "cas" {
				require.Zero(t, repo.calls)
			}
		})
	}
}

func TestWalletProbeDoesNotVerifyQuotaOrStaleValueAndConfigSeparatesCache(t *testing.T) {
	reader, a := walletFixture(walletTransport{call: func(*http.Request, string, int64) (*http.Response, error) {
		return walletResponse(`{"mode":"quota_limited","isValid":true,"remaining":10,"unit":"USD"}`), nil
	}})
	probe, err := reader.ProbeConfiguration(t.Context(), a, "https://wallet.example.com", reader.Configuration(a).Revision)
	require.NoError(t, err)
	require.Equal(t, "wallet_unavailable", probe.Wallet.Status)
	require.Empty(t, probe.VerificationToken)
	old := AccountWalletIdentity(a)
	a.Extra = map[string]any{AccountWalletConfigExtraKey: map[string]any{"url": "https://wallet.example.com", "version": "one"}}
	require.NotEqual(t, old, AccountWalletIdentity(a))
	repo := &walletConfigRepository{}
	reader.test.accountRepo = repo
	config, err := reader.SaveConfiguration(t.Context(), a, "", reader.Configuration(a).Revision, "")
	require.NoError(t, err)
	require.Empty(t, config.URL)
	require.NotEmpty(t, repo.config["version"], "reset keeps a new version to prevent replay")
}

func TestWalletSavingSameAccountKeyConfigurationOrAutomaticModeIsNoOp(t *testing.T) {
	reader, a := walletFixture(walletTransport{call: func(*http.Request, string, int64) (*http.Response, error) {
		return walletResponse(`{"mode":"unrestricted","isValid":true,"balance":1,"unit":"USD"}`), nil
	}})
	t.Cleanup(reader.Stop)
	repo := &walletConfigRepository{}
	reader.test.accountRepo = repo
	initial := reader.Configuration(a)
	reset, err := reader.SaveConfiguration(t.Context(), a, "", initial.Revision, "")
	require.NoError(t, err)
	require.Equal(t, initial, reset)
	require.Zero(t, repo.calls)
	a.Extra = map[string]any{AccountWalletConfigExtraKey: map[string]any{"url": "https://wallet.example", "version": "original"}}
	current := reader.Configuration(a)
	probe, err := reader.ProbeConfiguration(t.Context(), a, current.URL, current.Revision)
	require.NoError(t, err)
	saved, err := reader.SaveConfiguration(t.Context(), a, "https://wallet.example:443/v1", current.Revision, probe.VerificationToken)
	require.NoError(t, err)
	require.Equal(t, current, saved)
	require.Zero(t, repo.calls)
}
