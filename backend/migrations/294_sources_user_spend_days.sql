-- Disposable administrator display data. Only the matching published day
-- authorizes a read. No history scan or change to the usage write path.
CREATE TABLE IF NOT EXISTS sources_user_spend_days (
    zone TEXT NOT NULL,
    bucket_start TIMESTAMPTZ NOT NULL,
    bucket_end TIMESTAMPTZ NOT NULL,
    refreshed_at TIMESTAMPTZ NOT NULL,
    costs JSONB NOT NULL,
    PRIMARY KEY (zone, bucket_start)
);
