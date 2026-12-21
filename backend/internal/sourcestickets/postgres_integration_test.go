//go:build integration

package sourcestickets

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/migrations"
	_ "github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

// Start a fresh cluster on a private Unix socket. Never take a DSN or
// credentials from the application, a developer database or the environment.
func ticketDatabase(t *testing.T) *sql.DB {
	t.Helper()
	bin := ""
	if _, err := exec.LookPath("initdb"); err != nil {
		out, err := exec.Command("pg_config", "--bindir").Output()
		require.NoError(t, err, "integration requires local PostgreSQL server binaries")
		bin = strings.TrimSpace(string(out))
	}
	// macOS test temp paths can exceed the Unix socket path limit.
	dir, err := os.MkdirTemp("/tmp", "tickets-pg-")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, os.RemoveAll(dir)) })
	data := filepath.Join(dir, "data")
	run := func(name string, args ...string) {
		t.Helper()
		cmd := exec.Command(filepath.Join(bin, name), args...)
		cmd.Env = []string{"LC_ALL=C", "PATH=" + os.Getenv("PATH")}
		require.NoError(t, cmd.Run(), name)
	}
	run("initdb", "-D", data, "--auth-local=trust", "--auth-host=reject", "--no-sync",
		"--encoding=UTF8", "--no-locale", "-U", "postgres")
	run("pg_ctl", "start", "-D", data, "-l", filepath.Join(dir, "log"), "-w",
		"-o", "-F -c listen_addresses='' -k "+dir)
	t.Cleanup(func() { run("pg_ctl", "stop", "-D", data, "-m", "immediate", "-w") })

	db, err := sql.Open("postgres", "host="+dir+" user=postgres dbname=postgres sslmode=disable")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	_, err = db.Exec(`CREATE TABLE users (id BIGINT PRIMARY KEY, username TEXT NOT NULL DEFAULT '',
			email TEXT NOT NULL DEFAULT '', deleted_at TIMESTAMPTZ);
		CREATE TABLE settings (key VARCHAR(100) NOT NULL UNIQUE, value TEXT NOT NULL);
		INSERT INTO users (id) SELECT generate_series(1, 4)`)
	require.NoError(t, err)
	for _, name := range []string{"280_sources_tickets.sql", "287_sources_ticket_files.sql"} {
		migration, err := migrations.FS.ReadFile(name)
		require.NoError(t, err)
		for range 2 {
			_, err := db.Exec(string(migration))
			require.NoError(t, err)
		}
	}
	return db
}

