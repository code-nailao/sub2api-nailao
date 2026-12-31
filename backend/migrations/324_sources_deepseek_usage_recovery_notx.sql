-- Seek each recovery queue by its own eligibility time and full journal key.
-- Keep the expressions in sync with ListDeepSeekUsageRecoveryPage.
CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_deepseek_usage_recovery_due
    ON deepseek_usage_journal (
        (CASE WHEN state='pending' AND revision=0 AND command IS NULL AND usage_log IS NULL
              THEN 'placeholder' ELSE 'checkpoint' END),
        (CASE WHEN state='ready' THEN updated_at ELSE deadline END),
        request_id, api_key_id
    )
    WHERE state <> 'settled';
