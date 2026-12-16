-- Only public changes advance the ticket timestamp. Each administrator
-- acknowledges the latest owner revision independently.
CREATE TABLE IF NOT EXISTS sources_tickets (
    id BIGSERIAL PRIMARY KEY,
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    title VARCHAR(60) NOT NULL CHECK (btrim(title) <> ''),
    category TEXT NOT NULL CHECK (category IN ('api', 'billing', 'usage', 'account', 'feedback', 'other')),
    status TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'active', 'waiting', 'resolved', 'closed')),
    assignee_id BIGINT REFERENCES users(id) ON DELETE SET NULL,
    user_unread BOOLEAN NOT NULL DEFAULT FALSE,
    owner_revision BIGINT NOT NULL DEFAULT 1,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS sources_tickets_user_updated_idx
    ON sources_tickets (user_id, updated_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS sources_tickets_updated_idx
    ON sources_tickets (updated_at DESC, id DESC);
CREATE INDEX IF NOT EXISTS sources_tickets_assignee_updated_idx
    ON sources_tickets (assignee_id, updated_at DESC, id DESC) WHERE status <> 'closed';

CREATE TABLE IF NOT EXISTS sources_ticket_messages (
    id BIGSERIAL PRIMARY KEY,
    ticket_id BIGINT NOT NULL REFERENCES sources_tickets(id) ON DELETE CASCADE,
    author_id BIGINT NOT NULL,
    is_staff BOOLEAN NOT NULL,
    internal BOOLEAN NOT NULL DEFAULT FALSE CHECK (NOT internal OR is_staff),
    body VARCHAR(2000) NOT NULL CHECK (btrim(body) <> ''),
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX IF NOT EXISTS sources_ticket_messages_ticket_idx
    ON sources_ticket_messages (ticket_id, id);

CREATE TABLE IF NOT EXISTS sources_ticket_admin_reads (
    ticket_id BIGINT NOT NULL REFERENCES sources_tickets(id) ON DELETE CASCADE,
    admin_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    owner_revision BIGINT NOT NULL,
    PRIMARY KEY (ticket_id, admin_id)
);
