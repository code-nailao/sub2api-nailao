-- Receipts belong to the viewer, including for shared administrator work.
-- They do not change ticket read flags, ticket revisions or invoice state.
CREATE TABLE IF NOT EXISTS sources_notification_reads (
    user_id BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    notification_id TEXT NOT NULL,
    read_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (user_id, notification_id)
);

-- Only tickets awaiting staff attention need a latest-public-message lookup.
CREATE INDEX IF NOT EXISTS sources_tickets_pending_notification_idx
    ON sources_tickets (id) INCLUDE (user_id, created_at)
    WHERE status IN ('open', 'active');

CREATE INDEX IF NOT EXISTS sources_ticket_messages_public_idx
    ON sources_ticket_messages (ticket_id, id DESC) INCLUDE (is_staff, author_id, created_at)
    WHERE NOT internal;
