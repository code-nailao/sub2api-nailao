//go:build integration

package sourcesnotifications

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

// A fresh cluster on a private Unix socket. No application DSN or TCP listener.
func notificationDB(t *testing.T) *sql.DB {
	t.Helper()
	bin, err := exec.Command("pg_config", "--bindir").Output()
	require.NoError(t, err)
	root, err := os.MkdirTemp("/tmp", "notifications-pg-")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, os.RemoveAll(root)) })
	data := filepath.Join(root, "data")
	run := func(name string, args ...string) {
		t.Helper()
		cmd := exec.Command(filepath.Join(strings.TrimSpace(string(bin)), name), args...)
		cmd.Env = []string{"LC_ALL=C", "HOME=" + root, "PATH=" + os.Getenv("PATH")}
		require.NoError(t, cmd.Run(), name)
	}
	run("initdb", "-D", data, "-U", "notifications_test", "--auth-local=trust", "--auth-host=reject", "--no-sync", "-E", "UTF8")
	run("pg_ctl", "-D", data, "-w", "-l", filepath.Join(root, "log"), "-o", "-F -k "+root+" -c listen_addresses=''", "start")
	t.Cleanup(func() { run("pg_ctl", "-D", data, "-w", "-m", "fast", "stop") })
	t.Setenv("PGPASSFILE", os.DevNull)
	db, err := sql.Open("postgres", "host="+root+" dbname=postgres user=notifications_test sslmode=disable statement_timeout=5000")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	for _, name := range []string{
		"001_init.sql", "005_schema_parity.sql", "280_sources_tickets.sql", "281_sources_invoices.sql",
		"284_sources_invoice_attachments.sql", "285_sources_notification_reads.sql",
		"285_sources_notification_reads.sql", // Reapplying the migration must be harmless.
	} {
		script, err := migrations.FS.ReadFile(name)
		require.NoError(t, err)
		execSQL(t, db, string(script))
	}
	execSQL(t, db, `INSERT INTO users (email,password_hash,role)
		SELECT 'fixture-' || n, '', CASE WHEN n > 2 THEN 'admin' ELSE 'user' END
		FROM generate_series(1,4) n`)
	return db
}

func execSQL(t *testing.T, db *sql.DB, query string) {
	t.Helper()
	_, err := db.Exec(query)
	require.NoError(t, err)
}

type notification struct {
	ID         string    `json:"id"`
	Kind       string    `json:"kind"`
	Target     int64     `json:"target_id"`
	CreatedAt  time.Time `json:"created_at"`
	Unread     bool      `json:"unread"`
	Attachment *struct {
		ID        int64     `json:"id"`
		Format    string    `json:"format"`
		Size      int64     `json:"size"`
		CreatedAt time.Time `json:"created_at"`
	} `json:"attachment"`
}

type page struct {
	Items  []notification `json:"items"`
	Total  int            `json:"total"`
	Unread int            `json:"unread"`
}

func call[T any](t *testing.T, r http.Handler, method, path, body string) T {
	t.Helper()
	w := request(r, method, path, body)
	require.Equal(t, http.StatusOK, w.Code)
	require.NotContains(t, w.Body.String(), "PRIVATE")
	var envelope struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    *T     `json:"data"`
	}
	dec := json.NewDecoder(w.Body)
	dec.DisallowUnknownFields()
	require.NoError(t, dec.Decode(&envelope))
	require.Zero(t, envelope.Code)
	require.NotNil(t, envelope.Data)
	return *envelope.Data
}

func selectIDs(t *testing.T, ids ...string) string {
	t.Helper()
	body, err := json.Marshal(map[string][]string{"ids": ids})
	require.NoError(t, err)
	return string(body)
}

