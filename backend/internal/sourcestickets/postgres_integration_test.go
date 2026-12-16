//go:build integration

package sourcestickets

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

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
	_, err = db.Exec(`CREATE TABLE users (id BIGINT PRIMARY KEY);
		INSERT INTO users SELECT generate_series(1, 4)`)
	require.NoError(t, err)
	migration, err := migrations.FS.ReadFile("280_sources_tickets.sql")
	require.NoError(t, err)
	for range 2 {
		_, err := db.Exec(string(migration))
		require.NoError(t, err)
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
	require.Equal(t, []ticket{first}, page(owner, "/tickets").Items)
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
	require.Zero(t, call[ticketPage](t, user, "GET", "/tickets", "").Total)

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
