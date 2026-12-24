//go:build unit

package admin

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/enttest"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

const (
	passkeyKey = service.SettingKeyPasskeyEnabled
	pkceKey    = service.SettingKeyOIDCConnectUsePKCE
	idTokenKey = service.SettingKeyOIDCConnectValidateIDToken
)

func passkeyAdminSettings(t *testing.T, h *SettingHandler) map[string]any {
	t.Helper()
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/admin/settings", nil)
	h.GetSettings(c)
	require.Equal(t, http.StatusOK, rec.Code)
	var response struct{ Data map[string]any }
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &response))
	return response.Data
}

func loginTestDB(t *testing.T) (*sql.DB, service.SettingRepository) {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	db.SetMaxOpenConns(1)
	_, err = db.Exec("PRAGMA foreign_keys = ON")
	require.NoError(t, err)
	client := enttest.NewClient(t, enttest.WithOptions(dbent.Driver(entsql.OpenDB(dialect.SQLite, db))))
	t.Cleanup(func() { _ = client.Close() })
	return db, repository.NewSettingRepository(client)
}

func TestPasskeySettingsPreserveOIDCInheritance(t *testing.T) {
	gin.SetMode(gin.TestMode)
	type scenario struct {
		name           string
		stored         map[string]string
		deployment     config.OIDCConnectConfig
		pkce, validate bool
	}
	cases := []scenario{
		{"masked old switch", map[string]string{passkeyKey: "true"}, config.OIDCConnectConfig{}, true, true},
		{"initialized", nil, config.OIDCConnectConfig{}, true, true},
	}
	// Legacy rows override deployment settings independently for each policy.
	for _, base := range []scenario{
		{"legacy", nil, config.OIDCConnectConfig{}, true, true},
		{"pkce off", nil, config.OIDCConnectConfig{UsePKCEExplicit: true, ValidateIDTokenExplicit: true, ValidateIDToken: true}, false, true},
		{"validation off", nil, config.OIDCConnectConfig{UsePKCEExplicit: true, UsePKCE: true, ValidateIDTokenExplicit: true}, true, false},
	} {
		for _, pkce := range []string{"missing", "true", "false"} {
			for _, validation := range []string{"missing", "true", "false"} {
				tc := base
				tc.name = "matrix/" + base.name + "/" + pkce + "/" + validation
				tc.stored = map[string]string{}
				if pkce != "missing" {
					tc.stored[pkceKey] = pkce
					tc.pkce = pkce == "true"
				}
				if validation != "missing" {
					tc.stored[idTokenKey] = validation
					tc.validate = validation == "true"
				}
				cases = append(cases, tc)
			}
		}
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			_, repo := loginTestDB(t)
			cfg := &config.Config{Default: config.DefaultConfig{UserConcurrency: 5}, OIDC: tc.deployment}
			svc := service.NewSettingService(repo, cfg)
			if tc.stored != nil {
				// Existing installations skip initial seeding, even if new keys are absent.
				require.NoError(t, repo.Set(ctx, service.SettingKeyRegistrationEnabled, "true"))
				require.NoError(t, repo.SetMultiple(ctx, tc.stored))
			}
			require.NoError(t, svc.InitializeDefaultSettings(ctx))
			// Local fixtures supply all endpoints, so the login resolver never needs discovery.
			require.NoError(t, repo.SetMultiple(ctx, map[string]string{
				service.SettingKeyTotpEnabled:                    "true",
				service.SettingKeySessionBindingEnabled:          "true",
				service.SettingKeyStepUpEnabled:                  "true",
				service.SettingKeyPasswordResetEnabled:           "true",
				service.SettingKeyOIDCConnectEnabled:             "true",
				service.SettingKeyOIDCConnectClientID:            "test-client",
				service.SettingKeyOIDCConnectTokenAuthMethod:     "none",
				service.SettingKeyOIDCConnectIssuerURL:           "https://issuer.example.test",
				service.SettingKeyOIDCConnectAuthorizeURL:        "https://issuer.example.test/authorize",
				service.SettingKeyOIDCConnectTokenURL:            "https://issuer.example.test/token",
				service.SettingKeyOIDCConnectJWKSURL:             "https://issuer.example.test/jwks",
				service.SettingKeyOIDCConnectRedirectURL:         "https://app.example.test/callback",
				service.SettingKeyOIDCConnectFrontendRedirectURL: "/callback",
				service.SettingKeyOIDCConnectAllowedSigningAlgs:  "RS256",
				service.SettingKeyOIDCConnectScopes:              "openid",
			}))
			h := NewSettingHandler(svc, nil, nil, nil, nil, nil, nil)
			before, err := repo.GetAll(ctx)
			require.NoError(t, err)
			check := func(enabled bool) {
				t.Helper()
				got := passkeyAdminSettings(t, h)
				require.Equal(t, []any{tc.pkce, tc.validate}, []any{got[pkceKey], got[idTokenKey]}, "admin PKCE and ID token validation")
				login, err := svc.GetOIDCConnectOAuthConfig(ctx)
				require.NoError(t, err)
				require.Equal(t, tc.pkce, login.UsePKCE)
				require.Equal(t, tc.validate, login.ValidateIDToken)
				require.Equal(t, enabled, got[passkeyKey])
				effective, err := svc.PasskeyEnabled(ctx)
				require.NoError(t, err)
				require.Equal(t, enabled, effective)
				public, err := svc.GetPublicSettings(ctx)
				require.NoError(t, err)
				require.Equal(t, enabled, public.PasskeyEnabled)
			}
			check(false)
			if tc.stored != nil {
				require.Equal(t, http.StatusOK, doUpdateSettings(t, h, map[string]any{"site_name": "Local"}, nil).Code)
				check(false)
				before, err = repo.GetAll(ctx)
				require.NoError(t, err)
				for _, key := range []string{pkceKey, idTokenKey} {
					require.Equal(t, tc.stored[key], before[key])
					if _, ok := tc.stored[key]; !ok {
						require.NotContains(t, before, key)
					}
				}
			}
			require.Equal(t, http.StatusBadRequest, doUpdateSettings(t, h, map[string]any{passkeyKey: true}, nil).Code)
			for i, enabled := range []bool{false, true, false} {
				if i == 1 {
					cfg.WebAuthn = config.WebAuthnConfig{Enabled: true, RPID: "app.example.test", RPOrigins: []string{"https://app.example.test"}}
					svc = service.NewSettingService(repo, cfg)
					h = NewSettingHandler(svc, nil, nil, nil, nil, nil, nil)
					check(false)
				}
				rec := doUpdateSettings(t, h, map[string]any{passkeyKey: enabled}, nil)
				require.Equal(t, http.StatusOK, rec.Code)
				check(enabled)
				saved, err := repo.GetAll(ctx)
				require.NoError(t, err)
				before[passkeyKey] = strconv.FormatBool(enabled)
				require.True(t, maps.Equal(before, saved), "only the explicit Passkey key may change")
			}
			if tc.name == "matrix/legacy/missing/missing" {
				t.Run("late disable", func(t *testing.T) {
					other := NewSettingHandler(svc, nil, nil, nil, nil, nil, nil)
					wrapped := &loginCommitHook{SettingRepository: repo, before: func() {
						require.Equal(t, http.StatusOK, doUpdateSettings(t, other, map[string]any{service.SettingKeyOIDCConnectEnabled: false}, nil).Code)
					}}
					first := NewSettingHandler(service.NewSettingService(wrapped, cfg), nil, nil, nil, nil, nil, nil)
					rec := doUpdateSettings(t, first, map[string]any{passkeyKey: true, service.SettingKeyOIDCConnectProviderName: "Not saved"}, nil)
					require.Equal(t, http.StatusConflict, rec.Code)
					require.Contains(t, rec.Body.String(), "OIDC_SETTINGS_CHANGED")
					saved, err := repo.GetAll(ctx)
					require.NoError(t, err)
					require.Equal(t, "false", saved[service.SettingKeyOIDCConnectEnabled])
					saved[service.SettingKeyOIDCConnectEnabled] = "true"
					require.True(t, maps.Equal(before, saved))
					require.NoError(t, repo.Set(ctx, service.SettingKeyOIDCConnectEnabled, "true"))
				})
				t.Run("explicit zero and empty paths", func(t *testing.T) {
					for _, key := range []string{service.SettingKeyOIDCConnectUserInfoEmailPath, service.SettingKeyOIDCConnectUserInfoIDPath, service.SettingKeyOIDCConnectUserInfoUsernamePath} {
						require.NoError(t, repo.Set(ctx, key, "old.path"))
						require.NoError(t, repo.Set(ctx, service.SettingKeyOIDCConnectClockSkewSeconds, "73"))
						body := map[string]any{passkeyKey: false, key: "", service.SettingKeyOIDCConnectClockSkewSeconds: 0}
						require.Equal(t, http.StatusOK, doUpdateSettings(t, h, body, nil).Code)
						got := passkeyAdminSettings(t, h)
						require.Equal(t, float64(0), got[service.SettingKeyOIDCConnectClockSkewSeconds])
						require.Equal(t, "", got[key])
						login, err := svc.GetOIDCConnectOAuthConfig(ctx)
						require.NoError(t, err)
						require.Zero(t, login.ClockSkewSeconds)
					}
					login, err := svc.GetOIDCConnectOAuthConfig(ctx)
					require.NoError(t, err)
					require.Empty(t, login.UserInfoEmailPath)
					require.Empty(t, login.UserInfoIDPath)
					require.Empty(t, login.UserInfoUsernamePath)
				})
				before, err = repo.GetAll(ctx)
				require.NoError(t, err)
				// A display-name edit must not materialize inherited login controls.
				for _, enabled := range []bool{true, false} {
					body := map[string]any{passkeyKey: enabled, service.SettingKeyOIDCConnectProviderName: "New name"}
					require.Equal(t, http.StatusOK, doUpdateSettings(t, h, body, nil).Code)
					before[service.SettingKeyOIDCConnectProviderName] = "New name"
					before[passkeyKey] = strconv.FormatBool(enabled)
					saved, err := repo.GetAll(ctx)
					require.NoError(t, err)
					require.True(t, maps.Equal(before, saved))
					check(enabled)
				}
				// A failed mixed edit cannot partially persist Passkey. Retrying a
				// single policy change uses the persisted OIDC enablement for validation.
				invalid := map[string]any{passkeyKey: true, service.SettingKeyOIDCConnectIssuerURL: "invalid"}
				require.Equal(t, http.StatusBadRequest, doUpdateSettings(t, h, invalid, nil).Code)
				check(false)
				partial := map[string]any{passkeyKey: true, pkceKey: false}
				require.Equal(t, http.StatusOK, doUpdateSettings(t, h, partial, nil).Code)
				login, err := svc.GetOIDCConnectOAuthConfig(ctx)
				require.NoError(t, err)
				require.False(t, login.UsePKCE)
				require.True(t, login.ValidateIDToken)
				// Explicit edits on the same tab must still pass through normal validation.
				rec := doUpdateSettings(t, h, map[string]any{
					passkeyKey: true, service.SettingKeyOIDCConnectEnabled: true, pkceKey: false,
				}, nil)
				require.Equal(t, http.StatusOK, rec.Code)
				raw, err := repo.GetAll(ctx)
				require.NoError(t, err)
				require.Equal(t, "false", raw[pkceKey])
				require.NotContains(t, raw, idTokenKey)
				for _, enabled := range []bool{true, false} {
					rec := doUpdateSettings(t, h, map[string]any{
						passkeyKey: enabled, service.SettingKeyOIDCConnectEnabled: true,
						pkceKey: enabled, idTokenKey: !enabled,
					}, nil)
					require.Equal(t, http.StatusOK, rec.Code)
					got := passkeyAdminSettings(t, h)
					require.Equal(t, enabled, got[pkceKey])
					require.Equal(t, !enabled, got[idTokenKey])
				}
			}
		})
	}
}

