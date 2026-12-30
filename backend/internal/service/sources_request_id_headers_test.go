//go:build unit

package service

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai_compat"
	"github.com/Wei-Shaw/sub2api/internal/processrole"
	"github.com/stretchr/testify/require"
)

func TestRequestIDHeaderSuggestionsOnlyKnownSingleIDs(t *testing.T) {
	account := &Account{ID: 51601, Extra: map[string]any{AccountExtraUpstreamRequestIDHeader: "X-Fixture-ID"}}
	headers := http.Header{
		"x-ReQUest-Id":       {"fixture-id"},
		"Request-Id":         {"fixture-id"},
		"Authorization":      {"fixture-auth"},
		"Set-Cookie":         {"fixture-cookie"},
		"X-Fixture-ID":       {"custom-id"},
		"X-Other-Request-ID": {"other-id"},
		"X-Api-Key":          {"fixture-key"},
	}
	resp := &http.Response{StatusCode: http.StatusOK, Header: headers}
	require.NoError(t, observeTestRequestIDHeaders(account, resp, nil))
	got := RequestIDHeaderSuggestion(account)
	raw, err := json.Marshal(got)
	require.NoError(t, err)
	require.JSONEq(t, `{"names":["X-Request-ID","Request-ID"],"source":"account_test","conflict":false}`, string(raw))

	// Neither a mutated response nor a mutated DTO may alter the memory entry.
	got.Names[0] = "untrusted"
	headers["Request-Id"][0] = "different"
	require.Equal(t, []string{"X-Request-ID", "Request-ID"}, RequestIDHeaderSuggestion(account).Names)
	require.False(t, RequestIDHeaderSuggestion(account).Conflict)
	require.NoError(t, observeTestRequestIDHeaders(account, resp, nil))
	require.True(t, RequestIDHeaderSuggestion(account).Conflict)

	for _, tc := range []struct {
		name     string
		values   []string
		conflict bool
	}{
		{"empty", []string{" \t "}, false},
		{"multiple", []string{"same", "same"}, true},
		{"joined", []string{"one,two"}, true},
		{"control", []string{"bad\nline"}, false},
		{"long", []string{strings.Repeat("a", maxUsageUpstreamRequestIDLen+1)}, false},
		{"credential", []string{"sk-fixture"}, false},
		{"bearer", []string{"Bearer fixture"}, false},
		{"jwt", []string{"eyJfixture.payload.fixture"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sample := inspectRequestIDHeaders(account, http.Header{"X-Request-ID": tc.values})
			require.Zero(t, sample.present)
			require.Equal(t, tc.conflict, sample.conflict)
		})
	}
	headers["X-Request-Id"] = []string{"duplicate"}
	require.NoError(t, observeTestRequestIDHeaders(account, resp, nil))
	require.Equal(t, []string{"Request-ID"}, RequestIDHeaderSuggestion(account).Names)
	require.True(t, RequestIDHeaderSuggestion(account).Conflict)
}

func TestRequestIDHeaderSuggestionsProcessRoles(t *testing.T) {
	sourcesServiceProcessRoles(t, func(t *testing.T, role processrole.Role) {
		synctest.Test(t, func(t *testing.T) {
			defer requestIDHeaderCache.Close()
			a := &Account{ID: 51602}
			h := http.Header{"X-Request-Id": {"fixture"}}
			require.Nil(t, usageUpstreamRequestIDPtr(a, h, true))
			require.Empty(t, RequestIDHeaderSuggestion(a).Names)
			// Only existing account tests run on the separate admin process.
			if role != processrole.Background {
				require.Nil(t, usageUpstreamRequestIDPtr(a, h, false))
				if role == processrole.Serving {
					require.Empty(t, RequestIDHeaderSuggestion(a).Names)
					require.Zero(t, requestIDHeaderCache.ItemCount())
					return
				}
				require.Equal(t, requestIDSourceGateway, RequestIDHeaderSuggestion(a).Source)
			}
			resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{"X-Oneapi-Request-Id": {"sample"}}}
			for range 3 {
				require.NoError(t, observeTestRequestIDHeaders(a, resp, nil))
			}
			require.Equal(t, 1, requestIDHeaderCache.ItemCount())
			require.Equal(t, &UpstreamRequestIDHeaderSuggestion{
				Names: []string{"X-Oneapi-Request-Id"}, Source: requestIDSourceTest,
			}, RequestIDHeaderSuggestion(a))
			require.Nil(t, a.Extra)
			time.Sleep(requestIDHeaderTTL - time.Second)
			require.NotEmpty(t, RequestIDHeaderSuggestion(a).Names)
			time.Sleep(time.Second)
			require.Empty(t, RequestIDHeaderSuggestion(a).Names, "reading must not extend the TTL")
			require.Zero(t, requestIDHeaderCache.ItemCount())

			for i := range requestIDHeaderCache.maxEntries + 1 {
				observeRequestIDHeaders(&Account{ID: int64(i + 1)}, h, requestIDSourceTest)
			}
			require.Equal(t, requestIDHeaderCache.maxEntries, requestIDHeaderCache.ItemCount())
			require.Empty(t, RequestIDHeaderSuggestion(&Account{ID: 1}).Names)
		})
	})
}

