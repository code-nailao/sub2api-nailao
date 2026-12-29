//go:build integration

package sourcesnotifications

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/Wei-Shaw/sub2api/internal/sourcesinvoices"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/stretchr/testify/require"
)

// A fresh cluster on a private Unix socket. No application DSN or TCP listener.
func notificationDB(t *testing.T) *sql.DB {
	t.Helper()
	bin, err := exec.Command("pg_config", "--bindir").Output()
	require.NoError(t, err)
	root, err := os.MkdirTemp("", "notifications-pg-")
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
		"288_sources_invoice_terms.sql", "289_sources_invoice_fees.sql",
		"295_sources_invoice_handoff.sql", "296_sources_invoice_rework.sql",
		"297_sources_invoice_pictures.sql", "102_add_balance_notify_threshold_type.sql", "160_add_user_frozen_balance.sql",
		"251_sources_wallet_management.sql", "319_sources_balance_forecast.sql",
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

func checkFeed(t *testing.T, r http.Handler, path string, total, unread int) []notification {
	t.Helper()
	p := call[page](t, r, "GET", path, "")
	require.NotNil(t, p.Items)
	require.Equal(t, total, p.Total)
	require.Len(t, p.Items, total)
	require.Equal(t, unread, p.Unread)
	require.Equal(t, unread, call[struct{ Unread int }](t, r, "GET", path+"/unread", "").Unread)
	return p.Items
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
 (1,'rejected','','PRIVATE'),(2,'issued','PRIVATE-C',''),(3,'rejected','','PRIVATE'),
 (1,'pending','',''),(1,'issued','PRIVATE-D',''),(1,'pending','','')
) AS i(uid,status,num,reason);
-- The owner has staged/replaced files on 2, current files on 3 and just a number on 8.
UPDATE sources_invoices SET finance_sent_at=created_at,finance_sent_by=4 WHERE id IN (2,3);
-- Either half of the handoff is enough to move a pending request into processing.
UPDATE sources_invoices SET finance_sent_at=created_at WHERE id=7;
UPDATE sources_invoices SET finance_sent_by=4 WHERE id=9;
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
		items := checkFeed(t, r, path, len(want), count)
		byKind := make(map[string]notification)
		for _, n := range items {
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

	// Handoff leaves the invoice pending but removes it from every admin's
	// queue, including a colleague who has not read the original notification.
	execSQL(t, db, `UPDATE sources_invoices SET finance_sent_at=now(),finance_sent_by=3 WHERE id=1`)
	delete(queue, "invoice_new")
	delete(combined, "invoice_new")
	check(coworker, adminPath, 2, queue)
	check(admin, adminPath, 1, combined)
	check(owner, userPath, 0, ownKinds)
	mark(coworker, adminPath, selectIDs(t, work["invoice_new"].ID))
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM sources_notification_reads
		WHERE user_id=4 AND notification_id=$1`, work["invoice_new"].ID).Scan(&receipts))
	require.Zero(t, receipts)

	execSQL(t, db, `UPDATE sources_tickets SET status='waiting' WHERE id=2;
		UPDATE sources_invoices SET status='rejected',reason='PRIVATE',reviewed_at=now(),reviewed_by=4 WHERE id=1`)
	require.Equal(t, 1, unread(owner, userPath))
	rejected := list(owner, userPath)
	require.Len(t, rejected.Items, len(ownKinds)+1)
	require.Equal(t, "invoice_rejected:1", rejected.Items[0].ID)
	require.True(t, rejected.Items[0].Unread)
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

// Only object storage is simulated. The invoice handlers stage, publish,
// withdraw and authorize the files against the same database as the feed.
type invoiceStore struct {
	service.BackupObjectStore
	objects map[string][]byte
	onDraft func()
}

func (s *invoiceStore) InvoiceObjectStore(context.Context) (service.BackupObjectStore, string, error) {
	return s, "fixture", nil
}

func (s *invoiceStore) Upload(_ context.Context, key string, body io.Reader, _ string) (int64, error) {
	if check := s.onDraft; check != nil {
		s.onDraft = nil
		check()
	}
	data, err := io.ReadAll(body)
	if err == nil {
		s.objects[key] = data
	}
	return int64(len(data)), err
}

func (s *invoiceStore) Download(_ context.Context, key string) (io.ReadCloser, error) {
	data, ok := s.objects[key]
	if !ok {
		return nil, os.ErrNotExist
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}

func (s *invoiceStore) Delete(_ context.Context, key string) error {
	delete(s.objects, key)
	return nil
}

func TestInvoiceReworkNotificationsPostgres(t *testing.T) {
	db := notificationDB(t)
	execSQL(t, db, `INSERT INTO sources_invoices
		(user_id,header,amount_cents,email,status,number,reviewed_at,reviewed_by,finance_sent_at,finance_sent_by)
		VALUES (1,'{}',1,'PRIVATE','issued','FIRST',now(),3,now(),3)`)
	h := New(db)
	owner := routes(h, 1, domain.RoleUser, "")
	admin := routes(h, 3, domain.RoleAdmin, "jwt")
	store := &invoiceStore{objects: make(map[string][]byte)}
	invoices := sourcesinvoices.NewWithStorage(db, store)
	invoices.Register(owner.Group("/api/v1"), admin.Group("/api/v1/admin"))
	invoices.Register(admin.Group("/api/v1"), nil)
	const invoice = "/api/v1/admin/invoices/1"
	const files = "/api/v1/invoices/1/attachments/"
	deliver := func(round int64, number, xml string) {
		t.Helper()
		var body bytes.Buffer
		m := multipart.NewWriter(&body)
		require.NoError(t, m.WriteField("number", number))
		require.NoError(t, m.WriteField("revision", ""))
		require.NoError(t, m.WriteField("rework_id", fmt.Sprint(round)))
		part, err := m.CreateFormFile("files", "fixture.xml")
		require.NoError(t, err)
		_, err = io.WriteString(part, xml)
		require.NoError(t, err)
		require.NoError(t, m.Close())
		req := httptest.NewRequest("POST", invoice+"/attachments", &body)
		req.Header.Set("Content-Type", m.FormDataContentType())
		w := httptest.NewRecorder()
		admin.ServeHTTP(w, req)
		require.Equal(t, http.StatusOK, w.Code)
	}
	quiet := func() {
		t.Helper()
		checkFeed(t, owner, userPath, 0, 0)
		checkFeed(t, admin, adminPath, 0, 0)
	}
	ready := func(xml string) notification {
		t.Helper()
		checkFeed(t, admin, adminPath, 0, 0)
		n := checkFeed(t, owner, userPath, 1, 1)[0]
		require.True(t, n.Unread)
		require.Equal(t, "invoice_ready", n.Kind)
		require.Equal(t, int64(1), n.Target)
		require.NotNil(t, n.Attachment)
		require.Equal(t, fmt.Sprintf("invoice_ready:1:%d", n.Attachment.ID), n.ID)
		require.Equal(t, n.Attachment.CreatedAt, n.CreatedAt)
		var published time.Time
		require.NoError(t, db.QueryRow("SELECT published_at FROM sources_invoice_attachments WHERE id=$1",
			n.Attachment.ID).Scan(&published))
		require.True(t, n.CreatedAt.Equal(published))
		path := files + fmt.Sprint(n.Attachment.ID)
		res := request(owner, "GET", path, "")
		require.Equal(t, http.StatusOK, res.Code)
		require.Equal(t, xml, res.Body.String())
		require.Equal(t, http.StatusNotFound, request(admin, "GET", path, "").Code)
		return n
	}
	const first = "<Invoice>first</Invoice>"
	const second = "<Invoice>second</Invoice>"
	quiet() // Registered number only.
	deliver(0, "FIRST", first)
	old := ready(first)
	call[struct{}](t, owner, "POST", userPath+"/read", selectIDs(t, old.ID))
	require.False(t, checkFeed(t, owner, userPath, 1, 0)[0].Unread)
	var readAt time.Time
	require.NoError(t, db.QueryRow(`SELECT read_at FROM sources_notification_reads
		WHERE user_id=1 AND notification_id=$1`, old.ID).Scan(&readAt))

	// The new round starts unprocessed but stays issued: it is not another
	// application, and must never be offered to admins as invoice_new.
	type progress struct {
		Status, Stage string
		Round         int64     `json:"rework_id"`
		Reworking     bool      `json:"reworking"`
		SentAt        time.Time `json:"finance_sent_at"`
		SentBy        int64     `json:"finance_sent_by"`
	}
	reopened := call[progress](t, admin, "POST", invoice+"/reopen",
		fmt.Sprintf(`{"revision":"%d","reason":"PRIVATE"}`, old.Attachment.ID))
	require.Equal(t, "issued", reopened.Status)
	require.Equal(t, "unprocessed", reopened.Stage)
	require.True(t, reopened.Reworking)
	require.Positive(t, reopened.Round)
	quiet()
	oldID := fmt.Sprint(old.Attachment.ID)
	require.Equal(t, http.StatusNotFound, request(owner, "GET", files+oldID, "").Code)
	archive := request(admin, "GET", invoice+"/attachments/"+oldID, "")
	require.Equal(t, http.StatusOK, archive.Code)
	require.Equal(t, first, archive.Body.String())
	call[struct{}](t, admin, "POST", adminPath+"/read", selectIDs(t, "invoice_new:1"))
	sent := call[progress](t, admin, "POST", invoice+"/finance",
		fmt.Sprintf(`{"confirmed":true,"rework_id":%d}`, reopened.Round))
	require.Equal(t, "processing", sent.Stage)
	quiet()
	register := fmt.Sprintf(`{"status":"issued","number":"SECOND","rework_id":%d}`, reopened.Round)
	require.Equal(t, http.StatusOK, request(admin, "PATCH", invoice, register).Code)
	quiet() // Awaiting delivery.

	// A mark-all or a guessed ID while the new file is staged cannot
	// acknowledge a publication the owner hasn't yet been able to see.
	var draft int64
	store.onDraft = func() {
		quiet()
		require.NoError(t, db.QueryRow(`SELECT id FROM sources_invoice_attachments
			WHERE invoice_id=1 AND published_at IS NULL`).Scan(&draft))
		call[struct{}](t, owner, "POST", userPath+"/read", `{"all":true}`)
		call[struct{}](t, owner, "POST", userPath+"/read", selectIDs(t, fmt.Sprintf("invoice_ready:1:%d", draft)))
	}
	deliver(reopened.Round, "SECOND", second)
	call[struct{}](t, owner, "POST", userPath+"/read", selectIDs(t, old.ID))
	current := ready(second)
	require.Equal(t, draft, current.Attachment.ID)
	require.NotEqual(t, old.ID, current.ID)
	require.True(t, current.CreatedAt.After(old.CreatedAt))
	require.Equal(t, http.StatusNotFound, request(owner, "GET", files+oldID, "").Code)
	var onlyOriginalRead bool
	require.NoError(t, db.QueryRow(`SELECT count(*)=1 AND bool_and(user_id=1 AND notification_id=$1 AND read_at=$2)
		FROM sources_notification_reads`, old.ID, readAt).Scan(&onlyOriginalRead))
	require.True(t, onlyOriginalRead)
	call[struct{}](t, owner, "POST", userPath+"/read", selectIDs(t, current.ID))
	require.False(t, checkFeed(t, owner, userPath, 1, 0)[0].Unread)

	// A picture is supplementary. Adding one does not invalidate an existing
	// read receipt or advertise a new invoice to the customer.
	execSQL(t, db, `INSERT INTO sources_invoice_pictures
		(invoice_id,slot,format,size_bytes,sha256,storage_prefix,object_id,uploaded_by,published_at,rework_id)
		SELECT id,1,'png',1,decode(repeat('00',32),'hex'),'fixture',gen_random_uuid(),3,now(),rework_id
		FROM sources_invoices WHERE id=1`)
	unchanged := checkFeed(t, owner, userPath, 1, 0)[0]
	require.Equal(t, current.ID, unchanged.ID)
	require.Equal(t, current.Attachment.ID, unchanged.Attachment.ID)

	// Exercise the two download guards independently, even if a file still
	// looks current by its publication and replacement timestamps alone.
	link := files + fmt.Sprint(current.Attachment.ID)
	execSQL(t, db, "UPDATE sources_invoices SET rework_needs_number=true WHERE id=1")
	quiet()
	require.Equal(t, http.StatusNotFound, request(owner, "GET", link, "").Code)
	execSQL(t, db, `UPDATE sources_invoices SET rework_needs_number=false WHERE id=1;
		UPDATE sources_invoice_attachments SET archived_rework_id=i.rework_id
		FROM sources_invoices i WHERE invoice_id=i.id AND i.id=1 AND replaced_at IS NULL`)
	quiet()
	require.Equal(t, http.StatusNotFound, request(owner, "GET", link, "").Code)
}