func call[T any](t *testing.T, r http.Handler, method, path, body string) T {
	t.Helper()
	rec := request(r, method, path, body)
	require.Equal(t, http.StatusOK, rec.Code, "%s %s", method, path)
	var envelope struct {
		Code int `json:"code"`
		Data *T  `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &envelope))
	require.Zero(t, envelope.Code)
	require.NotNil(t, envelope.Data)
	return *envelope.Data
}

func TestTicketsPostgres(t *testing.T) {
	db := ticketDatabase(t)
	h := New(db)
	owner, other := routes(h, 1, domain.RoleUser), routes(h, 2, domain.RoleUser)
	admin, coworker := routes(h, 3, domain.RoleAdmin), routes(h, 4, domain.RoleAdmin)

	first := call[ticket](t, owner, "POST", "/tickets",
		`{"title":" 合成标题 ","category":"api","body":"公开内容Alpha"}`)
	require.Positive(t, first.ID)
	require.Equal(t, int64(1), first.UserID)
	require.Equal(t, "合成标题", first.Title)
	require.Equal(t, "api", first.Category)
	require.Equal(t, "open", first.Status)
	require.Nil(t, first.AssigneeID)
	require.False(t, first.Unread)
	require.False(t, first.CreatedAt.IsZero())
	require.Equal(t, first.CreatedAt, first.UpdatedAt)
	userPath := fmt.Sprintf("/tickets/%d", first.ID)
	adminPath := "/admin" + userPath
	detail := func(r http.Handler, path string) ticketDetail {
		t.Helper()
		return call[ticketDetail](t, r, "GET", path, "")
	}
	page := func(r http.Handler, path string) ticketPage {
		t.Helper()
		return call[ticketPage](t, r, "GET", path, "")
	}
	before := detail(owner, userPath)
	require.Equal(t, first, before.ticket)
	require.Len(t, before.Messages, 1)
	require.Equal(t, first.UserID, before.Messages[0].AuthorID)
	require.False(t, before.Messages[0].IsStaff)
	require.False(t, before.Messages[0].Internal)
	require.Equal(t, "公开内容Alpha", before.Messages[0].Body)

	for _, tc := range []struct{ method, suffix, body string }{
		{"GET", "", ""}, {"POST", "/read", ""}, {"POST", "/messages", `{"body":"other"}`},
		{"PATCH", "", `{"status":"closed"}`},
	} {
		require.Equal(t, 404, request(other, tc.method, userPath+tc.suffix, tc.body).Code)
	}
	require.Empty(t, page(other, "/tickets?scope=all&q=alpha").Items)
	require.Empty(t, page(admin, "/tickets").Items)
	require.Equal(t, 403, request(owner, "PATCH", userPath, `{"status":"resolved"}`).Code)
	require.Equal(t, 403, request(owner, "POST", userPath+"/messages", `{"body":"x","internal":true}`).Code)

	require.True(t, detail(admin, adminPath).Unread)
	call[struct{}](t, admin, "POST", adminPath+"/messages", `{"body":"privateMarker","internal":true}`)
	require.Equal(t, before, detail(owner, userPath))
	require.Equal(t, []ticketListItem{{ticket: first}}, page(owner, "/tickets").Items)
	require.Zero(t, page(owner, "/tickets?q=privateMarker").Total)
	internal := detail(admin, adminPath)
	require.True(t, internal.Unread)
	require.Len(t, internal.Messages, 2)
	note := internal.Messages[1]
	require.True(t, note.Internal && note.IsStaff)
	require.Equal(t, int64(3), note.AuthorID)
	require.Equal(t, "privateMarker", note.Body)
	for range 2 {
		call[struct{}](t, admin, "POST", adminPath+"/read", "")
	}
	require.False(t, detail(admin, adminPath).Unread)
	require.True(t, detail(coworker, adminPath).Unread)

	require.Equal(t, int64(1), page(admin, "/admin/tickets?scope=unassigned").Total)
	call[struct{}](t, admin, "PATCH", adminPath, `{"assignee_id":3}`)
	assigned := detail(owner, userPath)
	require.Equal(t, "active", assigned.Status)
	require.Equal(t, int64(3), *assigned.AssigneeID)
	require.Equal(t, int64(1), page(admin, "/admin/tickets?scope=mine&status=active").Total)
	require.Zero(t, page(coworker, "/admin/tickets?scope=mine").Total)
	call[struct{}](t, admin, "PATCH", adminPath, `{"assignee_id":0}`)
	require.Nil(t, detail(admin, adminPath).AssigneeID)
	require.Equal(t, "open", detail(owner, userPath).Status)

	call[struct{}](t, admin, "POST", adminPath+"/messages", `{"body":"公开回复"}`)
	replied := detail(owner, userPath)
	require.Equal(t, "waiting", replied.Status)
	require.True(t, replied.Unread)
	require.Equal(t, int64(3), *replied.AssigneeID)
	require.Len(t, replied.Messages, 2)
	require.True(t, replied.Messages[1].IsStaff)
	require.False(t, replied.Messages[1].Internal)
	require.Equal(t, "公开回复", replied.Messages[1].Body)
	require.True(t, page(owner, "/tickets").Items[0].Unread)
	call[struct{}](t, owner, "POST", userPath+"/read", "")
	require.False(t, detail(owner, userPath).Unread)
	call[struct{}](t, owner, "POST", userPath+"/messages", `{"body":"补充"}`)
	require.True(t, detail(admin, adminPath).Unread)
	require.Equal(t, "active", detail(owner, userPath).Status)

	call[struct{}](t, admin, "PATCH", adminPath, `{"status":"resolved"}`)
	require.Equal(t, "resolved", detail(owner, userPath).Status)
	call[struct{}](t, owner, "PATCH", userPath, `{"status":"closed"}`)
	require.Zero(t, page(admin, "/admin/tickets?scope=mine").Total)
	require.Equal(t, 409, request(owner, "POST", userPath+"/messages", `{"body":"x"}`).Code)
	require.Equal(t, 409, request(admin, "POST", adminPath+"/messages", `{"body":"x"}`).Code)
	call[struct{}](t, owner, "PATCH", userPath, `{"status":"open"}`)
	require.Equal(t, "active", detail(owner, userPath).Status)
	call[struct{}](t, admin, "PATCH", adminPath, `{"status":"closed","assignee_id":0}`)
	call[struct{}](t, owner, "PATCH", userPath, `{"status":"open"}`)
	require.Equal(t, "open", detail(owner, userPath).Status)

	second := call[ticket](t, other, "POST", "/tickets",
		`{"title":"合成标题二","category":"feedback","body":"另一条合成内容"}`)
	require.Equal(t, "other", second.Category)
	require.Equal(t, int64(1), page(owner, "/tickets").Quota.Used, "replies and reopens never consume quota")
	require.Equal(t, int64(1), page(owner, "/tickets?scope=mine").Total)
	require.Equal(t, int64(1), page(admin, "/admin/tickets?q=AlPhA&category=api&status=open").Total)
	require.Zero(t, page(owner, "/tickets?q=%25").Total)
	require.Zero(t, page(admin, "/admin/tickets?category=feedback&q=Alpha").Total)
	p := page(admin, "/admin/tickets?page=1&page_size=1")
	require.Equal(t, int64(2), p.Total)
	require.Len(t, p.Items, 1)
	require.Equal(t, second.ID, p.Items[0].ID)
	p = page(admin, "/admin/tickets?page=3&page_size=1")
	require.Equal(t, int64(2), p.Total)
	require.NotNil(t, p.Items)
	require.Empty(t, p.Items)
}

func TestTicketRequesterPostgres(t *testing.T) {
	db := ticketDatabase(t)
	h := New(db)
	owner, admin := routes(h, 2, domain.RoleUser), routes(h, 3, domain.RoleAdmin)
	_, err := db.Exec(`UPDATE users SET username='合成样本Ab%_', email='Fixture@Example.invalid' WHERE id=2`)
	require.NoError(t, err)

	// Check the wire response so even a null requester outside the inbox fails.
	for _, tc := range []struct {
		router             http.Handler
		method, path, body string
	}{
		{owner, "POST", "/tickets", `{"title":"SubjectMarker","category":"api","body":"PublicMarker"}`},
		{admin, "POST", "/admin/tickets/1/messages", `{"body":"InternalMarker","internal":true}`},
		{admin, "POST", "/admin/tickets/1/messages", `{"body":"合成回复"}`},
		{owner, "POST", "/tickets/1/messages", `{"body":"合成补充"}`},
		{owner, "GET", "/tickets/1", ""},
		{admin, "GET", "/admin/tickets/1", ""},
	} {
		data := call[map[string]json.RawMessage](t, tc.router, tc.method, tc.path, tc.body)
		require.NotContains(t, data, "requester")
	}

	// Ticket #2 belongs to another user. User 12 must not match ID 2.
	_, err = db.Exec(`INSERT INTO users (id) VALUES (12);
		INSERT INTO sources_tickets (user_id, title, category) VALUES
		(1, '合成工单', 'api'), (2, '合成工单', 'other'), (12, '合成工单99999999999999999999', 'api')`)
	require.NoError(t, err)
	type item map[string]json.RawMessage
	list := func(r http.Handler, path string, total int64, ids ...int64) []item {
		t.Helper()
		p := call[struct {
			Items []item `json:"items"`
			Total int64  `json:"total"`
		}](t, r, "GET", path, "")
		require.Equal(t, total, p.Total, path)
		require.Len(t, p.Items, len(ids), path)
		for i, id := range ids {
			require.Equal(t, fmt.Sprint(id), string(p.Items[i]["id"]), path)
		}
		return p.Items
	}
	require.Equal(t, http.StatusForbidden, request(owner, "GET", "/admin/tickets", "").Code)
	for _, r := range []http.Handler{owner, routes(h, 2, domain.RoleAdmin)} {
		for _, row := range list(r, "/tickets", 2, 3, 1) {
			require.NotContains(t, row, "requester")
		}
		for _, q := range []string{"fixture@", "样本", "2", "UID:2"} {
			list(r, "/tickets?q="+q, 0)
		}
	}

	const inbox = "/admin/tickets"
	rows := list(admin, inbox, 4, 4, 3, 2, 1)
	require.Equal(t, "2", string(rows[1]["user_id"]))
	require.JSONEq(t, `{"username":"合成样本Ab%_","email":"Fixture@Example.invalid"}`, string(rows[1]["requester"]))
	for _, q := range []string{"TURE@eX", "样本aB", "%25", "_", "UID:2"} {
		list(admin, inbox+"?q="+q, 2, 3, 1)
	}
	list(admin, inbox+"?q=2", 3, 3, 2, 1)
	list(admin, inbox+"?q=2&page_size=1&page=2", 3, 2)
	list(admin, inbox+"?q=99999999999999999999", 1, 4)
	list(admin, inbox+"?q=%232", 1, 2)
	list(admin, inbox+"?q=subjectmarker", 1, 1)
	list(admin, inbox+"?q=publicmarker", 1, 1)
	list(admin, inbox+"?q=internalmarker", 0)
	list(admin, inbox+"?q=fixture&scope=mine&category=api&status=active", 1, 1)
	list(admin, inbox+"?q=uid:2&scope=unassigned", 1, 3)
	list(admin, inbox+"?q=fixture&page_size=1&page=2", 2, 1)
	list(admin, inbox+"?q=fixture&page_size=1&page=3", 2)

	_, err = db.Exec("UPDATE users SET deleted_at=now() WHERE id=2")
	require.NoError(t, err)
	list(admin, inbox+"?q=fixture", 0)
	list(admin, inbox+"?q=样本", 0)
	list(admin, inbox+"?q=publicmarker", 1, 1)
	rows = list(admin, inbox, 4, 4, 3, 2, 1)
	require.Contains(t, rows[0], "requester")
	require.NotContains(t, rows[1], "requester")
	for _, row := range list(admin, inbox+"?q=UID:2", 2, 3, 1) {
		require.Equal(t, "2", string(row["user_id"]))
		require.NotContains(t, row, "requester")
	}
}

func TestTicketAtomicWritesPostgres(t *testing.T) {
	db := ticketDatabase(t)
	h := New(db)
	user, admin := routes(h, 1, domain.RoleUser), routes(h, 3, domain.RoleAdmin)
	// Force only the second write of create/reply to fail, after the ticket insert/update.
	_, err := db.Exec("ALTER TABLE sources_ticket_messages ADD CHECK (body <> 'rejectMarker')")
	require.NoError(t, err)
	rec := request(user, "POST", "/tickets", `{"title":"合成标题","category":"usage","body":"rejectMarker"}`)
	require.Equal(t, http.StatusInternalServerError, rec.Code)
	require.NotContains(t, rec.Body.String(), "rejectMarker")
	empty := call[ticketPage](t, user, "GET", "/tickets", "")
	require.Zero(t, empty.Total)
	require.Zero(t, empty.Quota.Used)

	first := call[ticket](t, user, "POST", "/tickets", `{"title":"并发校验","category":"other","body":"合成内容"}`)
	path := fmt.Sprintf("/tickets/%d", first.ID)
	rec = request(admin, "POST", "/admin"+path+"/messages", `{"body":"rejectMarker"}`)
	require.Equal(t, http.StatusInternalServerError, rec.Code)
	require.NotContains(t, rec.Body.String(), "rejectMarker")
	require.Equal(t, first, call[ticketDetail](t, user, "GET", path, "").ticket)
	require.True(t, call[ticketDetail](t, admin, "GET", "/admin"+path, "").Unread)

	// Race owner replies against a close. Every accepted reply must persist
	// exactly once and no racing reply may implicitly reopen the ticket.
	const writers = 8
	start := make(chan struct{})
	results := make(chan int, writers)
	for range writers {
		go func() {
			<-start
			results <- request(user, "POST", path+"/messages", `{"body":"并发补充"}`).Code
		}()
	}
	close(start)
	call[struct{}](t, admin, "PATCH", "/admin"+path, `{"status":"closed"}`)
	accepted := 0
	for range writers {
		code := <-results
		require.Contains(t, []int{http.StatusOK, http.StatusConflict}, code)
		if code == http.StatusOK {
			accepted++
		}
	}
	after := call[ticketDetail](t, user, "GET", path, "")
	require.Equal(t, "closed", after.Status)
	require.True(t, after.Unread)
	require.Len(t, after.Messages, 1+accepted)
	for i := 1; i < len(after.Messages); i++ {
		require.Greater(t, after.Messages[i].ID, after.Messages[i-1].ID)
	}
}

func setDailyLimit(t *testing.T, db *sql.DB, value string) {
	t.Helper()
	_, err := db.Exec(`INSERT INTO settings (key, value) VALUES ('ticket_daily_limit', $1)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, value)
	require.NoError(t, err)
}

