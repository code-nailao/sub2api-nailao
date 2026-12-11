-- Widen the accepted values without changing existing rows or their meaning.
SET LOCAL lock_timeout = '5s';
SET LOCAL statement_timeout = '30s';
ALTER TABLE groups
    DROP CONSTRAINT groups_openai_service_tier_policy_valid,
    ADD CONSTRAINT groups_openai_service_tier_policy_valid
        CHECK (openai_service_tier_policy IS NULL OR
               openai_service_tier_policy IN ('', 'passthrough', 'force_fast', 'force_ultrafast', 'force_standard'));