type loginCommitHook struct {
	service.SettingRepository
	before func()
}

func (r *loginCommitHook) CommitLoginSettings(ctx context.Context, updates map[string]string, guard, enabled bool) ([]string, error) {
	r.before()
	return r.SettingRepository.(service.LoginSettingsWriter).CommitLoginSettings(ctx, updates, guard, enabled)
}

func TestLoginSettingsOrdinarySaveKeepsInheritedOIDC(t *testing.T) {
	for _, stored := range []map[string]string{{}, {pkceKey: "false"}, {idTokenKey: "true"}, {pkceKey: "true", idTokenKey: "false"}} {
		h, repo := newStepUpSwitchTestHandler(t, maps.Clone(stored))
		before := passkeyAdminSettings(t, h)
		rec := doUpdateSettings(t, h, map[string]any{"site_name": "Local"}, nil)
		require.Equal(t, http.StatusOK, rec.Code)
		after := passkeyAdminSettings(t, h)
		for _, key := range []string{pkceKey, idTokenKey} {
			require.Equal(t, before[key], after[key], key)
			_, sent := repo.lastUpdates[key]
			require.False(t, sent, key)
		}
		require.Equal(t, "Local", repo.values[service.SettingKeySiteName])
	}
}

type loginReadbackFailure struct {
	service.SettingRepository
	service.LoginSettingsWriter
	reads int
}

