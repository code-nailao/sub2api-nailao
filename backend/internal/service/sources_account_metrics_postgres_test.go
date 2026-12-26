//go:build integration

package service

import (
	"context"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

func TestLoadAccountQualityMetricsPostgres(t *testing.T) {
	// Reuse the service suite's disposable, private Unix-socket-only cluster.
	// No application DSN, preexisting tables, timing samples or probe history.
	db := imageBufferPostgres(t)
	for _, name := range []string{
		"001_init.sql", "003_subscription.sql", "010_add_usage_logs_aggregated_indexes.sql",
		"027_usage_billing_consistency.sql", "029_usage_log_image_fields.sql", "033_ops_monitoring_vnext.sql",
		"036_ops_error_logs_add_is_count_tokens.sql", "060_add_usage_log_openai_ws_mode.sql",
		"061_add_usage_log_request_type.sql", "079_ops_error_logs_add_endpoint_fields.sql", "081_create_channels.sql",
		"087_usage_log_billing_mode.sql", "089_usage_log_image_output_tokens.sql", "170_add_grok_video_pricing_controls.sql",
		"172_video_per_second_billing_metadata.sql", "188_allow_live_usage_request_type.sql", "249_group_service_tiers.sql",
		"306_sources_account_probes.sql", "310_sources_account_quality_visibility.sql",
	} {
		migration, err := migrations.FS.ReadFile(name)
		require.NoError(t, err)
		_, err = db.ExecContext(t.Context(), string(migration))
		require.NoError(t, err, name)
	}
	_, err := db.ExecContext(t.Context(), `
		INSERT INTO users(email, password_hash) VALUES ('fixture', '');
		INSERT INTO api_keys(user_id, key, name) VALUES (1, 'a', 'fixture'), (1, 'b', 'fixture');
		INSERT INTO accounts(name, platform, type) SELECT 'fixture', 'fixture', 'fixture' FROM generate_series(1, 25)`)
	require.NoError(t, err)
	now := time.Date(2026, 1, 2, 0, 2, 0, 0, time.FixedZone("fixture", 8*3600))
	insert := func(t *testing.T, stmt string) {
		t.Helper()
		_, err := db.ExecContext(t.Context(), stmt, now)
		require.NoError(t, err)
	}
	load := func(t *testing.T, ids ...int64) map[int64]AccountQualityMetrics {
		t.Helper()
		got, err := LoadAccountQualityMetrics(t.Context(), db, ids, now)
		require.NoError(t, err)
		return got
	}
	loadWindow := func(t *testing.T, hours int, ids ...int64) map[int64]AccountQualityMetrics {
		t.Helper()
		got, err := queryAccountQualityMetricsWindow(t.Context(), db, ids, now, accountQualityUsageLimit, accountQualityOpsLimit, hours)
		require.NoError(t, err)
		return got
	}

	t.Run("rolling windows, token weighting, zero tail and empty accounts", func(t *testing.T) {
		insert(t, `INSERT INTO usage_logs
			(user_id, api_key_id, account_id, model, request_id, actual_cost, created_at,
			 request_type, stream, first_token_ms, duration_ms, output_tokens, input_tokens, cache_creation_tokens, cache_read_tokens)
			SELECT 1, 1, account, 'fixture', ref, 1, $1::timestamptz - age::interval, kind, streaming, ttft, elapsed, tokens, input, writes, hits
			FROM (VALUES
			  (1, 'start', '24 hours', 2, true, 9000, 10000, 64, 10, 20, 70),
			  (1, 'short', '5 minutes', 3, true, 0, 2000, 20, 900, 0, 0),
			  (1, 'zero-tail', '1 minute', 0, true, 5000, 5000, 64, 0, 0, 0),
			  (1, 'expired', '24 hours 1 microsecond', 2, true, 1, 2, 1, 1, 0, 0),
			  (1, 'end', '0 seconds', 2, true, 1, 2, 1, 1, 0, 0),
			  (2, 'sync', '5 minutes 1 microsecond', 1, false, NULL, 500, 10, 10, 0, 0),
			  (10, 'off-page', '1 minute', 2, true, 1, 2, 1, 1, 0, 0)
			) v(account, ref, age, kind, streaming, ttft, elapsed, tokens, input, writes, hits)`)
		insert(t, `INSERT INTO ops_error_logs
			(account_id, request_id, created_at, error_owner, error_phase, error_type, status_code, upstream_status_code)
			SELECT account, ref, $1::timestamptz - age::interval, 'provider', phase, etype, status, upstream
			FROM (VALUES
			  (1, 'rate', '24 hours', 'upstream', 'rate_limit_error', 429, 429),
			  (1, 'timeout', '5 minutes', 'network', 'api_error', 504, NULL),
			  (1, 'expired', '24 hours 1 microsecond', 'upstream', 'api_error', 502, 503),
			  (1, 'end', '0 seconds', 'upstream', 'api_error', 502, 503),
			  (1, 'future', '-1 minute', 'upstream', 'api_error', 502, 503),
			  (3, 'auth', '1 minute', 'account_auth', 'authentication_error', 503, 0),
			  (10, 'off-page', '1 minute', 'upstream', 'api_error', 502, 503)
			) v(account, ref, age, phase, etype, status, upstream)`)
		got := load(t, 3, 2, 1, 4, 1, 0, -1)
		require.Equal(t, map[int64]AccountQualityMetrics{
			1: {Requests: 5, Errors: 2, ErrorRate: new(40.0), Requests5m: 3, Errors5m: 1, ErrorRate5m: new(100.0 / 3),
				AvgTPS: new(148.0 / 17), TPSSamples: 3, CacheRate: new(7.0), CacheSamples: 2,
				StreamSamples: 2, Bursts: 2, BurstRate: new(100.0)},
			2: {Requests: 1, ErrorRate: new(0.0), CacheRate: new(0.0), CacheSamples: 1},
			3: {Requests: 1, Errors: 1, ErrorRate: new(100.0), Requests5m: 1, Errors5m: 1, ErrorRate5m: new(100.0)},
			4: {},
		}, got)
		require.Equal(t, got, loadWindow(t, 24, 1, 2, 3, 4))
	})

	t.Run("shorter windows limit raw reads but keep the five-minute cutoff", func(t *testing.T) {
		insert(t, `INSERT INTO usage_logs
			(user_id, api_key_id, account_id, model, actual_cost, created_at, request_type,
			 first_token_ms, duration_ms, output_tokens, input_tokens, cache_read_tokens)
			SELECT 1, 1, 20, 'fixture', 1, $1::timestamptz - age::interval, 2, ttft, elapsed, tokens, 100, hits
			FROM (VALUES
			  ('24 hours', 5000, 5500, 110, 100),
			  ('12 hours', 5000, 5500, 110, 100),
			  ('6 hours', 5000, 5500, 110, 100),
			  ('3 hours', 5000, 5500, 110, 100),
			  ('1 hour 1 microsecond', 0, 1000, 64, 0),
			  ('1 hour', 5000, 5500, 110, 100),
			  ('5 minutes', 0, 1000, 100, 0),
			  ('0 seconds', 0, 1000, 100, 0)
			) v(age, ttft, elapsed, tokens, hits)`)
		insert(t, `INSERT INTO ops_error_logs
			(account_id, created_at, error_owner, error_phase, error_type, status_code)
			SELECT 20, $1::timestamptz - age::interval, 'provider', 'upstream', 'upstream_error', 502
			FROM (VALUES ('1 hour 1 microsecond'), ('1 hour'), ('5 minutes 1 microsecond'), ('5 minutes'), ('0 seconds')) v(age)`)

		short := loadWindow(t, 1, 20)
		require.Equal(t, AccountQualityMetrics{Requests: 5, Errors: 3, ErrorRate: new(60.0),
			Requests5m: 2, Errors5m: 1, ErrorRate5m: new(50.0), AvgTPS: new(210000.0 / 6500),
			TPSSamples: 2, CacheSamples: 2, CacheRate: new(100.0 / 3), StreamSamples: 2, Bursts: 1, BurstRate: new(50.0)}, short[20])
		for _, want := range []struct {
			hours    int
			requests int64
		}{{3, 8}, {6, 9}, {12, 10}, {24, 11}} {
			m := loadWindow(t, want.hours, 20)[20]
			require.Equal(t, want.requests, m.Requests)
			require.EqualValues(t, 4, m.Errors)
			require.EqualValues(t, 2, m.Requests5m)
			require.EqualValues(t, 1, m.Errors5m)
			require.Equal(t, new(50.0), m.ErrorRate5m)
		}

		got, err := queryAccountQualityMetricsWindow(t.Context(), db, []int64{20}, now, 2, 3, 1)
		require.NoError(t, err)
		require.Equal(t, short, got)
		got, err = queryAccountQualityMetricsWindow(t.Context(), db, []int64{20}, now, 2, 3, 24)
		require.NoError(t, err)
		require.Empty(t, got)
	})

	t.Run("deduplication and attribution use selected-window rows", func(t *testing.T) {
		insert(t, `INSERT INTO usage_logs
			(user_id, api_key_id, account_id, model, actual_cost, request_id, created_at, request_type)
			SELECT 1, 1, account, 'fixture', 1, 'client:window-' || ref, $1::timestamptz - age::interval, kind
			FROM (VALUES
			  (21, 'repeat', '1 hour 1 microsecond', 1), (21, 'recovered', '2 minutes', 1),
			  (22, 'denied', '1 hour 1 microsecond', 4), (23, 'partial', '2 minutes', 1)
			) v(account, ref, age, kind)`)
		insert(t, `INSERT INTO ops_error_logs
			(account_id, api_key_id, client_request_id, created_at, error_owner, error_phase, error_type, status_code)
			SELECT account, 1, 'window-' || ref, $1::timestamptz - age::interval, 'provider', 'upstream', 'upstream_error', status
			FROM (VALUES
			  (21, 'repeat', '1 hour 1 microsecond', 502), (21, 'repeat', '5 minutes', 504), (21, 'repeat', '0 seconds', 200),
			  (21, 'recovered', '1 hour 1 microsecond', 502), (21, 'recovered', '1 minute', 200),
			  (22, 'denied', '2 minutes', 502), (23, 'partial', '1 hour 1 microsecond', 502)
			) v(account, ref, age, status)`)
		shared := AccountQualityMetrics{Requests: 2, Errors: 1, ErrorRate: new(50.0),
			Requests5m: 2, Errors5m: 1, ErrorRate5m: new(50.0)}
		require.Equal(t, map[int64]AccountQualityMetrics{
			21: shared,
			22: {Requests: 1, Errors: 1, ErrorRate: new(100.0), Requests5m: 1, Errors5m: 1, ErrorRate5m: new(100.0)},
			23: {Requests: 1, ErrorRate: new(0.0), Requests5m: 1, ErrorRate5m: new(0.0)},
		}, loadWindow(t, 1, 21, 22, 23))
		require.Equal(t, map[int64]AccountQualityMetrics{
			21: shared,
			22: {},
			23: {Requests: 1, Errors: 1, ErrorRate: new(100.0)},
		}, load(t, 21, 22, 23))
	})

	t.Run("only measured text streams and valid prompts", func(t *testing.T) {
		insert(t, `INSERT INTO usage_logs
			(user_id, api_key_id, account_id, model, actual_cost, created_at, request_type, stream, openai_ws_mode,
			 first_token_ms, duration_ms, output_tokens, image_count, image_size, image_output_tokens, video_count, billing_mode, input_tokens, cache_read_tokens)
			SELECT 1, 1, 5, 'fixture', 1, $1::timestamptz - interval '1 hour',
			       kind, true, ws, ttft, elapsed, tokens, images, CASE WHEN images > 0 THEN '1K' END,
			       image_tokens, videos, mode, input, hits
			FROM (VALUES
			  (0, true, 5000, 5500, 63, NULL, 0, 0, NULL, 2147483647, 2147483647),
			  (2, false, NULL, 5500, 64, 0, 0, 0, NULL, -1, 2),
			  (2, false, 5000, NULL, 64, 0, 0, 0, NULL, 2, -1),
			  (2, false, -1, 5500, 64, 0, 0, 0, NULL, 0, 0),
			  (2, false, 5000, 4999, 64, 0, 0, 0, NULL, 0, 0),
			  (2, false, 0, 0, 64, 0, 0, 0, NULL, 0, 0),
			  (2, false, 5000, 5500, 0, 0, 0, 0, NULL, 0, 0),
			  (1, false, 5000, 5500, 64, 0, 0, 0, NULL, 0, 0),
			  (5, false, 5000, 5500, 64, 0, 0, 0, NULL, 0, 0),
			  (2, false, 5000, 5500, 64, 0, 1, 0, NULL, 0, 0),
			  (2, false, 5000, 5500, 64, 1, 0, 0, 'image', 0, 0),
			  (2, false, 5000, 5500, 64, 0, 0, 1, 'token', 0, 0),
			  (2, false, 5000, 5500, 64, 0, 0, 0, 'video', 0, 0)
			) v(kind, ws, ttft, elapsed, tokens, images, image_tokens, videos, mode, input, hits)`)
		m := load(t, 5)[5]
		require.Equal(t, AccountQualityMetrics{Requests: 13, ErrorRate: new(0.0), AvgTPS: new(255000.0 / 21499),
			TPSSamples: 4, CacheSamples: 1, CacheRate: new(50.0)}, m)
	})

	t.Run("TPS includes waiting and uses the same streams in both sums", func(t *testing.T) {
		insert(t, `INSERT INTO usage_logs
			(user_id, api_key_id, account_id, model, request_id, actual_cost, created_at, request_type,
			 first_token_ms, duration_ms, output_tokens, billing_mode)
			SELECT 1, 1, 13, 'fixture', ref, cost, $1::timestamptz - interval '1 hour', kind, ttft, duration, tokens, mode
			FROM (VALUES
			  ('local:tail',1,2,8999,9000,90,NULL),
			  ('local:missing',1,3,NULL,1000,110,NULL),
			  ('local:zero',1,2,0,0,500,NULL),
			  ('local:negative',1,2,NULL,-1,500,NULL),
			  ('local:no-duration',1,2,1,NULL,500,NULL),
			  ('local:sync',1,1,NULL,1000,500,NULL),
			  ('local:image',1,2,1,1000,500,'image'),
			  ('local:video',1,2,1,1000,500,'video'),
			  ('local:tps-failed',1,2,1,1000,500,NULL),
			  ('local:denied',1,4,1,1000,500,NULL),
			  ('local:unpaid',0,2,1,1000,500,NULL),
			  ('local:empty',1,2,1,1000,0,NULL)
			) v(ref,cost,kind,ttft,duration,tokens,mode)`)
		insert(t, `INSERT INTO ops_error_logs
			(account_id,api_key_id,request_id,created_at,error_phase,error_type,status_code)
			VALUES (13,1,'tps-failed',$1::timestamptz - interval '1 minute','upstream','api_error',502)`)
		got := load(t, 13)[13]
		require.EqualValues(t, 2, got.TPSSamples)
		require.Equal(t, new(20.0), got.AvgTPS)
		require.EqualValues(t, 1, got.StreamSamples)
		require.EqualValues(t, 1, got.Bursts)
		require.Equal(t, new(100.0), got.BurstRate)
	})

	t.Run("buffering thresholds are inclusive and overflow safe", func(t *testing.T) {
		insert(t, `INSERT INTO usage_logs
			(user_id, api_key_id, account_id, model, actual_cost, created_at, stream, first_token_ms, duration_ms, output_tokens)
			SELECT 1, 1, 6, 'fixture', 1, $1::timestamptz - interval '1 minute', true, ttft, elapsed, 64
			FROM (VALUES (5000, 5500), (4999, 5000), (8999, 9999), (10000, 11001),
			             (2147483646, 2147483647), (0, 1000), (9000, 10000)) v(ttft, elapsed)`)
		m := load(t, 6)[6]
		require.EqualValues(t, 7, m.StreamSamples)
		require.EqualValues(t, 7, m.TPSSamples)
		require.EqualValues(t, 3, m.Bursts)
		require.Equal(t, new(300.0/7), m.BurstRate)
		require.Nil(t, m.CacheRate)
	})

	t.Run("no account attribution for denials, client errors or recovered attempts", func(t *testing.T) {
		insert(t, `INSERT INTO usage_logs
			(user_id, api_key_id, account_id, model, actual_cost, created_at, request_type, billing_snapshot, input_tokens)
			SELECT 1, 1, 7, 'fixture', cost, $1::timestamptz - interval '1 minute', kind, snapshot::jsonb, 9
			FROM (VALUES (0, 2, NULL), (1, 4, NULL), (1, 1, '{"charge_kind":"content_rejection"}'),
			             (1, 2, '{"charge_kind":"upstream_rejection"}')) v(cost, kind, snapshot)`)
		insert(t, `INSERT INTO ops_error_logs
			(account_id, created_at, error_owner, error_phase, error_source, status_code, upstream_status_code, error_type,
			 is_count_tokens, is_business_limited, request_type, error_message, upstream_error_message)
			SELECT 7, $1::timestamptz - interval '1 minute', owner, phase, source, status, upstream, etype,
			       counting, limited, kind, msg, detail
			FROM (VALUES
			  ('provider','upstream',NULL,200,503,'upstream_error',false,false,NULL,NULL,NULL),
			  ('provider','account_auth','gateway',200,0,'authentication_error',false,false,NULL,NULL,NULL),
			  ('provider','upstream',NULL,503,503,'api_error',true,false,NULL,NULL,NULL),
			  ('provider','upstream',NULL,429,429,'rate_limit_error',false,true,NULL,NULL,NULL),
			  ('provider','upstream',NULL,403,403,'cyber_policy',false,false,NULL,NULL,NULL),
			  ('provider','upstream',NULL,503,503,'api_error',false,false,4,NULL,NULL),
			  ('provider','upstream',NULL,403,403,'permission_error',false,false,NULL,NULL,'CONTENT_POLICY_VIOLATION'),
			  ('provider','upstream',NULL,502,403,'api_error',false,false,NULL,'rejected by the safety system',NULL),
			  ('provider','upstream',NULL,499,502,'api_error',false,false,NULL,NULL,NULL),
			  ('provider','upstream','downstream_http',502,502,'api_error',false,false,NULL,NULL,NULL),
			  ('provider','network',NULL,502,NULL,'api_error',false,false,NULL,'context canceled',NULL),
			  ('client','upstream',NULL,502,502,'api_error',false,false,NULL,NULL,NULL),
			  ('platform','routing','gateway',503,NULL,'api_error',false,false,NULL,NULL,NULL),
			  ('provider','request','client_request',429,NULL,'rate_limit_error',false,false,NULL,NULL,NULL),
			  ('provider','upstream',NULL,400,NULL,'api_error',false,false,NULL,NULL,NULL),
			  ('provider','upstream',NULL,502,422,'upstream_error',false,false,NULL,NULL,NULL),
			  ('provider','upstream',NULL,502,503,'invalid_request_error',false,false,NULL,NULL,NULL),
			  ('provider','upstream',NULL,502,503,'api_error',false,false,NULL,'context_length_exceeded',NULL),
			  ('provider','upstream',NULL,502,503,'api_error',false,false,NULL,NULL,'invalid_prompt'),
			  ('provider','upstream',NULL,502,402,'upstream_error',false,false,NULL,NULL,NULL),
			  ('provider','upstream',NULL,502,503,'billing_error',false,false,NULL,NULL,NULL),
			  ('provider','upstream',NULL,429,429,'rate_limit_error',false,false,NULL,NULL,'insufficient_quota'),
			  ('provider','upstream',NULL,502,503,'api_error',false,false,NULL,'out of credits',NULL)
			) v(owner, phase, source, status, upstream, etype, counting, limited, kind, msg, detail)`)
		// A policy event may be in-band, or recorded only on non-billable usage.
		insert(t, `INSERT INTO usage_logs
			(user_id, api_key_id, account_id, model, request_id, actual_cost, request_type, created_at)
			SELECT 1, 1, 7, 'fixture', ref, cost, kind, $1::timestamptz - interval '1 minute'
			FROM (VALUES ('local:in-band',1,2),('local:blocked',0,4)) v(ref, cost, kind)`)
		insert(t, `INSERT INTO ops_error_logs
			(api_key_id, account_id, request_id, error_phase, error_type, status_code, created_at)
			SELECT 1, 7, ref, 'upstream', etype, status, $1::timestamptz - interval '1 minute'
			FROM (VALUES ('in-band','cyber_policy',200),('blocked','upstream_error',502)) v(ref, etype, status)`)
		require.Equal(t, map[int64]AccountQualityMetrics{7: {}}, load(t, 7))
	})

	t.Run("latest outcome wins without double counting billed partial streams", func(t *testing.T) {
		insert(t, `INSERT INTO usage_logs
			(user_id, api_key_id, account_id, model, request_id, actual_cost, created_at, stream,
			 first_token_ms, duration_ms, output_tokens, input_tokens, request_type)
			SELECT 1, key_id, 8, 'fixture', ref, 1, $1::timestamptz - interval '1 hour', true, 1000, 2000, 100, 100, kind
			FROM (VALUES (1,'client:dup',2), (1,'local:dup',2), (2,'client:dup',2),
			             (1,'client:recovered',2), (1,'local:ignored',2), (1,'local:failed',2),
			             (1,'client:blocked',4), (1,NULL,2), (1,NULL,2)) v(key_id, ref, kind)`)
		insert(t, `INSERT INTO ops_error_logs
			(account_id, api_key_id, created_at, request_id, client_request_id, error_owner, error_phase, error_type, status_code)
			SELECT account, 1, $1::timestamptz - age::interval, gateway, client, 'provider', 'upstream', 'upstream_error', status
			FROM (VALUES
			  (8, '1 hour', 'old', 'dup', 502), (8, '1 minute', 'new', 'dup', 504),
			  (8, '1 minute', 'failed', NULL, 502), (8, '1 minute', 'failed', '', 502),
			  (8, '1 minute', 'ignored', NULL, 499), (8, '1 minute', NULL, 'blocked', 502),
			  (8, '1 minute', 'a', 'recovered', 503), (8, '1 minute', 'a', 'recovered', 200),
			  (8, '1 minute', NULL, NULL, 502), (8, '1 minute', '', '', 502),
			  (9, '1 minute', 'new', 'dup', 502)
			) v(account, age, gateway, client, status)`)
		got := load(t, 8, 9)
		require.Equal(t, AccountQualityMetrics{Requests: 9, Errors: 4, ErrorRate: new(400.0 / 9),
			Requests5m: 4, Errors5m: 4, ErrorRate5m: new(100.0), AvgTPS: new(50.0), TPSSamples: 5,
			CacheSamples: 5, CacheRate: new(0.0), StreamSamples: 5, BurstRate: new(0.0)}, got[8])
		require.Equal(t, AccountQualityMetrics{Requests: 1, Errors: 1, ErrorRate: new(100.0),
			Requests5m: 1, Errors5m: 1, ErrorRate5m: new(100.0)}, got[9])
	})

	t.Run("an unbilled placeholder cannot hide an outage", func(t *testing.T) {
		insert(t, `INSERT INTO usage_logs (user_id, api_key_id, account_id, model, request_id, created_at)
			VALUES (1, 1, 4, 'fixture', 'local:outage', $1::timestamptz - interval '1 minute')`)
		insert(t, `INSERT INTO ops_error_logs
			(api_key_id, account_id, request_id, error_phase, error_type, status_code, upstream_error_message, created_at)
			VALUES (1, 4, 'outage', 'upstream', 'api_error', 502, 'load balancer unreachable', $1::timestamptz - interval '1 minute')`)
		require.Equal(t, AccountQualityMetrics{Requests: 1, Errors: 1, ErrorRate: new(100.0),
			Requests5m: 1, Errors5m: 1, ErrorRate5m: new(100.0)}, load(t, 4)[4])
	})

	t.Run("retain upstream authentication, timeout and capacity failures", func(t *testing.T) {
		insert(t, `INSERT INTO ops_error_logs
			(account_id, error_owner, error_phase, error_type, status_code, upstream_status_code, created_at)
			SELECT 11, 'provider', 'upstream', 'upstream_error', 502, upstream, $1::timestamptz - interval '1 hour'
			FROM (VALUES (401), (403), (408), (429), (529)) v(upstream)`)
		require.Equal(t, AccountQualityMetrics{Requests: 5, Errors: 5, ErrorRate: new(100.0)}, load(t, 11)[11])
	})

	t.Run("text input with an image result contributes to cache but not stream speed", func(t *testing.T) {
		insert(t, `INSERT INTO usage_logs
			(user_id, api_key_id, account_id, model, actual_cost, stream, first_token_ms, duration_ms, output_tokens,
			 input_tokens, cache_creation_tokens, cache_read_tokens, image_count, image_size, created_at)
			VALUES (1, 1, 12, 'fixture', 1, true, 5000, 5500, 64, 5, 5, 10, 1, '1K', $1::timestamptz - interval '1 hour')`)
		require.Equal(t, AccountQualityMetrics{Requests: 1, ErrorRate: new(0.0), CacheSamples: 1, CacheRate: new(50.0)}, load(t, 12)[12])
	})

	t.Run("budget checks raw rows without discarding other accounts", func(t *testing.T) {
		insert(t, `INSERT INTO usage_logs
			(user_id,api_key_id,account_id,model,created_at,request_type,actual_cost)
			SELECT 1,1,14,'fixture',$1::timestamptz - interval '1 hour',kind,1
			FROM (VALUES (2),(2),(4)) v(kind)`)
		insert(t, `INSERT INTO ops_error_logs
			(account_id,api_key_id,request_id,created_at,error_phase,error_type,status_code,is_count_tokens)
			SELECT 14,1,'repeat',$1::timestamptz - interval '1 minute','upstream','api_error',502,counting
			FROM (VALUES (true),(false),(false)) v(counting)`)
		got, err := queryAccountQualityMetrics(t.Context(), db, []int64{14, 15}, now, 3, 3)
		require.NoError(t, err)
		require.Equal(t, load(t, 14, 15), got)
		require.EqualValues(t, 3, got[14].Requests)
		// Duplicate, denied and otherwise ineligible rows still cost a read.
		for _, limits := range [][2]int{{2, 3}, {3, 2}} {
			got, err = queryAccountQualityMetrics(t.Context(), db, []int64{14, 15}, now, limits[0], limits[1])
			require.NoError(t, err)
			require.Equal(t, map[int64]AccountQualityMetrics{15: {}}, got)
		}
	})

	t.Run("batch keeps valid readings and probe summaries on a lock timeout", func(t *testing.T) {
		_, err := db.ExecContext(t.Context(), `
			UPDATE accounts SET platform='openai' WHERE id BETWEEN 16 AND 19;
			UPDATE accounts SET deleted_at=now() WHERE id=19;
			INSERT INTO usage_logs (user_id, api_key_id, account_id, model, actual_cost, created_at, request_type, duration_ms, output_tokens)
			VALUES (1,1,16,'fixture',1,now()-interval '1 hour',2,5000,100);
			INSERT INTO sources_account_probe_runs
			(account_id,request_key,source,status,bank_id,bank_name,bank_version,bank_revision,category,question,model)
			VALUES (17,'synthetic','manual','passed',1,'fixture','v1',1,'','{}','fixture')`)
		require.NoError(t, err)
		svc := &AccountQualityService{db: db}
		first, err := svc.Batch(t.Context(), []int64{16, 16, 18, 19, 20}, true)
		require.NoError(t, err)
		require.Len(t, first.Rows, 2)
		require.False(t, first.MetricsUnavailable)
		require.Equal(t, "ok", first.Rows[16].MetricsStatus)
		require.Equal(t, new(20.0), first.Rows[16].Metrics.AvgTPS)
		require.NotNil(t, first.Rows[18].Metrics)
		require.Nil(t, first.Rows[18].Metrics.AvgTPS)
		cold := &AccountQualityService{db: db}
		reading, err := cold.MetricsBatch(t.Context(), []int64{16})
		require.NoError(t, err)
		require.False(t, reading.MetricsUnavailable)
		require.Equal(t, first.Rows[16].Metrics.AccountQualityMetrics, reading.Rows[16].Metrics.AccountQualityMetrics)

		tx, err := db.BeginTx(t.Context(), nil)
		require.NoError(t, err)
		defer func() { _ = tx.Rollback() }()
		_, err = tx.ExecContext(t.Context(), "LOCK TABLE usage_logs IN ACCESS EXCLUSIVE MODE")
		require.NoError(t, err)
		probes, err := svc.Batch(t.Context(), []int64{17}, false)
		require.NoError(t, err)
		require.False(t, probes.MetricsUnavailable)
		require.Empty(t, probes.Rows[17].MetricsStatus)
		require.Nil(t, probes.Rows[17].Metrics)

		next, err := svc.Batch(t.Context(), []int64{17, 16}, true)
		require.NoError(t, err)
		require.True(t, next.MetricsUnavailable)
		require.Equal(t, first.Rows[16].Metrics, next.Rows[16].Metrics)
		require.Equal(t, first.Rows[16].Metrics.AsOf, next.AsOf)
		require.Nil(t, next.Rows[17].Metrics)
		require.Equal(t, "timeout", next.Rows[17].MetricsStatus)
		require.Equal(t, "passed", next.Rows[17].Recent[0].Status)

		// Both endpoints share the successful reading and the timeout cooldown.
		metrics, err := svc.MetricsBatch(t.Context(), []int64{16, 17})
		require.NoError(t, err)
		require.True(t, metrics.MetricsUnavailable)
		require.Equal(t, first.Rows[16].Metrics, metrics.Rows[16].Metrics)
		require.Equal(t, first.AsOf, metrics.AsOf)
		require.Equal(t, "timeout", metrics.Rows[17].MetricsStatus)
		require.Nil(t, metrics.Rows[17].Metrics)
	})

	t.Run("cancel a blocked query without returning empty metrics", func(t *testing.T) {
		tx, err := db.BeginTx(t.Context(), nil)
		require.NoError(t, err)
		defer func() { _ = tx.Rollback() }()
		_, err = tx.ExecContext(t.Context(), "LOCK TABLE usage_logs IN ACCESS EXCLUSIVE MODE")
		require.NoError(t, err)
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		defer cancel()
		got, err := LoadAccountQualityMetrics(ctx, db, []int64{1}, now)
		require.ErrorIs(t, err, context.DeadlineExceeded)
		require.Nil(t, got)
	})

	t.Run("volume hints isolate large reads in the selected window", func(t *testing.T) {
		insert(t, `INSERT INTO usage_logs (user_id, api_key_id, account_id, model, created_at)
			SELECT 1, 1, 24, 'fixture', $1::timestamptz - interval '6 hours' FROM generate_series(1, 4096)`)
		insert(t, `INSERT INTO ops_error_logs (account_id, created_at, error_phase, error_type, status_code)
			SELECT 25, $1::timestamptz - interval '6 hours', 'upstream', 'upstream_error', 502 FROM generate_series(1, 512)`)

		ids := []int64{24, 4, 25, 15}
		require.Equal(t, [][]int64{{4, 15}, {24}, {25}}, qualityMetricBatches(t.Context(), db, ids, now, 6))
		require.Equal(t, [][]int64{ids}, qualityMetricBatches(t.Context(), db, ids, now, 1))
	})
}
