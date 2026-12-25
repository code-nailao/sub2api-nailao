//go:build integration

package handler

import (
	"bytes"
	"compress/gzip"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/sourcesteams"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestProtectedReadBudgetPostgres(t *testing.T) {
	for _, mode := range []string{"empty", "complete", "exact", "over", "gzip-over", "gzip-corrupt", "slow", "slow-gzip-header", "slow-gzip-body", "redirect"} {
		t.Run(mode, func(t *testing.T) {
			db, restart := restartableTeamDatabase(t)
			f := fundsForTrial(t, trialWithDatabase(t, db))
			key := personalKey(t, db, f.owner)
			plan := f.plan(t, false)
			ctx, done, err := spendKeys(db).BeginPersonalSpend(t.Context(), f.owner, key)
			require.NoError(t, err)
			defer done()
			marker := service.PersonalSpendID(ctx, f.owner)
			payload := `{"error":{"message":"throttled"}}`
			switch mode {
			case "empty":
				payload = ""
			case "exact", "over", "gzip-over":
				n := 1 << 20
				if mode != "exact" {
					n++
				}
				payload = strings.Replace(payload, "throttled", strings.Repeat("x", n-len(payload)+len("throttled")), 1)
			}
			zipped := strings.Contains(mode, "gzip")
			var sends atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw, e := io.ReadAll(r.Body)
				if e != nil || string(raw) != "fixture" {
					t.Error("request mismatch")
				}
				if sends.Add(1) > 1 {
					w.WriteHeader(200)
					_, _ = io.WriteString(w, "ok")
					return
				}
				if mode == "redirect" {
					http.Redirect(w, r, "/next", 307)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				if zipped {
					w.Header().Set("Content-Encoding", "gzip")
				}
				w.WriteHeader(429)
				w.(http.Flusher).Flush()
				if mode == "slow" || mode == "slow-gzip-header" {
					time.Sleep(3700 * time.Millisecond)
				}
				if zipped {
					var b bytes.Buffer
					gz := gzip.NewWriter(&b)
					_, _ = io.WriteString(gz, payload)
					_ = gz.Close()
					buf := b.Bytes()
					if mode == "gzip-corrupt" {
						buf[len(buf)-6] ^= 1
					}
					if mode == "slow-gzip-body" {
						_, _ = w.Write(buf[:12])
						w.(http.Flusher).Flush()
						time.Sleep(3700 * time.Millisecond)
						buf = buf[12:]
					}
					_, _ = w.Write(buf)
				} else {
					_, _ = io.WriteString(w, payload)
				}
			}))
			defer server.Close()
			up := repository.NewHTTPUpstream(f.cfg)
			send := func() (*http.Response, error) {
				req, e := http.NewRequestWithContext(ctx, "POST", server.URL, strings.NewReader("fixture"))
				require.NoError(t, e)
				if zipped {
					req.Header.Set("Accept-Encoding", "gzip")
				}
				return up.Do(req, "", f.owner, 1)
			}
			start := time.Now()
			response, e := send()
			elapsed := time.Since(start)
			require.NoError(t, e)
			require.NotNil(t, response)
			body, readErr := io.ReadAll(response.Body)
			_ = response.Body.Close()
			if mode != "redirect" && !strings.HasPrefix(mode, "slow") {
				assert.True(t, string(body) == payload, "response was not preserved exactly")
			}
			if mode == "redirect" {
				require.Equal(t, 307, response.StatusCode)
			} else {
				require.Equal(t, 429, response.StatusCode)
			}
			allowed := mode == "complete" || mode == "exact"
			second, err2 := send()
			if second != nil {
				_ = second.Body.Close()
			}
			var states string
			require.NoError(t, db.QueryRow("select string_agg(outcome,',' order by seq) from sources_personal_dispatches where request_id=$1", marker).Scan(&states))
			t.Logf("mode=%s duration=%s first=%d payload=%d retained=%d readError=%v calls=%d states=%s secondBlocked=%v", mode, elapsed.Round(time.Millisecond), response.StatusCode, len(payload), len(body), readErr != nil, sends.Load(), states, err2 != nil)
			if allowed {
				assert.NoError(t, err2)
				assert.EqualValues(t, 2, sends.Load())
				assert.Equal(t, "rejected,received", states)
				return
			}
			if strings.HasPrefix(mode, "slow") {
				assert.Less(t, elapsed, 3450*time.Millisecond, "evidence acquisition exceeded 3s + tolerance")
			}
			assert.ErrorIs(t, err2, service.ErrPersonalDispatchBlocked)
			assert.EqualValues(t, 1, sends.Load())
			assert.Equal(t, "unknown", states)
			done()
			if mode == "empty" || mode == "over" || mode == "slow" {
				f.db = restart()
				f.h.DB = f.db
				f = fundsForTrial(t, f.teamTrial)
				require.True(t, recoverPersonal(t, f.db, f.owner))
				require.Equal(t, 10., f.money(t, f.owner))
				require.Equal(t, 1, spendCount(t, f.db, "select count(*) from sources_personal_spends where request_id=$1 and phase='unknown' and dispatch_seq=1", marker))
				require.Equal(t, 1, spendCount(t, f.db, "select count(*) from sources_personal_dispatches where request_id=$1 and outcome='unknown' and billing_request_id is null", marker))
				require.Zero(t, spendCount(t, f.db, "select count(*) from usage_billing_dedup"))
				f.want(t, f.owner, "deposit", 0, f.amount(1), 409)
				_, err = f.pay.ExecuteRefund(t.Context(), plan)
				require.ErrorIs(t, err, sourcesteams.ErrBusy)
				t.Log("restart: 1 unknown, 0 dedup, transfer 409 and synthetic refund refused")
			}
		})
	}
}