func requireDailyLimit(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	require.Equal(t, http.StatusConflict, rec.Code)
	var reply struct {
		Code   int    `json:"code"`
		Reason string `json:"reason"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &reply))
	require.Equal(t, http.StatusConflict, reply.Code)
	require.Equal(t, "TICKET_DAILY_LIMIT", reply.Reason)
}

func TestTicketDailyLimitConcurrentPostgres(t *testing.T) {
	db := ticketDatabase(t)
	user := routes(New(db), 1, domain.RoleUser)
	other := routes(New(db), 2, domain.RoleUser)
	const body = `{"title":"合成标题","category":"usage","body":"合成内容"}`
	const writers = 12
	start := make(chan struct{})
	results := make(chan *httptest.ResponseRecorder, writers)
	for range writers {
		go func() {
			<-start
			results <- request(user, "POST", "/tickets", body)
		}()
	}
	close(start)
	accepted := 0
	for range writers {
		rec := <-results
		if rec.Code == http.StatusOK {
			accepted++
		} else {
			requireDailyLimit(t, rec)
		}
	}
	require.Equal(t, 1, accepted)
	page := call[ticketPage](t, user, "GET", "/tickets", "")
	require.Equal(t, int64(1), page.Total)
	require.Equal(t, int64(1), page.Quota.Used)
	require.Equal(t, int64(1), page.Quota.Limit)
	require.Equal(t, "billing", call[ticket](t, other, "POST", "/tickets", body).Category)

	setDailyLimit(t, db, "2")
	call[ticket](t, user, "POST", "/tickets", body)
	requireDailyLimit(t, request(user, "POST", "/tickets", body))
	setDailyLimit(t, db, "0")
	call[ticket](t, user, "POST", "/tickets", body)
	page = call[ticketPage](t, user, "GET", "/tickets?q=absent", "")
	require.Zero(t, page.Quota.Limit)
	require.Equal(t, int64(3), page.Quota.Used)
	require.Equal(t, &ticketCounts{}, page.Counts)
	setDailyLimit(t, db, "1")
	requireDailyLimit(t, request(user, "POST", "/tickets", body))
	require.Equal(t, int64(3), call[ticketPage](t, user, "GET", "/tickets", "").Total)
}

func TestTicketQuotaBoundariesPostgres(t *testing.T) {
	db := ticketDatabase(t)
	user := routes(New(db), 1, domain.RoleUser)
	quota := func() ticketQuota {
		t.Helper()
		page := call[ticketPage](t, user, "GET", "/tickets", "")
		require.NotNil(t, page.Quota)
		return *page.Quota
	}
	var now time.Time
	require.NoError(t, db.QueryRow("SELECT clock_timestamp()").Scan(&now))
	zone := time.FixedZone("UTC+8", 8*60*60)
	year, month, day := now.In(zone).Date()
	start := time.Date(year, month, day, 0, 0, 0, 0, zone)
	end := start.AddDate(0, 0, 1)
	wire := call[struct {
		Quota struct {
			ResetsAt string `json:"resets_at"`
		} `json:"quota"`
	}](t, user, "GET", "/tickets", "")
	require.Equal(t, end.Format(time.RFC3339), wire.Quota.ResetsAt)
	insert := func(at time.Time) {
		t.Helper()
		_, err := db.Exec(`INSERT INTO sources_tickets (user_id, title, category, status, created_at)
			VALUES (1, '合成标题', 'api', 'closed', $1)`, at)
		require.NoError(t, err)
	}
	insert(start.Add(-time.Microsecond))
	insert(end)
	require.Zero(t, quota().Used)
	insert(start)
	require.Equal(t, int64(1), quota().Used)
	insert(end.Add(-time.Microsecond))
	require.Equal(t, int64(2), quota().Used)
	const body = `{"title":"合成标题","category":"api","body":"合成内容"}`
	requireDailyLimit(t, request(user, "POST", "/tickets", body))
	for _, raw := range []string{"", "-1", "101", "1.5", "invalid", "99999999999999999999"} {
		setDailyLimit(t, db, raw)
		require.Equal(t, int64(1), quota().Limit)
		requireDailyLimit(t, request(user, "POST", "/tickets", body))
	}
	setDailyLimit(t, db, "100")
	require.Equal(t, int64(100), quota().Limit)
	_, err := db.Exec(`INSERT INTO sources_tickets (user_id, title, category)
		SELECT 1, '合成标题', 'other' FROM generate_series(1, 97)`)
	require.NoError(t, err)
	call[ticket](t, user, "POST", "/tickets", body)
	require.Equal(t, int64(100), quota().Used)
	requireDailyLimit(t, request(user, "POST", "/tickets", body))
}

func TestTicketFilterCountsPostgres(t *testing.T) {
	db := ticketDatabase(t)
	h := New(db)
	user, admin := routes(h, 1, domain.RoleUser), routes(h, 3, domain.RoleAdmin)
	// Equal update times exercise the ID tiebreaker across pages. Include
	// historical categories without passing them through the create handler.
	_, err := db.Exec(`INSERT INTO sources_tickets (user_id, title, category, status, user_unread) VALUES
		(1, 'Marker', 'billing', 'open', false),
		(1, 'Marker', 'usage', 'resolved', true),
		(1, 'Marker', 'billing', 'closed', true),
		(1, '合成标题', 'usage', 'waiting', false),
		(1, '合成标题', 'billing', 'active', true),
		(1, 'Marker', 'feedback', 'closed', false),
		(1, 'Marker', 'other', 'active', true),
		(2, 'Marker', 'billing', 'open', true);
		INSERT INTO sources_ticket_messages (ticket_id, author_id, is_staff, internal, body) VALUES
		(4, 1, false, false, 'publicMarker'), (5, 3, true, true, 'internalMarker')`)
	require.NoError(t, err)
	const base = "/tickets?category=billing&q=mArKeR&page_size=1"
	counts := &ticketCounts{All: 4, Unread: 2, Open: 3, Closed: 1}
	for _, tc := range []struct {
		query     string
		total, id int64
	}{
		{"", 4, 4},
		{"&scope=open", 3, 4},
		{"&scope=open&page=2", 3, 2},
		{"&scope=open&page=3", 3, 1},
		{"&scope=open&page=4", 3, 0},
		{"&scope=unread", 2, 3},
		{"&scope=unread&page=2", 2, 2},
		{"&scope=unread&page=3", 2, 0},
		{"&status=closed", 1, 3},
		{"&status=resolved&scope=unread", 1, 2},
		{"&status=open", 1, 1},
		{"&status=closed&scope=open", 0, 0},
	} {
		page := call[ticketPage](t, user, "GET", base+tc.query, "")
		require.Equal(t, counts, page.Counts, tc.query)
		require.Equal(t, tc.total, page.Total, tc.query)
		require.Equal(t, int64(7), page.Quota.Used)
		if tc.id == 0 {
			require.Equal(t, []ticketListItem{}, page.Items)
			continue
		}
		require.Len(t, page.Items, 1)
		require.Equal(t, tc.id, page.Items[0].ID, tc.query)
		require.Equal(t, "billing", page.Items[0].Category)
	}
	call[struct{}](t, user, "POST", "/tickets/3/read", "")
	after := call[ticketPage](t, user, "GET", base+"&scope=unread", "")
	require.Equal(t, &ticketCounts{All: 4, Unread: 1, Open: 3, Closed: 1}, after.Counts)
	require.Equal(t, int64(1), after.Total)
	require.Equal(t, int64(2), after.Items[0].ID)

	for _, category := range []string{"other", "feedback"} {
		page := call[ticketPage](t, user, "GET", "/tickets?category="+category, "")
		require.Equal(t, &ticketCounts{All: 2, Unread: 1, Open: 1, Closed: 1}, page.Counts)
		require.Len(t, page.Items, 2)
		for _, item := range page.Items {
			require.Equal(t, "other", item.Category)
		}
	}
	require.Equal(t, "other", call[ticketDetail](t, user, "GET", "/tickets/6", "").Category)
	require.Equal(t, "billing", call[ticketDetail](t, admin, "GET", "/admin/tickets/2", "").Category)
	inbox := call[ticketPage](t, admin, "GET", "/admin/tickets?scope=unassigned&category=billing&q=marker", "")
	require.Nil(t, inbox.Quota)
	require.Nil(t, inbox.Counts)
	require.Equal(t, int64(4), inbox.Total)
}