const seed = `
INSERT INTO sources_tickets (user_id,title,category,status,user_unread)
SELECT uid,'PRIVATE','other',status,true FROM (VALUES
 (1,'open'),(1,'active'),(2,'waiting'),(2,'resolved'),(2,'closed'),(3,'waiting')
) AS t(uid,status);
INSERT INTO sources_ticket_messages (ticket_id,author_id,is_staff,internal,body) VALUES
 (1,1,false,false,'PRIVATE'),(1,3,true,true,'PRIVATE'),
 (2,1,false,false,'PRIVATE'),(2,3,true,false,'PRIVATE'),(2,1,false,false,'PRIVATE'),
 (2,1,false,false,'PRIVATE'),(2,3,true,true,'PRIVATE'),
 (3,2,false,false,'PRIVATE'),(3,3,true,false,'PRIVATE'),
 (4,2,false,false,'PRIVATE'),(5,2,false,false,'PRIVATE'),
 (6,3,false,false,'PRIVATE'),(6,4,true,false,'PRIVATE');
INSERT INTO sources_invoices (user_id,header,amount_cents,email,status,number,reason,reviewed_at,reviewed_by)
SELECT uid,'{}',1,'PRIVATE',status,num,reason,CASE WHEN status<>'pending' THEN now() END,
       CASE WHEN status<>'pending' THEN 4 END FROM (VALUES
 (1,'pending','',''),(1,'issued','PRIVATE-A',''),(1,'issued','PRIVATE-B',''),
 (1,'rejected','','PRIVATE'),(2,'issued','PRIVATE-C',''),(3,'rejected','','PRIVATE')
) AS i(uid,status,num,reason);
INSERT INTO sources_invoice_attachments
 (invoice_id,format,size_bytes,sha256,storage_prefix,object_id,uploaded_by,published_at,replaced_at)
SELECT invoice_id,format,12,decode(repeat('00',32),'hex'),'PRIVATE',gen_random_uuid(),4,
 CASE WHEN published THEN now() END, CASE WHEN replaced THEN now() END
 FROM (VALUES
 (2,'pdf',false,false),(2,'ofd',true,true),
 (3,'pdf',true,false),(3,'ofd',true,false),(3,'xml',true,false),
 (5,'ofd',true,false)
) AS f(invoice_id,format,published,replaced);`

