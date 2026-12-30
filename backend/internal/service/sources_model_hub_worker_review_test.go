//go:build unit

package service

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestModelHubWorkerBindThenQuery(t *testing.T) {
	m, f := newHubWorkerFixture(hubWorkerInvoice, hubWorkerVideo)
	f.current.State, f.current.UpstreamID = "review", ""
	id := f.current.ID
	const why = "operator matched the original request"
	require.NoError(t, m.Review(t.Context(), id, "bind", "job", why, 7))
	require.Equal(t, "review", f.current.State)
	require.Equal(t, "job", f.current.UpstreamID)
	require.Equal(t, "1", f.current.Cost)
	require.Zero(t, f.finishes)
	require.Len(t, f.audits, 1)
	require.Regexp(t, `^admin:bind:7:[a-f0-9]{64}$`, f.audits[0])
	require.NotContains(t, f.audits[0], why)
	require.ErrorIs(t, m.Review(t.Context(), id, "bind", "other", why, 7), ErrHubConflict)
	require.ErrorIs(t, m.Review(t.Context(), id, "release", "", why, 7), ErrHubConflict)
	require.Equal(t, []string{hubWorkerInvoiceRead}, f.reads)
	require.NoError(t, m.Review(t.Context(), id, "query", "", why, 8))
	require.Equal(t, "settled", f.current.State)
	require.Len(t, f.audits, 2)
	require.Regexp(t, `^admin:query:8:[a-f0-9]{64}$`, f.audits[1])
	require.ErrorIs(t, m.Review(t.Context(), id, "query", "", why, 8), ErrHubConflict)
	require.Equal(t, []string{hubWorkerInvoiceRead, hubWorkerJobRead}, f.reads)
	require.Equal(t, 1, f.finishes)
}

func TestModelHubWorkerRejectUnverifiedBind(t *testing.T) {
	for _, change := range []string{"account", "model", "identifier", "capability", "byok"} {
		t.Run(change, func(t *testing.T) {
			m, f := newHubWorkerFixture(hubWorkerInvoice)
			f.current.State, f.current.UpstreamID = "review", ""
			switch change {
			case "account":
				f.current.AccountRef = "rotated"
			case "model":
				f.current.Model = "different"
			case "identifier":
				f.responses[0] = strings.Replace(hubWorkerInvoice, "job", "other", 1)
			case "capability":
				f.responses[0] = strings.Replace(hubWorkerInvoice, "video", "image", 1)
			case "byok":
				f.responses[0] = strings.Replace(hubWorkerInvoice, "false", "true", 1)
			}
			require.ErrorIs(t, m.Review(t.Context(), f.current.ID, "bind", "job", "checked", 1), ErrHubConflict)
			require.Empty(t, f.current.UpstreamID)
			require.Zero(t, f.finishes)
			if change == "account" {
				require.Empty(t, f.reads)
			}
		})
	}
}

func TestModelHubWorkerManualRelease(t *testing.T) {
	m, f := newHubWorkerFixture()
	f.current.State, f.current.UpstreamID, f.current.Reason = "review", "", "send_unknown"
	id := f.current.ID
	for _, tc := range []struct {
		action, upstreamID, reason string
		admin                      int64
	}{
		{"release", "", " ", 1}, {"release", "", "verified", 0}, {"release", "job", "verified", 1},
		{"release", "", strings.Repeat("x", 501), 1}, {"bind", "bad&id", "checked", 1},
		{"query", "", "checked", 1}, {"replay", "", "checked", 1},
	} {
		require.ErrorIs(t, m.Review(t.Context(), id, tc.action, tc.upstreamID, tc.reason, tc.admin), ErrHubConflict)
	}
	require.NoError(t, m.Review(t.Context(), id, "release", "", "verified", 1))
	require.Equal(t, "released", f.current.State)
	require.Equal(t, 1, f.finishes)
	require.Empty(t, f.reads)
	require.Len(t, f.audits, 1)
	require.Regexp(t, `^admin:release:1:[a-f0-9]{64}$`, f.audits[0])

	for _, tc := range []struct {
		name, reason string
		responses    []string
	}{
		{"known conflict", "cost_conflict", nil},
		{"active", "", []string{`{"id":"job","status":"running"}`}},
		{"unknown", "", nil},
		{"charged", "", []string{hubWorkerFailed, hubWorkerInvoice}},
		{"verified free", "", []string{hubWorkerFailed, strings.Replace(hubWorkerInvoice, `"total_cost":1`, `"total_cost":0`, 1)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, f := newHubWorkerFixture(tc.responses...)
			f.current.State, f.current.Reason = "review", tc.reason
			err := m.Review(t.Context(), f.current.ID, "release", "", "verified", 1)
			if tc.name == "verified free" {
				require.NoError(t, err)
				require.Equal(t, "released", f.current.State)
			} else {
				require.ErrorIs(t, err, ErrHubConflict)
				require.Equal(t, "review", f.current.State)
				require.Zero(t, f.finishes)
				if tc.name == "charged" {
					require.Equal(t, "1", f.current.Cost)
					require.Equal(t, "cost_conflict", f.current.Reason)
				}
			}
		})
	}
}

func TestModelHubWorkerUnknownStaysFrozen(t *testing.T) {
	m, f := newHubWorkerFixture()
	m.scanHub(t.Context())
	require.Equal(t, "running", f.current.State)
	f.current.CreatedAt = time.Now().Add(-25 * time.Hour)
	m.scanHub(t.Context())
	require.Equal(t, "review", f.current.State)
	m.scanHub(t.Context())
	require.Equal(t, []string{hubWorkerJobRead, hubWorkerJobRead}, f.reads)
	require.Zero(t, f.finishes)
}

func TestModelHubWorkerConflictingFeeBlocksRelease(t *testing.T) {
	m, f := newHubWorkerFixture(`{"id":"job","status":"failed","usage":{"cost":0}}`, hubWorkerInvoice)
	f.current.State = "review"
	require.ErrorIs(t, m.Review(t.Context(), f.current.ID, "release", "", "checked", 1), ErrHubConflict)
	require.Equal(t, "cost_conflict", f.current.Reason)
	require.Equal(t, "review", f.current.State)
	require.ErrorIs(t, m.Review(t.Context(), f.current.ID, "release", "", "checked", 1), ErrHubConflict)
	require.Equal(t, []string{hubWorkerJobRead, hubWorkerInvoiceRead}, f.reads)
	require.Zero(t, f.finishes)
}
