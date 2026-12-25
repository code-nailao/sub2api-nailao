package service

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestNoticeRuleValidation(t *testing.T) {
	valid := NoticeRule{
		Scope: "group", TargetID: 1, Metric: noticeWallet, Threshold: "0.001", Unit: "TEST",
		Cooldown: 5, ChannelIDs: []int64{3, 2},
	}
	ok := valid
	require.NoError(t, validateNoticeRule(&ok))
	require.Equal(t, []int64{2, 3}, ok.ChannelIDs)
	for name, edit := range map[string]func(*NoticeRule){
		"empty unit":        func(r *NoticeRule) { r.Unit = "" },
		"URL unit":          func(r *NoticeRule) { r.Unit = "https://fixture.invalid" },
		"non-decimal":       func(r *NoticeRule) { r.Threshold = "1/2" },
		"negative":          func(r *NoticeRule) { r.Threshold = "-1" },
		"no cooldown":       func(r *NoticeRule) { r.Cooldown = 0 },
		"duplicate channel": func(r *NoticeRule) { r.ChannelIDs = []int64{2, 2} },
		"negative channel":  func(r *NoticeRule) { r.ChannelIDs = []int64{-1} },
		"unscoped":          func(r *NoticeRule) { r.Scope = "" },
		"all targets":       func(r *NoticeRule) { r.TargetID = 0 },
		"false quota unit":  func(r *NoticeRule) { r.Metric = noticeQuota7d },
		"excessive quota":   func(r *NoticeRule) { r.Metric, r.Unit, r.Threshold = noticeQuota7d, "", "101" },
		"5h failures":       func(r *NoticeRule) { r.Metric, r.Unit, r.NotifyFailure = noticeQuota5h, "", true },
	} {
		t.Run(name, func(t *testing.T) {
			spec := valid
			edit(&spec)
			require.ErrorIs(t, validateNoticeRule(&spec), ErrNoticeInput)
		})
	}
	require.ErrorIs(t, func() error { _, _, err := (NoticePage{1, 101}).bounds(); return err }(), ErrNoticeInput)
}

func TestNoticePublicDestinationAndPinnedDial(t *testing.T) {
	for _, raw := range []string{
		"http://fixture.example/hooks",
		"https://localhost./hooks",
		"https://127.0.0.1/hooks",
		"https://[::ffff:127.0.0.1]/hooks",
		"https://metadata.invalid.internal/hooks",
		"https://a:b@fixture.example/hooks",
		"https://fixture.example/hooks#token",
		"https://fixture.example/hooks?broken=%",
		"https://fixture.example:0/hooks",
	} {
		_, _, err := noticeWebhookURL("webhook", raw)
		require.ErrorIs(t, err, ErrNoticeDestination)
		require.NotContains(t, err.Error(), raw)
	}
	_, normalized, err := noticeWebhookURL("webhook", "https://FIXTURE.example:443/path?b=fixture&a=test")
	require.NoError(t, err)
	_, equivalent, err := noticeWebhookURL("webhook", "https://fixture.example/path?a=test&b=fixture")
	require.NoError(t, err)
	require.Equal(t, normalized, equivalent)

	// A mixed DNS answer is rejected before a socket opens. The caller never
	// resolves a hostname again after the validated answer has been pinned.
	public := netip.AddrFrom4([4]byte{11, 0, 0, 1})
	private := netip.MustParseAddr("192.0.2.2")
	var resolved, dialed int
	resolve := func(context.Context, string) ([]netip.Addr, error) {
		resolved++
		return []netip.Addr{public, private}, nil
	}
	dial := func(_ context.Context, _ string, address string) (net.Conn, error) {
		dialed++
		require.Equal(t, net.JoinHostPort(public.String(), "443"), address)
		client, server := net.Pipe()
		_ = server.Close()
		return client, nil
	}
	_, err = noticeDialPublic(t.Context(), "tcp", "fixture.example:443", resolve, dial)
	require.ErrorIs(t, err, ErrNoticeDestination)
	require.Zero(t, dialed)
	conn, err := noticeDialPublic(t.Context(), "tcp", "fixture.example:443", func(_ context.Context, host string) ([]netip.Addr, error) {
		require.Equal(t, "fixture.example", host)
		resolved++
		return []netip.Addr{public}, nil
	}, dial)
	require.NoError(t, err)
	_ = conn.Close()
	require.Equal(t, 2, resolved)
	require.Equal(t, 1, dialed)
}

