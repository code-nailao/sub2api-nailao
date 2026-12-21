-- Keep the old fixed ring untouched while earlier serving generations drain.
-- LIKE copies the original id sequence default, not the generated slot or its
-- index. The shared sequence keeps detail links unambiguous during rollout.
CREATE TABLE IF NOT EXISTS sources_timing_samples (
    LIKE sources_request_timings INCLUDING DEFAULTS INCLUDING CONSTRAINTS,
    reason VARCHAR(16) NOT NULL CHECK (reason IN
        ('normal', 'slow', 'critical', 'error', 'retry', 'disconnect', 'zero', 'focus')),
    slow BOOLEAN NOT NULL,
    semantic_ms INTEGER,
    PRIMARY KEY (reason, slot),
    UNIQUE (id),
    CHECK (slot >= 0 AND slot < 2000000)
);
CREATE INDEX IF NOT EXISTS sources_samples_time_idx
    ON sources_timing_samples (created_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS sources_samples_account_idx
    ON sources_timing_samples (account_id, created_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS sources_samples_ids_idx ON sources_timing_samples
    USING gin ((ARRAY[request_id, client_request_id, usage_request_id, upstream_request_id]::text[]));
-- Batch expansion from usage records only needs the canonical billing key.
CREATE INDEX IF NOT EXISTS sources_samples_billing_idx ON sources_timing_samples
    ((COALESCE(NULLIF(usage_request_id::text,''), 'client:'||NULLIF(client_request_id::text,''),
               'local:'||NULLIF(request_id::text,''))));
CREATE INDEX IF NOT EXISTS sources_samples_retry_idx
    ON sources_timing_samples (created_at DESC, id DESC) WHERE attempt_count > 1;
CREATE INDEX IF NOT EXISTS sources_samples_zero_idx
    ON sources_timing_samples (created_at DESC, id DESC) WHERE zero_output;

-- One configuration revision for all serving processes. No request data or
-- credentials here. Temporary focus expires without a cleanup job.
CREATE TABLE IF NOT EXISTS sources_timing_policy (
    singleton BOOLEAN PRIMARY KEY DEFAULT TRUE CHECK (singleton),
    version BIGINT NOT NULL DEFAULT 1,
    normal_percent INTEGER NOT NULL DEFAULT 1 CHECK (normal_percent BETWEEN 0 AND 100),
    slow_seconds INTEGER NOT NULL DEFAULT 10 CHECK (slow_seconds BETWEEN 1 AND 120),
    critical_seconds INTEGER NOT NULL DEFAULT 30 CHECK (critical_seconds > slow_seconds AND critical_seconds <= 600),
    retention_hours INTEGER NOT NULL DEFAULT 24 CHECK (retention_hours BETWEEN 1 AND 168),
    capacity INTEGER NOT NULL DEFAULT 500000 CHECK (capacity BETWEEN 50000 AND 2000000),
    focus_account_id BIGINT,
    focus_until TIMESTAMPTZ,
    CHECK ((focus_account_id IS NULL) = (focus_until IS NULL))
);
INSERT INTO sources_timing_policy DEFAULT VALUES ON CONFLICT DO NOTHING;

-- Global budgets and slot cursors are reserved once per asynchronous batch,
-- independently of configuration edits and never on the request path.
CREATE TABLE IF NOT EXISTS sources_timing_budget (
    singleton BOOLEAN PRIMARY KEY DEFAULT TRUE CHECK (singleton),
    lanes JSONB NOT NULL DEFAULT '{}' CHECK (jsonb_typeof(lanes) = 'object')
);
INSERT INTO sources_timing_budget DEFAULT VALUES ON CONFLICT DO NOTHING;

CREATE TABLE IF NOT EXISTS sources_timing_health (
    hour_bucket BIGINT PRIMARY KEY,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    filtered BIGINT NOT NULL,
    limited BIGINT NOT NULL,
    queue_dropped BIGINT NOT NULL,
    write_failed BIGINT NOT NULL,
    written BIGINT NOT NULL,
    evicted BIGINT NOT NULL,
    expired BIGINT NOT NULL
);
