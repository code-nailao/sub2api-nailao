package service

import (
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWalletDedicatedKeyPersistsEncryptedAndSurvivesCallingKeyRotation(t *testing.T) {
	calls := 0
	transport := walletTransport{call: func(r *http.Request, _ string, _ int64) (*http.Response, error) {
		calls++
		require.Equal(t, "Bearer independent-query-fixture", r.Header.Get("Authorization"))
		require.Equal(t, "https://wallet.example.com/v1/usage?days=1", r.URL.String())
		return walletResponse(`{"mode":"unrestricted","isValid":true,"balance":1,"unit":"USD"}`), nil
	}}
	reader, a := walletFixture(transport)
	cipher := &liveAttestationAES{key: sha256.Sum256([]byte("wallet-test-encryption"))}
	reader.encryptor = cipher
	repo := &walletConfigRepository{}
	reader.test.accountRepo = repo
	input := WalletQueryCredential{Mode: "custom", Key: "independent-query-fixture"}
	revision := reader.Configuration(a).Revision
	probe, err := reader.ProbeConfiguration(t.Context(), a, "https://wallet.example.com", revision, input)
	require.NoError(t, err)
	require.NotEmpty(t, probe.VerificationToken)
	require.Zero(t, repo.calls)
	require.Equal(t, "private-key", a.GetCredential("api_key"))
	saved, err := reader.SaveConfiguration(t.Context(), a, probe.URL, revision, probe.VerificationToken, input)
	require.NoError(t, err)
	require.Equal(t, "custom", saved.KeyMode)
	require.True(t, saved.HasQueryKey)
	persisted, err := json.Marshal(repo.config)
	require.NoError(t, err)
	require.NotContains(t, string(persisted), input.Key)
	visible, err := json.Marshal(saved)
	require.NoError(t, err)
	require.NotContains(t, string(visible), input.Key)
	require.NotContains(t, string(visible), walletQueryKeyField)
	a.Extra = map[string]any{AccountWalletConfigExtraKey: repo.config}
	identity := AccountWalletIdentity(a)
	a.Credentials["api_key"] = "rotated-model-key"
	require.Equal(t, identity, AccountWalletIdentity(a))
	delete(a.Credentials, "api_key")
	require.Equal(t, identity, AccountWalletIdentity(a))
	require.True(t, walletAccountSupported(a))
	restarted, _ := walletFixture(transport)
	restarted.encryptor = cipher
	require.Equal(t, "ready", restarted.readMemory(t.Context(), a, true).Status)
	require.Equal(t, 2, calls)
	// Blank replacement keeps the encrypted credential, without exposing it.
	mode, key, err := restarted.queryCredential(a, WalletQueryCredential{Mode: "custom"})
	require.NoError(t, err)
	require.Equal(t, "custom", mode)
	require.Equal(t, input.Key, key)
	// Corrupt ciphertext fails closed even if a valid calling key is present.
	repo.config[walletQueryKeyField] = "corrupt"
	a.Credentials["api_key"] = "must-not-fallback"
	require.Equal(t, "wallet_query_key_unavailable", restarted.fetch(t.Context(), a).Error)
	require.Equal(t, 2, calls)
}

func TestWalletDedicatedKeyProofCannotBeReusedForDifferentCredentials(t *testing.T) {
	reader, a := walletFixture(walletTransport{call: func(*http.Request, string, int64) (*http.Response, error) {
		return walletResponse(`{"mode":"unrestricted","isValid":true,"balance":1,"unit":"USD"}`), nil
	}})
	reader.encryptor = &liveAttestationAES{key: sha256.Sum256([]byte("wallet-test-encryption"))}
	repo := &walletConfigRepository{}
	reader.test.accountRepo = repo
	input := WalletQueryCredential{Mode: "custom", Key: "query-fixture"}
	revision := reader.Configuration(a).Revision
	probe, err := reader.ProbeConfiguration(t.Context(), a, "https://wallet.example.com", revision, input)
	require.NoError(t, err)
	for _, other := range []WalletQueryCredential{{Mode: "account"}, {Mode: "custom", Key: "another-query-fixture"}} {
		_, err = reader.SaveConfiguration(t.Context(), a, probe.URL, revision, probe.VerificationToken, other)
		require.ErrorIs(t, err, ErrWalletNotVerified)
	}
	_, err = reader.SaveConfiguration(t.Context(), a, "https://other.example.com", revision, probe.VerificationToken, input)
	require.ErrorIs(t, err, ErrWalletNotVerified)
	require.Zero(t, repo.calls)
	// Reset cannot quietly drop a submitted dedicated key.
	_, err = reader.SaveConfiguration(t.Context(), a, "", revision, "", input)
	require.ErrorIs(t, err, ErrWalletQueryKeyInvalid)
}

func TestWalletDedicatedKeyIsAccountBoundAndRequiresAvailableEncryption(t *testing.T) {
	reader, a := walletFixture(walletTransport{})
	_, _, err := reader.queryCredential(a, WalletQueryCredential{Mode: "custom", Key: "query-fixture"})
	require.ErrorIs(t, err, ErrWalletQueryKeyUnavailable)
	reader.encryptor = &liveAttestationAES{key: sha256.Sum256([]byte("wallet-test-encryption"))}
	for _, input := range []WalletQueryCredential{{Mode: "invalid"}, {Mode: "custom"}, {Mode: "account", Key: "unexpected"}, {Mode: "custom", Key: "header\r\ninjection"}} {
		_, _, err = reader.queryCredential(a, input)
		require.ErrorIs(t, err, ErrWalletQueryKeyInvalid)
	}
	ciphertext, err := reader.encryptor.Encrypt(walletKeyPrefix(a) + "query-fixture")
	require.NoError(t, err)
	a.Extra = map[string]any{AccountWalletConfigExtraKey: map[string]any{"url": "https://wallet.example.com", walletQueryKeyField: ciphertext}}
	a.ID++
	_, _, err = reader.queryCredential(a)
	require.ErrorIs(t, err, ErrWalletQueryKeyUnavailable)
}

func TestWalletSwitchingBackToCallingKeyBindsProofToThatKey(t *testing.T) {
	reader, a := walletFixture(walletTransport{call: func(*http.Request, string, int64) (*http.Response, error) {
		return walletResponse(`{"mode":"unrestricted","isValid":true,"balance":1,"unit":"USD"}`), nil
	}})
	reader.encryptor = &liveAttestationAES{key: sha256.Sum256([]byte("wallet-test-encryption"))}
	ciphertext, err := reader.encryptor.Encrypt(walletKeyPrefix(a) + "query-fixture")
	require.NoError(t, err)
	a.Extra = map[string]any{AccountWalletConfigExtraKey: map[string]any{"url": "https://wallet.example.com", walletQueryKeyField: ciphertext}}
	repo := &walletConfigRepository{}
	reader.test.accountRepo = repo
	revision := reader.Configuration(a).Revision
	probe, err := reader.ProbeConfiguration(t.Context(), a, "https://wallet.example.com", revision, WalletQueryCredential{Mode: "account"})
	require.NoError(t, err)
	a.Credentials["api_key"] = "rotated-calling-fixture"
	_, err = reader.SaveConfiguration(t.Context(), a, probe.URL, revision, probe.VerificationToken, WalletQueryCredential{Mode: "account"})
	require.ErrorIs(t, err, ErrWalletNotVerified)
	require.Zero(t, repo.calls)
	reset, err := reader.SaveConfiguration(t.Context(), a, "", revision, "", WalletQueryCredential{Mode: "account"})
	require.NoError(t, err)
	require.False(t, reset.HasQueryKey)
	require.NotContains(t, repo.config, walletQueryKeyField)
}

func TestWalletSavedDedicatedKeyCannotBeProbedOnAnotherOrigin(t *testing.T) {
	calls := 0
	reader, a := walletFixture(walletTransport{call: func(r *http.Request, _ string, _ int64) (*http.Response, error) {
		calls++
		if r.URL.Hostname() == "other.example" {
			require.Equal(t, "Bearer replacement-fixture", r.Header.Get("Authorization"))
		} else {
			require.Equal(t, "wallet.example", r.URL.Hostname())
			require.Equal(t, "Bearer saved-fixture", r.Header.Get("Authorization"))
		}
		return walletResponse(`{"mode":"unrestricted","isValid":true,"balance":1,"unit":"USD"}`), nil
	}})
	t.Cleanup(reader.Stop)
	reader.encryptor = &liveAttestationAES{key: sha256.Sum256([]byte("wallet-test-encryption"))}
	ciphertext, err := reader.encryptor.Encrypt(walletKeyPrefix(a) + "saved-fixture")
	require.NoError(t, err)
	a.Extra = map[string]any{AccountWalletConfigExtraKey: map[string]any{"url": "https://wallet.example", walletQueryKeyField: ciphertext}}
	repo := &walletConfigRepository{}
	reader.test.accountRepo = repo
	revision := reader.Configuration(a).Revision
	keep := WalletQueryCredential{Mode: "custom"}
	for _, target := range []string{"https://other.example", "https://wallet.example:8443"} {
		for _, input := range []WalletQueryCredential{keep, {}} {
			_, err := reader.ProbeConfiguration(t.Context(), a, target, revision, input)
			require.ErrorIs(t, err, ErrWalletQueryKeyInvalid)
			_, err = reader.ProbeConfigurationAsync(t.Context(), a, target, revision, "wallet-probe-fixture", input)
			require.ErrorIs(t, err, ErrWalletQueryKeyInvalid)
			_, err = reader.SaveConfiguration(t.Context(), a, target, revision, "", input)
			require.ErrorIs(t, err, ErrWalletQueryKeyInvalid)
		}
	}
	require.Zero(t, calls, "blocked probes must not make any upstream request")
	require.Zero(t, repo.calls)
	probe, err := reader.ProbeConfiguration(t.Context(), a, "https://Wallet.Example:443/v1/", revision, keep)
	require.NoError(t, err)
	require.NotEmpty(t, probe.VerificationToken)
	probe, err = reader.ProbeConfiguration(t.Context(), a, "https://other.example", revision, WalletQueryCredential{Mode: "custom", Key: "replacement-fixture"})
	require.NoError(t, err)
	require.NotEmpty(t, probe.VerificationToken)
	require.Equal(t, 2, calls)
}

func TestWalletSavingSameDedicatedConfigPreservesCiphertextAndIdentity(t *testing.T) {
	reader, a := walletFixture(walletTransport{call: func(*http.Request, string, int64) (*http.Response, error) {
		return walletResponse(`{"mode":"unrestricted","isValid":true,"balance":1,"unit":"USD"}`), nil
	}})
	t.Cleanup(reader.Stop)
	reader.encryptor = &liveAttestationAES{key: sha256.Sum256([]byte("wallet-test-encryption"))}
	ciphertext, err := reader.encryptor.Encrypt(walletKeyPrefix(a) + "saved-fixture")
	require.NoError(t, err)
	a.Extra = map[string]any{AccountWalletConfigExtraKey: map[string]any{"url": "https://wallet.example", "version": "original", walletQueryKeyField: ciphertext}}
	repo := &walletConfigRepository{}
	reader.test.accountRepo = repo
	identity, current := AccountWalletIdentity(a), reader.Configuration(a)
	for _, input := range []WalletQueryCredential{{Mode: "custom"}, {Mode: "custom", Key: "saved-fixture"}} {
		probe, err := reader.ProbeConfiguration(t.Context(), a, "https://wallet.example:443/v1", current.Revision, input)
		require.NoError(t, err)
		saved, err := reader.SaveConfiguration(t.Context(), a, probe.URL, current.Revision, probe.VerificationToken, input)
		require.NoError(t, err)
		require.Equal(t, current, saved)
		require.Zero(t, repo.calls)
		require.Equal(t, identity, AccountWalletIdentity(a))
	}
	input := WalletQueryCredential{Mode: "custom", Key: "replacement-fixture"}
	probe, err := reader.ProbeConfiguration(t.Context(), a, current.URL, current.Revision, input)
	require.NoError(t, err)
	saved, err := reader.SaveConfiguration(t.Context(), a, current.URL, current.Revision, probe.VerificationToken, input)
	require.NoError(t, err)
	require.Equal(t, 1, repo.calls)
	require.NotEqual(t, current.Revision, saved.Revision)
	require.NotEqual(t, ciphertext, repo.config[walletQueryKeyField])
}