func TestNotificationsPostgres(t *testing.T) {
	db := notificationDB(t)
	h := New(db)
	owner := routes(h, 1, domain.RoleUser, "")
	other := routes(h, 2, domain.RoleUser, "")
	admin := routes(h, 3, domain.RoleAdmin, "jwt")
	coworker := routes(h, 4, domain.RoleAdmin, "jwt")
	list := func(r http.Handler, path string) page {
		t.Helper()
		result := call[page](t, r, "GET", path, "")
		require.NotNil(t, result.Items)
		return result
	}
	unread := func(r http.Handler, path string) int {
		t.Helper()
		return call[struct {
			Unread int `json:"unread"`
		}](t, r, "GET", path+"/unread", "").Unread
	}
	check := func(r http.Handler, path string, count int, want map[string]int64) map[string]notification {
		t.Helper()
		result := list(r, path)
		require.Equal(t, len(want), result.Total)
		require.Len(t, result.Items, len(want))
		require.Equal(t, count, result.Unread)
		require.Equal(t, count, unread(r, path))
		byKind := make(map[string]notification)
		for _, n := range result.Items {
			require.NotEmpty(t, n.ID)
			require.False(t, n.CreatedAt.IsZero())
			require.Equal(t, want[n.Kind], n.Target)
			require.Equal(t, n.Kind == "invoice_ready", n.Attachment != nil)
			byKind[n.Kind] = n
		}
		require.Len(t, byKind, len(want))
		return byKind
	}
	mark := func(r http.Handler, path, body string) {
		t.Helper()
		call[struct{}](t, r, "POST", path+"/read", body)
	}
	check(owner, userPath, 0, nil)
	check(admin, adminPath, 0, nil)
	execSQL(t, db, seed)
	ownKinds := map[string]int64{"ticket_response": 2, "invoice_ready": 3, "invoice_rejected": 4}
	otherKinds := map[string]int64{"ticket_response": 3, "invoice_ready": 5}
	queue := map[string]int64{"ticket_new": 1, "ticket_reply": 2, "invoice_new": 1}
	combined := map[string]int64{"ticket_new": 1, "ticket_reply": 2, "invoice_new": 1, "ticket_response": 6, "invoice_rejected": 6}
	own := check(owner, userPath, 3, ownKinds)
	second := check(other, userPath, 2, otherKinds)
	personal := check(admin, userPath, 2, map[string]int64{"ticket_response": 6, "invoice_rejected": 6})
	work := check(admin, adminPath, 5, combined)
	check(coworker, adminPath, 3, queue)
	require.Equal(t, personal["ticket_response"], work["ticket_response"])
	ready := own["invoice_ready"]
	require.Equal(t, "pdf", ready.Attachment.Format)
	require.Equal(t, int64(12), ready.Attachment.Size)
	require.Equal(t, ready.CreatedAt, ready.Attachment.CreatedAt)
	require.Equal(t, "ofd", second["invoice_ready"].Attachment.Format)

	full := list(admin, adminPath)
	for i, p := range []string{"1", "2", "3", "4", "5", "6"} {
		slice := list(admin, adminPath+"?page="+p+"&page_size=1")
		require.Equal(t, full.Total, slice.Total)
		require.Equal(t, full.Unread, slice.Unread)
		if i == full.Total {
			require.Empty(t, slice.Items)
		} else {
			require.Equal(t, full.Items[i:i+1], slice.Items)
		}
	}

	// Neither foreign, administrative, nor future IDs can create receipts.
	mark(owner, userPath, selectIDs(t, second["invoice_ready"].ID, work["ticket_reply"].ID,
		"invoice_rejected:1", own["ticket_response"].ID, own["ticket_response"].ID))
	var receipts int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM sources_notification_reads").Scan(&receipts))
	require.Equal(t, 1, receipts)
	require.False(t, check(owner, userPath, 2, ownKinds)["ticket_response"].Unread)
	require.Equal(t, 2, unread(other, userPath))
	mark(admin, userPath, selectIDs(t, work["invoice_new"].ID))
	require.Equal(t, 5, unread(admin, adminPath))

	// A stale selection and mark-all must skip disabled personal events.
	const all = `{"all":true}`
	execSQL(t, db, `INSERT INTO settings (key, value) VALUES ('ticket_mode','disabled'), ('invoice_mode','paused')`)
	invoices := check(owner, userPath, 2, map[string]int64{"invoice_ready": 3, "invoice_rejected": 4})
	require.Equal(t, ready, invoices["invoice_ready"])
	mark(other, userPath, selectIDs(t, second["ticket_response"].ID))

	// The admin feed still includes the work queue, but no personal events.
	execSQL(t, db, `UPDATE settings SET value='disabled' WHERE key='invoice_mode'`)
	check(owner, userPath, 0, nil)
	check(admin, userPath, 0, nil)
	check(admin, adminPath, 3, queue)
	mark(owner, userPath, all)
	mark(admin, adminPath, selectIDs(t, work["ticket_reply"].ID, personal["invoice_rejected"].ID))
	require.False(t, check(admin, adminPath, 2, queue)["ticket_reply"].Unread)

	// Paused tickets can be read without acknowledging hidden invoices.
	execSQL(t, db, `UPDATE settings SET value='paused' WHERE key='ticket_mode'`)
	tickets := map[string]int64{"ticket_response": 3}
	check(other, userPath, 1, tickets)
	mark(other, userPath, all)
	check(other, userPath, 0, tickets)
	execSQL(t, db, `UPDATE settings SET value='enabled' WHERE key='invoice_mode'`)
	restored := check(other, userPath, 1, otherKinds)
	require.Equal(t, second["invoice_ready"], restored["invoice_ready"])
	require.False(t, restored["ticket_response"].Unread)
	require.False(t, check(owner, userPath, 2, ownKinds)["ticket_response"].Unread)
	require.False(t, check(admin, adminPath, 4, combined)["ticket_reply"].Unread)
	require.True(t, check(coworker, adminPath, 3, queue)["ticket_reply"].Unread)

	results := make(chan int, 8)
	for range cap(results) {
		go func() { results <- request(admin, "POST", adminPath+"/read", all).Code }()
	}
	for range cap(results) {
		require.Equal(t, http.StatusOK, <-results)
	}
	check(admin, adminPath, 0, combined)
	require.Zero(t, unread(admin, userPath))
	require.Equal(t, 3, unread(coworker, adminPath))
	mark(owner, userPath, all)
	check(owner, userPath, 0, ownKinds)
	var unchanged bool
	require.NoError(t, db.QueryRow(`SELECT NOT EXISTS (SELECT FROM sources_ticket_admin_reads)
		AND (SELECT bool_and(user_unread AND owner_revision=1) FROM sources_tickets)
		AND (SELECT status='pending' FROM sources_invoices WHERE id=1)`).Scan(&unchanged))
	require.True(t, unchanged)

	execSQL(t, db, `INSERT INTO sources_ticket_messages(ticket_id,author_id,is_staff,internal,body)
		VALUES (1,4,true,true,'PRIVATE'), (2,1,false,false,'PRIVATE')`)
	work2 := check(admin, adminPath, 1, combined)
	require.Equal(t, work["ticket_new"].ID, work2["ticket_new"].ID)
	require.NotEqual(t, work["ticket_reply"].ID, work2["ticket_reply"].ID)
	require.True(t, work2["ticket_reply"].Unread)
	require.Zero(t, unread(owner, userPath))

	// A non-preferred file changes the revision even while PDF stays preferred.
	replaceFile := func(format string) {
		t.Helper()
		_, err := db.Exec(`WITH prior AS (
			UPDATE sources_invoice_attachments SET replaced_at=now()
			WHERE invoice_id=3 AND format=$1 AND replaced_at IS NULL AND published_at IS NOT NULL
			RETURNING invoice_id,format,size_bytes,sha256,storage_prefix,uploaded_by
		)
		INSERT INTO sources_invoice_attachments
		 (invoice_id,format,size_bytes,sha256,storage_prefix,object_id,uploaded_by,published_at)
		SELECT invoice_id,format,size_bytes,sha256,storage_prefix,gen_random_uuid(),uploaded_by,now()
		FROM prior`, format)
		require.NoError(t, err)
	}
	replaceFile("ofd")
	mark(owner, userPath, selectIDs(t, ready.ID))
	updated := check(owner, userPath, 1, ownKinds)["invoice_ready"]
	require.True(t, updated.Unread)
	require.NotEqual(t, ready.ID, updated.ID)
	require.Equal(t, ready.Attachment, updated.Attachment)
	require.True(t, updated.CreatedAt.After(ready.CreatedAt))
	mark(owner, userPath, selectIDs(t, updated.ID))
	require.Zero(t, unread(owner, userPath))

	replaceFile("pdf")
	reissued := check(owner, userPath, 1, ownKinds)["invoice_ready"]
	require.NotEqual(t, updated.ID, reissued.ID)
	require.NotEqual(t, updated.Attachment.ID, reissued.Attachment.ID)
	require.Equal(t, "pdf", reissued.Attachment.Format)
	mark(owner, userPath, all)

	execSQL(t, db, `UPDATE sources_tickets SET status='waiting' WHERE id=2;
		UPDATE sources_invoices SET status='rejected',reason='PRIVATE',reviewed_at=now(),reviewed_by=4 WHERE id=1`)
	require.Equal(t, 1, unread(owner, userPath))
	check(coworker, adminPath, 1, map[string]int64{"ticket_new": 1})

	// A second response stays distinct even after resolution. A status-only
	// change back to active does not turn staff text into a customer reply.
	execSQL(t, db, `INSERT INTO sources_ticket_messages(ticket_id,author_id,is_staff,body)
		VALUES (2,4,true,'PRIVATE');
		UPDATE sources_tickets SET status='resolved' WHERE id=2`)
	responses := list(owner, userPath)
	require.Equal(t, 2, responses.Unread)
	require.Equal(t, 5, responses.Total)
	require.Equal(t, "ticket_response", responses.Items[0].Kind)
	require.NotEqual(t, own["ticket_response"].ID, responses.Items[0].ID)
	require.True(t, responses.Items[0].Unread)
	execSQL(t, db, "UPDATE sources_tickets SET status='active' WHERE id=2")
	check(coworker, adminPath, 1, map[string]int64{"ticket_new": 1})
}
