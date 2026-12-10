SET LOCAL lock_timeout = '5s';

-- Old rows and older writers leave both optional samples null.
ALTER TABLE ops_ingress_reject_aggregates
    ADD COLUMN IF NOT EXISTS first_sample JSONB,
    ADD COLUMN IF NOT EXISTS last_sample JSONB;