type noticeTestTransport func(*http.Request) (*http.Response, error)

func (f noticeTestTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestNoticeDeliveryResultsAndProviderPayloads(t *testing.T) {
	now := time.Now().UTC()
	record := NoticeRecord{ID: "1", Event: "test"}
	for _, tc := range []struct {
		kind, body, state string
		response          int
	}{
		{"webhook", "", "sent", 204},
		{"wecom", `{"errcode":0}`, "sent", 200},
		{"dingtalk", `{"errcode":0}`, "sent", 200},
		{"feishu", `{"code":0}`, "sent", 200},
		{"bark", `{"code":200}`, "sent", 200},
		{"bark", "", "sent", 200},
		{"bark", `{"code":401,"message":"fixture body secret"}`, "failed", 200},
		{"feishu", `{"code":42,"msg":"fixture body secret"}`, "failed", 200},
		{"wecom", `{"message":"fixture body secret"}`, "uncertain", 200},
		{"wecom", strings.Repeat("x", noticeMaxResponse+1), "uncertain", 200},
		{"webhook", "", "failed", 307},
		{"webhook", "", "retry", 429},
		{"webhook", "", "uncertain", 500},
	} {
		t.Run(tc.kind+"_"+tc.state, func(t *testing.T) {
			var requests int
			client := &http.Client{Transport: noticeTestTransport(func(req *http.Request) (*http.Response, error) {
				requests++
				require.Equal(t, "fixture.example", req.URL.Hostname())
				require.Equal(t, http.MethodPost, req.Method)
				require.Nil(t, req.GetBody)
				var body map[string]any
				require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
				switch tc.kind {
				case "webhook":
					require.Equal(t, "test", body["event"])
					require.NotEmpty(t, req.Header.Get("X-Account-Ops-Signature"))
				case "wecom":
					require.Equal(t, "text", body["msgtype"])
				case "dingtalk":
					require.NotEmpty(t, req.URL.Query().Get("sign"))
					require.NotEmpty(t, req.URL.Query().Get("timestamp"))
				case "feishu":
					require.NotEmpty(t, body["sign"])
					require.NotEmpty(t, body["timestamp"])
				case "bark":
					require.NotEmpty(t, body["title"])
				}
				return &http.Response{StatusCode: tc.response,
					Header: http.Header{"Location": {"https://other.example/secret"}, "Retry-After": {"120"}},
					Body:   io.NopCloser(strings.NewReader(tc.body))}, nil
			})}
			out := sendNoticeHTTP(t.Context(), client, tc.kind, "https://fixture.example/credential", "fixture-secret", record, now)
			require.Equal(t, tc.state, out.status)
			require.NotContains(t, out.code, "secret")
			require.Equal(t, 1, requests)
			if tc.state == "retry" {
				require.Equal(t, 2*time.Minute, out.retry)
			}
		})
	}
	client := &http.Client{Transport: noticeTestTransport(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("fixture leaked source URL or response")
	})}
	require.Equal(t, noticeDeliveryResult{status: "uncertain", code: "result_unknown"},
		sendNoticeHTTP(t.Context(), client, "webhook", "https://fixture.example/fixture", "", record, now))
}

type noticeTestEmail func(context.Context, string, string, string) error

func (f noticeTestEmail) SendEmail(ctx context.Context, to, title, body string) error {
	return f(ctx, to, title, body)
}

func TestNoticeEmailUsesNativeSenderAndSanitizesResult(t *testing.T) {
	record := NoticeRecord{Event: "alert", SubjectKey: "<fixture>", Metric: noticeWallet}
	called := 0
	sender := noticeTestEmail(func(_ context.Context, to, title, body string) error {
		called++
		require.Equal(t, "fixture@example.test", to)
		require.NotEmpty(t, title)
		require.Contains(t, body, "&lt;fixture&gt;")
		return errors.New("SMTP raw fixture secret")
	})
	require.Equal(t, noticeDeliveryResult{status: "uncertain", code: "result_unknown"},
		sendNoticeEmail(t.Context(), sender, "fixture@example.test", record))
	require.Equal(t, 1, called)
}

