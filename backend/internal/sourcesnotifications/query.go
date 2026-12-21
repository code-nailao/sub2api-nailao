package sourcesnotifications

// IDs are stable across reads and changes to unrelated business fields.
// All current formats contribute to the revision, including replacements
// where the preferred download stays the same.
// A rework stays issued. Match personal download eligibility, not status alone:
// the round ID survives redelivery, but archived files are admin-only.
// Only disabled modes hide personal events, including in the combined admin
// feed. Check within the statement so stale IDs cannot create read receipts.
const personalEvents = `
    SELECT 'ticket_response'::text AS kind, t.id AS target_id, m.id::text AS revision,
           m.created_at, NULL::bigint AS file_id
    FROM sources_tickets t
    JOIN sources_ticket_messages m ON m.ticket_id = t.id
    WHERE t.user_id = $1 AND m.is_staff AND NOT m.internal
      AND NOT EXISTS (SELECT 1 FROM settings WHERE key = 'ticket_mode' AND btrim(value) = 'disabled')

    UNION ALL

    SELECT CASE WHEN i.status = 'rejected' THEN 'invoice_rejected' ELSE 'invoice_ready' END,
           i.id, files.revision, COALESCE(files.published_at, i.reviewed_at), files.preferred
    FROM sources_invoices i
    CROSS JOIN LATERAL (
        SELECT string_agg(f.id::text, '.' ORDER BY f.format) AS revision,
               max(f.published_at) AS published_at,
               COALESCE(max(f.id) FILTER (WHERE f.format = 'pdf'),
                        max(f.id) FILTER (WHERE f.format = 'ofd'), max(f.id)) AS preferred
        FROM sources_invoice_attachments f
        WHERE i.status = 'issued' AND NOT i.rework_needs_number AND f.invoice_id = i.id
          AND f.published_at IS NOT NULL AND f.replaced_at IS NULL AND f.archived_rework_id IS NULL
    ) files
    WHERE i.user_id = $1 AND i.status IN ('issued', 'rejected')
      AND (i.status = 'rejected' OR files.revision IS NOT NULL)
      AND NOT EXISTS (SELECT 1 FROM settings WHERE key = 'invoice_mode' AND btrim(value) = 'disabled')
`

// One actionable item per pending ticket. Read just the latest public message
// and its predecessor. Status edits also advance owner_revision, so that field
// cannot distinguish the opening message from a reply.
const adminEvents = `
    UNION ALL

    SELECT CASE WHEN last_msg.initial THEN 'ticket_new' ELSE 'ticket_reply' END,
           t.id, CASE WHEN NOT last_msg.initial THEN last_msg.id::text END,
           CASE WHEN last_msg.initial THEN t.created_at ELSE last_msg.created_at END, NULL
    FROM sources_tickets t
    CROSS JOIN LATERAL (
        SELECT m.id, m.author_id, m.is_staff, m.created_at,
               lead(m.id) OVER (ORDER BY m.id DESC) IS NULL AS initial
        FROM sources_ticket_messages m
        WHERE m.ticket_id = t.id AND NOT m.internal
        ORDER BY m.id DESC LIMIT 1
    ) last_msg
    WHERE t.status IN ('open', 'active') AND NOT last_msg.is_staff AND last_msg.author_id = t.user_id

    UNION ALL

    SELECT 'invoice_new', i.id, NULL, i.created_at, NULL
    FROM sources_invoices i
    WHERE i.status = 'pending' AND i.rework_id IS NULL
      AND i.finance_sent_at IS NULL AND i.finance_sent_by IS NULL
`

const visibleNotifications = `visible AS (
    SELECT kind || ':' || target_id::text || COALESCE(':' || revision, '') AS id,
           kind, target_id, created_at, file_id
    FROM events
) `

// Compute receipts once in the same snapshot as the page, including when the
// offset exceeds the total. Fetch download metadata only for the selected page.
const pageSQL = `, feed AS MATERIALIZED (
    SELECT v.*, r.notification_id IS NULL AS unread
    FROM visible v
    LEFT JOIN sources_notification_reads r ON r.user_id = $1 AND r.notification_id = v.id
), page AS (
    SELECT * FROM feed ORDER BY created_at DESC, id DESC LIMIT $2 OFFSET $3
)
SELECT json_build_object(
    'total', count(*), 'unread', count(*) FILTER (WHERE unread),
    'items', COALESCE((
        SELECT json_agg(json_strip_nulls(json_build_object(
            'id', p.id, 'kind', p.kind, 'target_id', p.target_id,
            'created_at', p.created_at, 'unread', p.unread,
            'attachment', CASE WHEN f.id IS NOT NULL THEN json_build_object(
                'id', f.id, 'format', f.format, 'size', f.size_bytes, 'created_at', f.published_at)
            END
        )) ORDER BY p.created_at DESC, p.id DESC)
        FROM page p LEFT JOIN sources_invoice_attachments f ON f.id = p.file_id
    ), '[]'::json)
) FROM feed`

const notRead = `NOT EXISTS (
    SELECT 1 FROM sources_notification_reads r
    WHERE r.user_id = $1 AND r.notification_id = v.id
)`

const unreadSQL = `SELECT count(*) FROM visible v WHERE ` + notRead

// Selection, authorization and insertion share one statement snapshot.
const insertReadsSQL = `INSERT INTO sources_notification_reads (user_id, notification_id)
    SELECT $1, v.id FROM visible v WHERE ` + notRead