func (r *loginReadbackFailure) GetAll(ctx context.Context) (map[string]string, error) {
	r.reads++
	if r.reads == 2 {
		return nil, errors.New("synthetic readback failure")
	}
	return r.SettingRepository.GetAll(ctx)
}

func TestLoginSettingsCommitSurvivesReadbackFailure(t *testing.T) {
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	for _, mixed := range []bool{false, true} {
		logs.Reset()
		db, real := loginTestDB(t)
		require.NoError(t, real.SetMultiple(t.Context(), map[string]string{passkeyKey: "true", "promo_code_enabled": "true"}))
		repo := &loginReadbackFailure{SettingRepository: real, LoginSettingsWriter: real.(service.LoginSettingsWriter)}
		svc := service.NewSettingService(repo, &config.Config{WebAuthn: config.WebAuthnConfig{Enabled: true}})
		h := NewSettingHandler(svc, nil, nil, nil, nil, nil, nil)
		body := map[string]any{passkeyKey: false}
		want := []string{passkeyKey}
		if mixed {
			body["promo_code_enabled"] = true
			body["allow_user_view_error_requests"] = true
			body["site_subtitle"] = "private-test-text"
			want = append(want, "allow_user_view_error_requests", "site_subtitle")
		}
		rec := doUpdateSettings(t, h, body, nil)
		stored, err := real.GetValue(t.Context(), passkeyKey)
		require.NoError(t, err)
		require.Equal(t, "false", stored)
		require.Equal(t, http.StatusOK, rec.Code)
		var receipt struct {
			Data struct {
				Committed bool     `json:"settings_committed"`
				Refresh   bool     `json:"settings_refresh_required"`
				Changed   []string `json:"changed_keys"`
			}
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &receipt))
		require.True(t, receipt.Data.Committed && receipt.Data.Refresh)
		require.ElementsMatch(t, want, receipt.Data.Changed)
		require.NotContains(t, rec.Body.String(), "private-test-text")
		require.NotContains(t, logs.String(), "private-test-text")
		require.NotContains(t, logs.String(), "promo_code_enabled")
		for _, key := range want {
			require.Contains(t, logs.String(), key)
		}
		require.Equal(t, false, passkeyAdminSettings(t, h)[passkeyKey])
		logs.Reset()
		require.Equal(t, http.StatusOK, doUpdateSettings(t, h, body, nil).Code)
		require.NotContains(t, logs.String(), "settings updated")
		if mixed {
			_, err := db.Exec("CREATE TRIGGER reject_test BEFORE INSERT ON settings WHEN NEW.key='site_subtitle' BEGIN SELECT RAISE(ABORT, 'private-test-text'); END")
			require.NoError(t, err)
			body[passkeyKey] = true
			body["site_subtitle"] = "rejected"
			failed := doUpdateSettings(t, h, body, nil)
			require.Equal(t, http.StatusInternalServerError, failed.Code)
			require.NotContains(t, failed.Body.String(), "private-test-text")
			require.NotContains(t, logs.String(), "private-test-text")
			require.NotContains(t, logs.String(), "settings updated")
			require.Equal(t, false, passkeyAdminSettings(t, h)[passkeyKey])
		}
	}
}