func TestNoticeWalletObservationsAndRulesDeduplicatePhysicalWallet(t *testing.T) {
	now := time.Now().UTC()
	a := &Account{ID: 1, Type: AccountTypeAPIKey, Credentials: map[string]any{"api_key": "fixture-a"}, GroupIDs: []int64{50}}
	b := &Account{ID: 2, Type: AccountTypeAPIKey, Credentials: map[string]any{"api_key": "fixture-b"}, GroupIDs: []int64{51}}
	registry := WalletRegistry{
		Members:  map[int64]WalletMember{1: {WalletID: "fixture", Identity: AccountWalletIdentity(a)}, 2: {WalletID: "fixture", Identity: AccountWalletIdentity(b)}},
		Profiles: map[string]ManagedWallet{"fixture": {ID: "fixture", Provider: "sub", RepresentativeID: a.ID}},
	}
	latest := []AccountWalletSnapshot{{AccountID: a.ID, Identity: AccountWalletIdentity(a),
		Value: AccountWallet{Status: "ready", Unit: "TEST", Remaining: "0.125", CheckedAt: &now}}}
	result := noticeWalletObservations([]*Account{a, b}, registry, latest, nil, now)
	require.Len(t, result, 1)
	obs := result[0]
	require.Equal(t, "wallet:fixture", obs.key)
	require.Equal(t, []int64{a.ID, b.ID}, obs.accountIDs)
	require.Equal(t, []int64{50, 51}, obs.groupIDs)
	require.Equal(t, "TEST", obs.unit)

	rules := []NoticeRule{
		{ID: 1, Scope: "group", Metric: noticeWallet, Unit: "ALT", Threshold: "1", ChannelIDs: []int64{19}},
		{ID: 2, Scope: "group", Metric: noticeWallet, Unit: "TEST", Threshold: "1", ChannelIDs: []int64{17}},
		{ID: 3, Scope: "account", Metric: noticeWallet, Unit: "TEST", Threshold: "0.125", ChannelIDs: []int64{18}},
	}
	channels := map[int64]noticeChannelRoute{
		17: {channel: NoticeChannel{ID: 17, Kind: "email"}, destination: "fixture@example.test"},
		18: {channel: NoticeChannel{ID: 18, Kind: "primary_email"}, destination: "fixture@example.test"},
		19: {channel: NoticeChannel{ID: 19, Kind: "bark"}},
	}
	for range 2 {
		routes := noticeObservationRoutes(obs, rules, channels)
		require.Len(t, routes, 1)
		require.EqualValues(t, 3, routes[17].rule.ID)
		require.True(t, obs.breached(routes[17].rule))
		rules[1], rules[2] = rules[2], rules[1]
	}

	// A changed member invalidates the shared wallet, and matching hosts
	// without a confirmed binding never create a shared subject.
	b.Credentials["api_key"] = "rotated-fixture"
	result = noticeWalletObservations([]*Account{a, b}, registry, latest, nil, now)
	require.Len(t, result, 1)
	require.Empty(t, result[0].value)
	require.Empty(t, result[0].unit)
	latest = append(latest, AccountWalletSnapshot{AccountID: b.ID, Identity: AccountWalletIdentity(b), Value: latest[0].Value})
	result = noticeWalletObservations([]*Account{a, b}, WalletRegistry{}, latest, nil, now)
	require.Len(t, result, 2)
	require.NotEqual(t, result[0].key, result[1].key)
}

func TestNoticeEpisodeStateRequiresNewReadingsAndCoolsExplicitFailures(t *testing.T) {
	now := time.Now().UTC()
	rule := NoticeRule{ID: 1, Metric: noticeWallet, Unit: "TEST", Threshold: "5", NotifyRecovery: true, NotifyFailure: true, Cooldown: 10}
	route := noticeRoute{rule: rule, failureRule: rule, channel: NoticeChannel{ID: 2},
		observation: noticeObservation{metric: noticeWallet, fingerprint: "fixture", failedAt: now}}
	state, event, changed := advanceNoticeEpisode(noticeEpisode{}, route, now)
	require.True(t, changed)
	require.Equal(t, "failure", event)
	episode := state.episode
	route.observation.failedAt = now.Add(time.Minute)
	state, event, _ = advanceNoticeEpisode(state, route, now.Add(time.Minute))
	require.Empty(t, event)
	route.observation.failedAt = now.Add(11 * time.Minute)
	state, event, _ = advanceNoticeEpisode(state, route, now.Add(11*time.Minute))
	require.Equal(t, "failure", event)
	require.Equal(t, episode, state.episode)

	route.observation.sampledAt = now.Add(12 * time.Minute)
	route.observation.value = "7"
	state, event, _ = advanceNoticeEpisode(state, route, route.observation.sampledAt)
	require.Empty(t, event)
	require.Equal(t, 1, state.healthy)
	state, event, changed = advanceNoticeEpisode(state, route, route.observation.sampledAt)
	require.False(t, changed)
	require.Empty(t, event)
	route.observation.sampledAt = now.Add(13 * time.Minute)
	state, event, _ = advanceNoticeEpisode(state, route, route.observation.sampledAt)
	require.Equal(t, "recovery", event)
	require.False(t, state.active)

	route.observation.sampledAt = now.Add(14 * time.Minute)
	route.observation.value = "5"
	state, event, _ = advanceNoticeEpisode(state, route, route.observation.sampledAt)
	require.Equal(t, "alert", event)
	require.NotEqual(t, episode, state.episode)
}

