SET LOCAL lock_timeout = '5s';

-- Keep first/last correlation samples on the existing aggregate; old rows and
-- older writers can leave both columns null.
ALTER TABLE ops_ingress_reject_aggregates
    ADD COLUMN IF NOT EXISTS first_request_id VARCHAR(64),
    ADD COLUMN IF NOT EXISTS last_request_id VARCHAR(64);