func TestPasskeySettingsNullAndUnauthorizedStepUpChange(t *testing.T) {
	h, repo := newStepUpSwitchTestHandler(t, map[string]string{
		service.SettingKeyStepUpEnabled: "true", passkeyKey: "true",
	})
	require.Equal(t, http.StatusOK, doUpdateSettings(t, h, map[string]any{passkeyKey: nil}, nil).Code)
	require.Empty(t, repo.lastUpdates)
	rec := doUpdateSettings(t, h, map[string]any{passkeyKey: false, service.SettingKeyStepUpEnabled: false}, nil)
	require.Equal(t, http.StatusUnauthorized, rec.Code)
	require.Empty(t, repo.lastUpdates)
}

func TestPasskeySettingsRejectMixedSaveWithoutPartialWrite(t *testing.T) {
	h, repo := newStepUpSwitchTestHandler(t, map[string]string{passkeyKey: "true"})
	for _, tc := range []struct {
		patch  map[string]any
		status int
	}{
		{map[string]any{passkeyKey: true, "promo_code_enabled": true}, http.StatusBadRequest},
		{map[string]any{passkeyKey: false, pkceKey: true}, http.StatusConflict},
		{map[string]any{passkeyKey: false, "payment_enabled": true}, http.StatusBadRequest},
		{map[string]any{passkeyKey: false, "unknown_setting": true}, http.StatusBadRequest},
	} {
		rec := doUpdateSettings(t, h, tc.patch, nil)
		require.Equal(t, tc.status, rec.Code)
		require.Empty(t, repo.lastUpdates)
		require.Equal(t, "true", repo.values[passkeyKey])
	}
}