func TestNoticeQuotaSampleDoesNotInferZeroAtReset(t *testing.T) {
	now := time.Now().UTC()
	a := &Account{Platform: PlatformOpenAI, Type: AccountTypeOAuth, Extra: map[string]any{
		"codex_usage_updated_at": now.Format(time.RFC3339Nano), "codex_7d_used_percent": 91.25,
		"codex_7d_reset_at": now.Add(time.Hour).Format(time.RFC3339),
	}}
	value, at := noticeQuotaSample(a, noticeQuota7d, now)
	require.Equal(t, "91.250000", value)
	require.True(t, at.Equal(now))
	a.Extra["codex_7d_reset_at"] = now.Add(-time.Second).Format(time.RFC3339)
	value, at = noticeQuotaSample(a, noticeQuota7d, now)
	require.Empty(t, value)
	require.True(t, at.IsZero())
	delete(a.Extra, "codex_7d_used_percent")
	a.Extra["codex_7d_reset_at"] = now.Add(time.Hour).Format(time.RFC3339)
	value, _ = noticeQuotaSample(a, noticeQuota7d, now)
	require.Empty(t, value)
}

func TestNoticeEpisodeSamplePrecision(t *testing.T) {
	base := time.Unix(1700000000, 0).UTC()
	for _, metric := range []string{noticeWallet, noticeQuota5h, noticeQuota7d} {
		t.Run(metric, func(t *testing.T) {
			rule := NoticeRule{ID: 1, Threshold: "5", Metric: metric, Cooldown: 5, NotifyRecovery: true}
			healthy := "4"
			if metric == noticeWallet {
				healthy = "6"
			}
			route := noticeRoute{rule: rule, failureRule: rule, observation: noticeObservation{
				metric: metric, value: healthy, failedAt: base, sampledAt: base.Add(100 * time.Nanosecond),
			}}
			state, event, _ := advanceNoticeEpisode(noticeEpisode{}, route, base.Add(time.Microsecond))
			require.Equal(t, "failure", event)
			route.observation.failedAt = base.Add(5 * time.Minute)
			state, event, _ = advanceNoticeEpisode(state, route, route.observation.failedAt)
			require.Empty(t, event)
			route.observation.failedAt = route.observation.failedAt.Add(time.Microsecond)
			state, event, _ = advanceNoticeEpisode(state, route, route.observation.failedAt)
			require.Equal(t, "failure", event)
			first := base.Add(6 * time.Minute)
			for _, offset := range []time.Duration{100 * time.Nanosecond, 100 * time.Nanosecond, 800 * time.Nanosecond} {
				route.observation.sampledAt = first.Add(offset)
				state, event, _ = advanceNoticeEpisode(state, route, first.Add(time.Second))
				require.Empty(t, event)
				require.Equal(t, 1, state.healthy)
				require.True(t, state.sampleAt.Equal(first))
			}
			route.observation.sampledAt = first.Add(time.Microsecond)
			state, event, _ = advanceNoticeEpisode(state, route, first.Add(time.Second))
			require.Equal(t, "recovery", event)
			require.False(t, state.active)
		})
	}
	require.False(t, noticeFresh(base.Add(time.Nanosecond), base))
	require.True(t, noticeFresh(base, base.Add(noticeSampleAge)))
	require.False(t, noticeFresh(base, base.Add(noticeSampleAge+time.Nanosecond)))
}
