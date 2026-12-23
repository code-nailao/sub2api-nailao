-- The old application can continue writing groups during a rolling upgrade.
-- A new group has no previous rate. Do not synthesize changes on migration.
SET LOCAL lock_timeout = '3s';

CREATE TABLE IF NOT EXISTS sources_group_rate_changes (
    id BIGSERIAL PRIMARY KEY,
    group_id BIGINT NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
    previous_rate NUMERIC(10, 4) NOT NULL,
    current_rate NUMERIC(10, 4) NOT NULL,
    changed_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

-- Updates of the same group serialize on its row. The sequence therefore
-- orders its events even for equal timestamps or transactions started earlier.
CREATE INDEX IF NOT EXISTS sources_group_rate_changes_latest_idx
    ON sources_group_rate_changes (group_id, id DESC);

CREATE OR REPLACE FUNCTION sources_record_group_rate_change()
RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
    INSERT INTO sources_group_rate_changes (group_id, previous_rate, current_rate)
    VALUES (NEW.id, OLD.rate_multiplier, NEW.rate_multiplier);
    RETURN NEW;
END;
$$;

CREATE OR REPLACE TRIGGER sources_group_rate_change
    AFTER UPDATE OF rate_multiplier ON groups
    FOR EACH ROW
    WHEN (OLD.rate_multiplier IS DISTINCT FROM NEW.rate_multiplier
          AND OLD.deleted_at IS NULL AND NEW.deleted_at IS NULL)
    EXECUTE FUNCTION sources_record_group_rate_change();
