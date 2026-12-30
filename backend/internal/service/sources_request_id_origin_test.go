//go:build unit

package service

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
	"github.com/stretchr/testify/require"
)

// Require the same identity at admission, checkpoint, and settlement. The
// ordinary HTTP fixture accepts a checkpoint for any ID.
type requestIDToolJournal struct {
	deepSeekToolsJournal
	opened, settledID string
}

func (j *requestIDToolJournal) BeginDeepSeekUsage(ctx context.Context, id string, key, user, account int64, deadline time.Time) error {
	j.opened = id
	return j.deepSeekToolsJournal.BeginDeepSeekUsage(ctx, id, key, user, account, deadline)
}

func (j *requestIDToolJournal) SaveDeepSeekUsage(ctx context.Context, cp *DeepSeekUsageCheckpoint) error {
	if j.opened == "" || cp.Command.RequestID != j.opened || cp.Usage.RequestID != j.opened {
		return errors.New("unexpected checkpoint identity")
	}
	return j.deepSeekToolsJournal.SaveDeepSeekUsage(ctx, cp)
}

func (j *requestIDToolJournal) SettleDeepSeekUsage(ctx context.Context, id string, key int64) (*DeepSeekUsageSettlement, error) {
	if id != j.opened || j.settledID != "" {
		return nil, errors.New("unexpected settlement identity")
	}
	j.settledID = id
	return j.deepSeekToolsJournal.SettleDeepSeekUsage(ctx, id, key)
}

func TestRequestIDBillingStandaloneToolOrigin(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.ClientRequestID, "shared-client")
	account := deepSeekToolsTestAccount(1, true)
	account.Credentials["api_key"] = "tools"
	var previous string
	for range 2 {
		h := newDeepSeekToolsHarness(t, []Account{account}, func(deepSeekToolsCall) (*http.Response, error) {
			return deepSeekJSONResponse(http.StatusOK, `{"results":[{"title":"fixture","url":"https://fixture.invalid","snippet":"ok"}]}`), nil
		})
		journal := &requestIDToolJournal{}
		h.svc.usageBillingRepo = journal
		rec := httptest.NewRecorder()
		h.serve(t, ctx, rec, deepSeekToolsTestKey(deepSeekToolsAllPrices(), 10), DeepSeekToolSearch, "application/json", []byte(`{"query":"fixture"}`))
		require.Equal(t, http.StatusOK, rec.Code)
		require.Equal(t, 1, h.callCount())
		id := rec.Header().Get("X-Sources-Request-Id")
		require.True(t, strings.HasPrefix(id, "deepseek-tools:"))
		require.NotEqual(t, previous, id)
		previous = id
		require.Equal(t, id, journal.opened)
		require.Equal(t, id, journal.settledID)
		cp := journal.settled(t)
		require.NotNil(t, cp)
		require.Equal(t, id, cp.Command.RequestID)
		require.Equal(t, id, cp.Usage.RequestID)
		require.Positive(t, cp.Command.BalanceCost)
		h.requireReservationReleased(t)
	}
}