func TestRequestIDHeaderSuggestionsScopeAndFailure(t *testing.T) {
	a := &Account{ID: 51603, Credentials: map[string]any{"api_key": "synthetic"}}
	h := http.Header{"Request-Id": {"fixture"}}
	resp := &http.Response{StatusCode: http.StatusOK, Header: h}
	failed := errors.New("synthetic failure")
	require.ErrorIs(t, observeTestRequestIDHeaders(a, resp, failed), failed)
	require.Empty(t, RequestIDHeaderSuggestion(a).Names)
	resp.StatusCode = http.StatusBadGateway
	require.NoError(t, observeTestRequestIDHeaders(a, resp, nil))
	require.Empty(t, RequestIDHeaderSuggestion(a).Names)
	require.Nil(t, usageUpstreamRequestIDPtr(a, h, false))
	require.Equal(t, []string{"Request-ID"}, RequestIDHeaderSuggestion(a).Names)
	require.Empty(t, RequestIDHeaderSuggestion(&Account{ID: 51604}).Names)
	a.Credentials["base_url"] = "changed"
	require.Empty(t, RequestIDHeaderSuggestion(a).Names)
	delete(a.Credentials, "base_url")
	a.Credentials["api_key"] = "changed"
	require.Empty(t, RequestIDHeaderSuggestion(a).Names)
	a.Extra = map[string]any{AccountExtraUpstreamRequestIDHeader: "Request-ID"}
	require.Equal(t, "fixture", *usageUpstreamRequestIDPtr(a, h, false))
	require.Equal(t, "Request-ID", UpstreamRequestIDHeaderName(a))
	require.Empty(t, RequestIDHeaderSuggestion(&Account{ID: a.ID, ParentAccountID: &a.ID}).Names)
	observeRequestIDHeaders(a, http.Header{"Request-Id": {"bad value"}}, requestIDSourceGateway)
	require.Empty(t, RequestIDHeaderSuggestion(a).Names)
}

func TestRequestIDHeaderSuggestionsIgnoreFailedAccountStream(t *testing.T) {
	c, _ := newTestContext()
	a := &Account{
		ID: 51606, Platform: PlatformOpenAI, Type: AccountTypeAPIKey,
		Credentials: map[string]any{"api_key": "fixture", "base_url": "https://fixture.invalid"},
		Extra:       map[string]any{openai_compat.ExtraKeyResponsesSupported: true},
	}
	resp := newJSONResponse(http.StatusOK, `data: {"type":"response.failed"}`+"\n\n")
	resp.Header.Set("X-Request-ID", "discarded")
	up := &queuedHTTPUpstream{responses: []*http.Response{resp}}
	svc := &AccountTestService{httpUpstream: up, cfg: &config.Config{}}
	require.Error(t, svc.testOpenAIAccountConnection(c, a, "fixture", "", AccountTestModeDefault))
	require.Len(t, up.requests, 1)
	require.Empty(t, RequestIDHeaderSuggestion(a).Names)
}

func TestRequestIDHeaderSuggestionsConcurrentReads(t *testing.T) {
	a := &Account{ID: 51605}
	h := http.Header{"X-Request-Id": {"sample"}}
	observeRequestIDHeaders(a, h, requestIDSourceGateway)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 100 {
				observeRequestIDHeaders(a, h, requestIDSourceGateway)
				RequestIDHeaderSuggestion(a).Names[0] = "copy"
			}
		})
	}
	wg.Wait()
	require.Equal(t, []string{"X-Request-ID"}, RequestIDHeaderSuggestion(a).Names)
}