// Interleave a second admin's edit just before the first save commits.
type passkeyConcurrentRepo struct {
	*settingHandlerRepoStub
	other       map[string]string
	beforeWrite func()
}

func (r *passkeyConcurrentRepo) CommitLoginSettings(ctx context.Context, updates map[string]string, guard, enabled bool) ([]string, error) {
	if r.beforeWrite != nil {
		r.beforeWrite()
	}
	maps.Copy(r.values, r.other)
	return r.settingHandlerRepoStub.CommitLoginSettings(ctx, updates, guard, enabled)
}

func (r *passkeyConcurrentRepo) SetMultiple(ctx context.Context, updates map[string]string) error {
	maps.Copy(r.values, r.other)
	return r.settingHandlerRepoStub.SetMultiple(ctx, updates)
}

func TestPasskeySettingsDoNotOverwriteConcurrentEdits(t *testing.T) {
	policyEdit := map[string]string{
		pkceKey: "true", idTokenKey: "true",
		service.SettingKeyStepUpEnabled:                       "true",
		service.SettingKeySessionBindingEnabled:               "true",
		service.SettingKeyRegistrationEmailDomainQuotaEnabled: "true",
		service.SettingKeyAPIKeyACLTrustForwardedIP:           "true",
		service.SettingKeyAllowUserViewErrorRequests:          "true",
		service.SettingKeyChannelMonitorEnabled:               "false",
		service.SettingKeySubscriptionEnabled:                 "false",
	}
	for _, tc := range []struct {
		name    string
		request map[string]any
		other   map[string]string
	}{
		{"switch only", map[string]any{passkeyKey: false}, policyEdit},
		{"mixed", map[string]any{passkeyKey: true, "promo_code_enabled": true}, policyEdit},
		{"other save during rollback", map[string]any{"promo_code_enabled": true}, map[string]string{passkeyKey: "false"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			repo := &passkeyConcurrentRepo{
				settingHandlerRepoStub: &settingHandlerRepoStub{values: map[string]string{passkeyKey: "true", pkceKey: "false", idTokenKey: "false"}},
				other:                  tc.other,
			}
			svc := service.NewSettingService(repo, &config.Config{WebAuthn: config.WebAuthnConfig{Enabled: true}})
			h := NewSettingHandler(svc, nil, nil, nil, nil, nil, nil)
			require.Equal(t, http.StatusOK, doUpdateSettings(t, h, tc.request, nil).Code)
			if tc.request[passkeyKey] != nil {
				require.Len(t, repo.lastUpdates, len(tc.request))
			}
			for key, value := range tc.other {
				require.NotContains(t, repo.lastUpdates, key)
				require.Equal(t, value, repo.values[key])
			}
			for key, value := range tc.request {
				require.Equal(t, strconv.FormatBool(value.(bool)), repo.lastUpdates[key])
			}
		})
	}
}

func TestPasskeySettingsPreserveInterleavedAdminSave(t *testing.T) {
	other := map[string]any{
		service.SettingKeyAPIKeyACLTrustForwardedIP:  true,
		service.SettingKeyAllowUserViewErrorRequests: true,
		service.SettingKeyChannelMonitorEnabled:      false,
		service.SettingKeySubscriptionEnabled:        false,
	}
	shared := &settingHandlerRepoStub{values: map[string]string{passkeyKey: "true"}}
	for key, value := range other {
		shared.values[key] = strconv.FormatBool(!value.(bool))
	}
	cfg := &config.Config{WebAuthn: config.WebAuthnConfig{Enabled: true}}
	second := NewSettingHandler(service.NewSettingService(shared, cfg), nil, nil, nil, nil, nil, nil)
	var intervening map[string]string
	firstRepo := &passkeyConcurrentRepo{settingHandlerRepoStub: shared, beforeWrite: func() {
		require.Equal(t, http.StatusOK, doUpdateSettings(t, second, other, nil).Code)
		intervening = maps.Clone(shared.values)
	}}
	first := NewSettingHandler(service.NewSettingService(firstRepo, cfg), nil, nil, nil, nil, nil, nil)
	body := map[string]any{passkeyKey: false, service.SettingKeyPromoCodeEnabled: true}
	require.Equal(t, http.StatusOK, doUpdateSettings(t, first, body, nil).Code)
	for key, value := range other {
		require.Equal(t, strconv.FormatBool(value.(bool)), shared.values[key], key)
	}
	intervening[passkeyKey] = "false"
	intervening[service.SettingKeyPromoCodeEnabled] = "true"
	require.True(t, maps.Equal(intervening, shared.values))
}