func TestRequestIDBillingProtectsLocalOrigin(t *testing.T) {
	ctx := context.WithValue(context.Background(), ctxkey.ClientRequestID, "tools-client")
	a := &Account{Credentials: map[string]any{"api_key": "tools"}}
	k := &APIKey{}
	raw := http.Header{"X-Request-Id": {"deepseek-tools:echo"}}
	other := http.Header{"X-Request-Id": {"another"}}
	masked := accountSafeIDResponse(a, nil, &http.Response{Header: raw}).Header.Clone()
	for _, tc := range []struct {
		name   string
		result OpenAIForwardResult
		want   string
	}{
		{"local", OpenAIForwardResult{RequestID: "deepseek-tools:local"}, "deepseek-tools:local"},
		{"other header", OpenAIForwardResult{RequestID: "deepseek-tools:local", UpstreamHeaders: raw}, "deepseek-tools:local"},
		{"bound journal", OpenAIForwardResult{RequestID: "deepseek-tools:echo", UpstreamHeaders: raw, DeepSeekTools: &DeepSeekToolUsage{}, deepSeekBilling: &deepSeekBillingState{journalID: "deepseek-tools:local"}}, "deepseek-tools:local"},
		{"masked journal", OpenAIForwardResult{RequestID: "deepseek-tools:local", UpstreamHeaders: masked, DeepSeekTools: &DeepSeekToolUsage{}, deepSeekBilling: &deepSeekBillingState{journalID: "deepseek-tools:local"}}, "deepseek-tools:local"},
		{"forced prefix echo", OpenAIForwardResult{RequestID: "deepseek-tools:echo", UpstreamHeaders: raw}, "client:tools-client"},
		{"ordinary", OpenAIForwardResult{RequestID: "tools-plain", UpstreamHeaders: other}, "client:tools-client"},
		{"video", OpenAIForwardResult{RequestID: "grok-video:tools-task", VideoCount: 1, UpstreamHeaders: other}, "grok-video:tools-task"},
		{"video task after echo", OpenAIForwardResult{RequestID: "deepseek-tools:echo", ResponseID: "tools-job", VideoCount: 1, UpstreamHeaders: raw}, "grok-video:tools-job"},
		{"ws turn", OpenAIForwardResult{RequestID: "tools-turn", OpenAIWSMode: true, UpstreamHeaders: other}, "tools-turn"},
		{"ws local fallback", OpenAIForwardResult{OpenAIWSMode: true, wsFallbackBillingID: "tools-fallback", UpstreamHeaders: masked}, "tools-fallback"},
		{"masked ws turn", OpenAIForwardResult{RequestID: "tools-turn", OpenAIWSMode: true, UpstreamHeaders: masked}, "tools-turn"},
		{"masked video task", OpenAIForwardResult{RequestID: "grok-video:tools-task", ResponseID: "tools-task", VideoCount: 1, UpstreamHeaders: masked}, "grok-video:tools-task"},
		{"masked video response", OpenAIForwardResult{ResponseID: "tools-job", VideoCount: 1, UpstreamHeaders: masked}, "grok-video:tools-job"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			billingCtx := usageBillingContext(ctx, a, tc.result.UpstreamHeaders)
			id, err := openAIUsageBillingID(billingCtx, a, k, &tc.result)
			require.NoError(t, err)
			require.Equal(t, tc.want, id)
		})
	}
	for _, result := range []*OpenAIForwardResult{
		{RequestID: "deepseek-tools:echo", UpstreamHeaders: raw},
		{RequestID: "grok_audio:deepseek-tools:echo", UpstreamHeaders: raw},
		{RequestID: "deepseek-tools:echo", UpstreamHeaders: masked},
		{RequestID: "deepseek-tools:echo", UpstreamHeaders: raw, OpenAIWSMode: true},
		{UpstreamHeaders: masked},
	} {
		_, err := openAIUsageBillingID(context.Background(), a, k, result)
		require.ErrorIs(t, err, ErrUsageBillingRequestIDRequired)
	}
}

func TestRequestIDBillingCheckedContextSurvivesScrubbing(t *testing.T) {
	a := &Account{Credentials: map[string]any{"api_key": "tools"}}
	h := http.Header{"X-Request-Id": {"deepseek-tools:echo"}}
	for _, tc := range []struct{ client, local, want string }{
		{"tools-client", "local", "client:tools-client"},
		{"", "tools-local", "local:tools-local"},
		{"deepseek-tools:echo", "local", "local:local"},
		{"grok_audio:deepseek-tools:echo", "local", "local:local"},
		{"deepseek-tools:echo", "", ""},
	} {
		ctx := context.WithValue(context.Background(), ctxkey.ClientRequestID, tc.client)
		ctx = context.WithValue(ctx, ctxkey.RequestID, tc.local)
		req := (&http.Request{}).WithContext(ctx)
		masked := accountSafeIDResponse(a, req, &http.Response{Header: h}).Header.Clone()
		var wire bytes.Buffer
		require.NoError(t, masked.Write(&wire))
		require.Empty(t, wire.String())
		require.True(t, requestIDWasRedacted(a, masked, ""))
		for _, headers := range []http.Header{h, masked} {
			clean := usageBillingContext(ctx, a, headers)
			require.Equal(t, tc.want, usageBillingContextID(clean))
			require.Equal(t, tc.want, resolveUsageBillingPayloadFingerprint(clean, ""))
			id, err := openAIUsageBillingID(clean, a, &APIKey{}, &OpenAIForwardResult{UpstreamHeaders: headers})
			if tc.want == "" {
				require.ErrorIs(t, err, ErrUsageBillingRequestIDRequired)
			} else {
				require.NoError(t, err)
				require.Equal(t, tc.want, id)
			}
		}
	}
}

func TestRequestIDBillingCacheIdentityDoesNotDependOnCredentialText(t *testing.T) {
	a := &Account{Credentials: map[string]any{"api_key": "k"}}
	ctx := context.WithValue(context.Background(), ctxkey.ClientRequestID, "key-context")
	require.Equal(t, "client:key-context", usageBillingContextID(usageBillingContext(ctx, a, nil)))
	same := context.WithValue(ctx, ctxkey.ClientRequestID, "k")
	require.Empty(t, usageBillingContextID(usageBillingContext(same, a, nil)))
	_, err := openAIUsageBillingID(usageBillingContext(same, a, nil), a, &APIKey{}, &OpenAIForwardResult{RequestID: "k"})
	require.ErrorIs(t, err, ErrUsageBillingRequestIDRequired)
	for _, id := range []string{GeminiCachedContentCreateUsageRequestID("k"), GeminiCachedContentPatchUsageRequestID("k")} {
		require.False(t, requestIDWasRedacted(a, nil, id))
		require.Equal(t, id, resolveUsageBillingRequestID(ctx, id))
		require.True(t, requestIDWasRedacted(a, http.Header{"X-Request-Id": {id}}, id))
	}
}
