-- Prior held requests carry no dispatch evidence. Never infer that they
-- were not sent from their age or the absence of a receipt.
ALTER TABLE sources_team_holds
    ADD COLUMN IF NOT EXISTS phase text NOT NULL DEFAULT 'legacy_unknown',
    ADD COLUMN IF NOT EXISTS upstream_ref text,
    ADD COLUMN IF NOT EXISTS reason text,
    ADD COLUMN IF NOT EXISTS evidence jsonb,
    ADD COLUMN IF NOT EXISTS updated_at timestamptz NOT NULL DEFAULT now();

CREATE TABLE IF NOT EXISTS sources_team_hold_events (
    id bigserial PRIMARY KEY,
    hold_id text NOT NULL,
    phase text NOT NULL,
    reason text NOT NULL DEFAULT '',
    actor_user_id bigint REFERENCES users(id),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX IF NOT EXISTS sources_team_hold_events_history ON sources_team_hold_events(hold_id,id);
CREATE INDEX IF NOT EXISTS sources_team_hold_review ON sources_team_holds(team_id,state,created_at DESC);

-- Durable admission markers, not monetary holds. The original gateway
-- continues to price and bill the request. A crash must fail closed.
CREATE TABLE IF NOT EXISTS sources_personal_spends (
    user_id bigint NOT NULL REFERENCES users(id),
    request_id uuid NOT NULL,
    estimate numeric(20,8) NOT NULL DEFAULT 0,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    PRIMARY KEY(user_id,request_id)
);
