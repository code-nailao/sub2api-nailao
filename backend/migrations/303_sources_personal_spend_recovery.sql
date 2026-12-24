-- The pre-migration rows have no verifiable dispatch status. Never infer
-- release from a timestamp. New markers are fenced before any network I/O.
ALTER TABLE sources_personal_spends
    ADD COLUMN IF NOT EXISTS phase text NOT NULL DEFAULT 'legacy_unknown',
    ADD COLUMN IF NOT EXISTS owner_lock bigint,
    ADD COLUMN IF NOT EXISTS api_key_id bigint,
    ADD COLUMN IF NOT EXISTS billing_request_id text,
    ADD COLUMN IF NOT EXISTS billing_fingerprint text,
    ADD COLUMN IF NOT EXISTS updated_at timestamptz NOT NULL DEFAULT now();

-- One immutable terminal receipt per admission. This carries no money or
-- credentials and never grants the ability to adjust a user's balance.
CREATE TABLE IF NOT EXISTS sources_personal_spend_receipts (
    user_id bigint NOT NULL,
    request_id uuid NOT NULL,
    api_key_id bigint,
    billing_request_id text,
    billing_fingerprint text,
    outcome text NOT NULL,
    recovered boolean NOT NULL,
    admitted_at timestamptz NOT NULL,
    closed_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY(user_id,request_id)
);

-- A failed physical delete cannot undo a verified terminal transition.
-- The retained row is inert and a future sweep will retry compaction.
CREATE OR REPLACE FUNCTION sources_close_personal_spend(
    target bigint, marker uuid, recovering boolean
) RETURNS boolean LANGUAGE plpgsql AS $$
DECLARE
    m sources_personal_spends%ROWTYPE;
    final_state text;
BEGIN
    SELECT * INTO m FROM sources_personal_spends
     WHERE user_id=target AND request_id=marker FOR UPDATE;
    IF NOT FOUND THEN
        RETURN EXISTS(SELECT 1 FROM sources_personal_spend_receipts
                       WHERE user_id=target AND request_id=marker);
    END IF;
    IF m.phase='closed' THEN
        IF NOT EXISTS(SELECT 1 FROM sources_personal_spend_receipts
                       WHERE user_id=target AND request_id=marker) THEN RETURN false; END IF;
    ELSE
        IF m.owner_lock IS NULL OR m.phase NOT IN ('admitted','charged','rejected') THEN RETURN false; END IF;
        IF recovering AND NOT pg_try_advisory_xact_lock(m.owner_lock) THEN RETURN false; END IF;
        IF m.phase='charged' THEN
            IF NOT EXISTS(
                SELECT 1 FROM usage_billing_dedup WHERE api_key_id=m.api_key_id
                 AND request_id=m.billing_request_id AND request_fingerprint=m.billing_fingerprint
                UNION ALL
                SELECT 1 FROM usage_billing_dedup_archive WHERE api_key_id=m.api_key_id
                 AND request_id=m.billing_request_id AND request_fingerprint=m.billing_fingerprint
            ) THEN RETURN false; END IF;
            final_state:='charged';
        ELSE
            final_state:=CASE WHEN m.phase='rejected' THEN 'rejected' ELSE 'unsent' END;
        END IF;
        INSERT INTO sources_personal_spend_receipts(user_id,request_id,api_key_id,billing_request_id,
              billing_fingerprint,outcome,recovered,admitted_at)
        VALUES(target,marker,m.api_key_id,m.billing_request_id,m.billing_fingerprint,final_state,recovering,m.created_at);
    END IF;
    BEGIN
        DELETE FROM sources_personal_spends WHERE user_id=target AND request_id=marker;
        IF FOUND THEN RETURN true; END IF;
    EXCEPTION WHEN OTHERS THEN
        -- The audit receipt above remains committed even if deletion fails.
        NULL;
    END;
    UPDATE sources_personal_spends SET phase='closed',estimate=0,updated_at=clock_timestamp()
     WHERE user_id=target AND request_id=marker;
    RETURN true;
END;
$$;

-- Persist a definite rejection only when the handler and all its usage
-- workers have returned and no ambiguous attempt was observed.
CREATE OR REPLACE FUNCTION sources_finish_personal_spend(target bigint, marker uuid, rejected boolean)
RETURNS boolean LANGUAGE plpgsql AS $$
BEGIN
    IF rejected THEN
        UPDATE sources_personal_spends SET phase='rejected',updated_at=clock_timestamp()
        WHERE user_id=target AND request_id=marker AND phase='sent';
    END IF;
    IF sources_close_personal_spend(target,marker,false) THEN RETURN true; END IF;
    UPDATE sources_personal_spends SET phase='unknown',updated_at=clock_timestamp()
    WHERE user_id=target AND request_id=marker AND phase='sent';
    RETURN false;
END;
$$;

-- Callers in transfer and refund paths hold the user's row lock. A live
-- owner excludes recovery. Missing proof and unconfirmed sends stay busy.
CREATE OR REPLACE FUNCTION sources_personal_spend_busy(target bigint)
RETURNS boolean LANGUAGE plpgsql AS $$
DECLARE
    item record;
    busy boolean:=false;
BEGIN
    FOR item IN SELECT request_id,phase,owner_lock FROM sources_personal_spends
                 WHERE user_id=target ORDER BY request_id
    LOOP
        IF item.phase='closed' OR
           (item.owner_lock IS NOT NULL AND item.phase IN ('admitted','charged','rejected')
            AND pg_try_advisory_xact_lock(item.owner_lock)) THEN
            IF NOT sources_close_personal_spend(target,item.request_id,true) THEN busy:=true; END IF;
        ELSE
            busy:=true;
        END IF;
    END LOOP;
    RETURN busy;
END;
$$;

-- A single call keeps the registration lock, sweep and funding lookup in
-- one transaction, without holding a user lock during network I/O.
CREATE OR REPLACE FUNCTION sources_register_personal_spend(
    target bigint, marker uuid, generation bigint, key_id bigint, correlation text
) RETURNS boolean LANGUAGE plpgsql AS $$
BEGIN
    PERFORM id FROM users WHERE id=target AND role<>'team_wallet' AND status='active'
        AND deleted_at IS NULL AND balance>0 FOR SHARE;
    IF NOT FOUND THEN RETURN NULL; END IF;
    IF pg_try_advisory_xact_lock(generation) THEN
        RAISE EXCEPTION 'spend registration owner unavailable';
    END IF;
    PERFORM sources_personal_spend_busy(target);
    INSERT INTO sources_personal_spends(user_id,request_id,phase,owner_lock,api_key_id,billing_request_id)
    VALUES(target,marker,'admitted',generation,NULLIF(key_id,0),correlation);
    RETURN EXISTS(SELECT 1 FROM sources_team_ledger l JOIN sources_teams t ON t.id=l.team_id
        WHERE l.actor_user_id=target AND l.action='deposit' AND t.deleted_at IS NULL);
END;
$$;
