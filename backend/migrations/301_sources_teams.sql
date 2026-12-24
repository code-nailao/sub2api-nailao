-- The only money balance remains users.balance. The team owns a separate,
-- non-login account. The journal records committed movements, never credits.
CREATE TABLE IF NOT EXISTS sources_team_settings (
    id smallint PRIMARY KEY CHECK (id = 1),
    enabled boolean NOT NULL DEFAULT false,
    max_owned_teams integer NOT NULL DEFAULT 10,
    default_max_members integer NOT NULL DEFAULT 20,
    default_max_api_keys integer NOT NULL DEFAULT 50
);
INSERT INTO sources_team_settings(id) VALUES (1) ON CONFLICT DO NOTHING;

CREATE TABLE IF NOT EXISTS sources_teams (
    id bigserial PRIMARY KEY,
    name varchar(80) NOT NULL,
    description varchar(500) NOT NULL DEFAULT '',
    owner_user_id bigint NOT NULL REFERENCES users(id),
    wallet_user_id bigint NOT NULL UNIQUE REFERENCES users(id),
    status text NOT NULL DEFAULT 'active' CHECK (status IN ('active','disabled')),
    max_members integer NOT NULL,
    max_api_keys integer NOT NULL,
    allow_member_key_creation boolean NOT NULL DEFAULT false,
    daily_limit_usd numeric(20,8) NOT NULL DEFAULT 0,
    monthly_limit_usd numeric(20,8) NOT NULL DEFAULT 0,
    non_owner_balance numeric(20,8) NOT NULL DEFAULT 0 CHECK (non_owner_balance >= 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    deleted_at timestamptz,
    CHECK (owner_user_id <> wallet_user_id)
);
CREATE INDEX IF NOT EXISTS sources_teams_owner ON sources_teams(owner_user_id) WHERE deleted_at IS NULL;

CREATE TABLE IF NOT EXISTS sources_team_members (
    team_id bigint NOT NULL REFERENCES sources_teams(id),
    user_id bigint NOT NULL REFERENCES users(id),
    role text NOT NULL CHECK (role IN ('owner','admin','member')),
    status text NOT NULL DEFAULT 'active' CHECK (status IN ('active','suspended','removed')),
    quota_limit numeric(20,8) NOT NULL DEFAULT 0,
    quota_period text NOT NULL DEFAULT 'none' CHECK (quota_period IN ('none','daily','weekly','monthly')),
    quota_reset_at timestamptz NOT NULL DEFAULT now(),
    removed_at timestamptz,
    joined_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (team_id,user_id)
);
CREATE UNIQUE INDEX IF NOT EXISTS sources_team_owner ON sources_team_members(team_id) WHERE role='owner';
CREATE INDEX IF NOT EXISTS sources_team_by_member ON sources_team_members(user_id,team_id) WHERE status<>'removed';

CREATE TABLE IF NOT EXISTS sources_team_invitations (
    id bigserial PRIMARY KEY,
    team_id bigint NOT NULL REFERENCES sources_teams(id),
    inviter_user_id bigint NOT NULL REFERENCES users(id),
    invite_type text NOT NULL CHECK (invite_type IN ('direct','link')),
    invitee_user_id bigint REFERENCES users(id),
    role text NOT NULL CHECK (role IN ('admin','member')),
    token_hash bytea NOT NULL UNIQUE,
    max_uses integer NOT NULL,
    used_count integer NOT NULL DEFAULT 0,
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','revoked','accepted','declined')),
    expires_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK ((invite_type='direct')=(invitee_user_id IS NOT NULL)),
    CHECK (used_count BETWEEN 0 AND max_uses)
);
CREATE INDEX IF NOT EXISTS sources_team_invite_inbox ON sources_team_invitations(invitee_user_id) WHERE status='pending';
CREATE INDEX IF NOT EXISTS sources_team_invite_history ON sources_team_invitations(team_id,id DESC);
CREATE TABLE IF NOT EXISTS sources_team_acceptances (
    invitation_id bigint NOT NULL REFERENCES sources_team_invitations(id),
    user_id bigint NOT NULL REFERENCES users(id),
    accepted_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (invitation_id,user_id)
);

-- Keep the mapping when an API key is retired. Historical spend and late
-- settlement must never move to the key creator's personal account.
CREATE TABLE IF NOT EXISTS sources_team_keys (
    api_key_id bigint PRIMARY KEY REFERENCES api_keys(id),
    team_id bigint NOT NULL,
    user_id bigint NOT NULL,
    FOREIGN KEY (team_id,user_id) REFERENCES sources_team_members(team_id,user_id)
);
CREATE INDEX IF NOT EXISTS sources_team_key_owner ON sources_team_keys(team_id,user_id);

CREATE TABLE IF NOT EXISTS sources_team_holds (
    id text PRIMARY KEY,
    team_id bigint NOT NULL,
    user_id bigint NOT NULL,
    api_key_id bigint NOT NULL REFERENCES sources_team_keys(api_key_id),
    amount numeric(20,8) NOT NULL CHECK (amount >= 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    state text NOT NULL DEFAULT 'held',
    request_id text NOT NULL,
    UNIQUE (api_key_id,request_id),
    FOREIGN KEY (team_id,user_id) REFERENCES sources_team_members(team_id,user_id)
);
CREATE INDEX IF NOT EXISTS sources_team_active_holds ON sources_team_holds(team_id,user_id) WHERE state='held';

CREATE TABLE IF NOT EXISTS sources_team_ledger (
    id bigserial PRIMARY KEY,
    team_id bigint NOT NULL REFERENCES sources_teams(id),
    actor_user_id bigint NOT NULL REFERENCES users(id),
    action text NOT NULL CHECK (action IN ('deposit','withdraw','usage')),
    amount numeric(20,8) NOT NULL,
    team_balance_after numeric(20,8) NOT NULL,
    user_balance_after numeric(20,8),
    ref_id text NOT NULL,
    note text NOT NULL DEFAULT '',
    api_key_id bigint REFERENCES sources_team_keys(api_key_id),
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    CHECK ((action='usage')=(api_key_id IS NOT NULL)),
    CHECK ((action='deposit' AND amount>0) OR (action='withdraw' AND amount<0) OR (action='usage' AND amount<=0))
);
CREATE UNIQUE INDEX IF NOT EXISTS sources_team_transfer_ref ON sources_team_ledger(actor_user_id,ref_id) WHERE action<>'usage';
CREATE UNIQUE INDEX IF NOT EXISTS sources_team_usage_ref ON sources_team_ledger(team_id,api_key_id,ref_id) WHERE action='usage';
CREATE INDEX IF NOT EXISTS sources_team_ledger_history ON sources_team_ledger(team_id,id DESC);
CREATE INDEX IF NOT EXISTS sources_team_quota_usage ON sources_team_ledger(team_id,actor_user_id,created_at) INCLUDE (amount) WHERE action='usage';
CREATE INDEX IF NOT EXISTS sources_team_window_usage ON sources_team_ledger(team_id,created_at) INCLUDE (amount) WHERE action='usage';
