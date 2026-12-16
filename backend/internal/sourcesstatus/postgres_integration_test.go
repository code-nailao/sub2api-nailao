//go:build integration

package sourcesstatus

import (
	"database/sql"
	"encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	_ "github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

// Test-owned foreground child only. No application DSN, service or TCP listener.
func statusPostgres(t *testing.T) (*sql.DB, *sql.DB) {
	t.Helper()
	bin, err := exec.Command("pg_config", "--bindir").Output()
	require.NoError(t, err)
	// Keep the Unix socket path short on macOS.
	root, err := os.MkdirTemp("/tmp", "status-pg-")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, os.RemoveAll(root)) })
	data := filepath.Join(root, "data")
	cmd := func(name string, args ...string) *exec.Cmd {
		c := exec.Command(filepath.Join(strings.TrimSpace(string(bin)), name), args...)
		c.Env = []string{"LC_ALL=C", "PATH=" + os.Getenv("PATH"), "HOME=" + root}
		return c
	}
	require.NoError(t, cmd("initdb", "-D", data, "-U", "status_test", "--no-sync",
		"--auth-local=trust", "--auth-host=reject", "--no-locale", "-E", "UTF8").Run())
	pg := cmd("postgres", "-D", data, "-F", "-h", "", "-k", root)
	require.NoError(t, pg.Start())
	t.Cleanup(func() {
		require.NoError(t, pg.Process.Signal(os.Interrupt))
		require.NoError(t, pg.Wait())
	})
	t.Setenv("PGPASSFILE", os.DevNull)
	open := func() *sql.DB {
		db, err := sql.Open("postgres", "host="+root+" dbname=postgres user=status_test sslmode=disable statement_timeout=5000")
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, db.Close()) })
		return db
	}
	db := open()
	require.Eventually(t, func() bool { return db.Ping() == nil }, 10*time.Second, 20*time.Millisecond)
	// No timestamp default, so a missing updated_at in an INSERT is observable.
	_, err = db.Exec(`CREATE TABLE settings (
		id BIGSERIAL PRIMARY KEY, key VARCHAR(100) NOT NULL UNIQUE,
		value TEXT NOT NULL, updated_at TIMESTAMPTZ NOT NULL
	);
	INSERT INTO settings (key, value, updated_at) VALUES ('unrelated', 'untouched', 'epoch')`)
	require.NoError(t, err)
	return db, open()
}

func TestManagedPostgresFirstSave(t *testing.T) {
	db, peer := statusPostgres(t)
	first, second := managed(t, db, ""), managed(t, peer, "")
	initial := adminConfig(t, admin(first, "GET", ""))
	require.False(t, *initial.Enabled)
	require.Empty(t, initial.Items)
	require.Equal(t, initial, adminConfig(t, admin(second, "GET", "")))
	require.JSONEq(t, empty, list(first, ""))

	results := make(chan *httptest.ResponseRecorder, 2)
	for _, h := range []*Handler{first, second} {
		go func() {
			body := strings.Replace(document, `"one"`, `"`+initial.Revision+`"`, 1)
			results <- admin(h, "PUT", body)
		}()
	}
	a, b := <-results, <-results
	require.ElementsMatch(t, []int{200, 409}, []int{a.Code, b.Code})
	require.NotEqual(t, initial.Revision, adminConfig(t, admin(first, "GET", "")).Revision)
	require.Contains(t, list(second, "?catalog=1"), "a.invalid")
}

func TestManagedPostgres(t *testing.T) {
	db, peer := statusPostgres(t)
	// Reading from a peer without the file must leave initialization possible.
	withoutFile := managed(t, peer, "")
	require.JSONEq(t, empty, list(withoutFile, ""))
	beforeSeed := adminConfig(t, admin(withoutFile, "GET", ""))
	path := filepath.Join(t.TempDir(), "catalog.json")
	legacy := strings.Replace(onePage, feedPath, "https://A.invalid"+feedPath, 1)
	require.NoError(t, os.WriteFile(path, []byte(`[`+legacy+`,
		{"id":"b","name":"B","group":"regional","url":"https://b.invalid"},
		{"id":"c","name":"C","group":"gateway","url":"https://c.invalid","feed":"https://other.invalid/api/v2/status.json"}
	]`), 0600))
	first, second := managed(t, db, path), managed(t, peer, path)
	instances := []*Handler{first, second}
	var calls atomic.Int32
	for _, h := range instances {
		h.client.Transport = transportFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.String() != "https://a.invalid"+feedPath || r.Method != "GET" {
				t.Error("unexpected request destination")
			}
			calls.Add(1)
			return reply(200, green), nil
		})
	}

	// All concurrent readers must see the same persisted seed.
	results := make(chan *httptest.ResponseRecorder, 8)
	for i := range cap(results) {
		go func() { results <- admin(instances[i%2], "GET", "") }()
	}
	seed := adminConfig(t, <-results)
	for range cap(results) - 1 {
		require.Equal(t, seed, adminConfig(t, <-results))
	}
	require.True(t, *seed.Enabled)
	require.Len(t, seed.Items, 3)
	require.Equal(t, feedPath, *seed.Items[0].Feed)
	require.Empty(t, *seed.Items[1].Platform)
	require.Empty(t, *seed.Items[1].Feed)
	require.Empty(t, *seed.Items[2].Feed)
	require.Zero(t, calls.Load())
	stale, err := json.Marshal(beforeSeed)
	require.NoError(t, err)
	require.Equal(t, 409, admin(withoutFile, "PUT", string(stale)).Code)
	require.NoError(t, os.WriteFile(path, []byte("invalid"), 0600))
	require.Equal(t, seed, adminConfig(t, admin(first, "GET", "")))
	for _, h := range instances {
		require.Contains(t, list(h, "?catalog=1"), `"state":"unknown"`)
		require.Contains(t, list(h, ""), `"state":"operational"`)
	}
	require.EqualValues(t, 2, calls.Load())

	// Race full replacements from independent connection pools.
	_, err = db.Exec("UPDATE settings SET updated_at = 'epoch' WHERE key = $1", settingKey)
	require.NoError(t, err)
	encode := func(cfg config) string {
		t.Helper()
		data, err := json.Marshal(cfg)
		require.NoError(t, err)
		return string(data)
	}
	next := seed
	next.Items = []configItem{seed.Items[1], seed.Items[0], seed.Items[2]}
	next.Items[2].Enabled = new(false)
	next.Items[2].Feed = new(feedPath)
	start := make(chan struct{})
	for i := range cap(results) {
		next.Items[1].Name = fmt.Sprintf("Edited %d", i)
		body := encode(next)
		go func() {
			<-start
			results <- admin(instances[i%2], "PUT", body)
		}()
	}
	close(start)
	var saved config
	for range cap(results) {
		w := <-results
		if w.Code == http.StatusConflict {
			continue
		}
		require.Empty(t, saved.Revision, "multiple writers won")
		saved = adminConfig(t, w)
	}
	require.NotEmpty(t, saved.Revision)
	require.NotEqual(t, seed.Revision, saved.Revision)
	require.Equal(t, 409, admin(first, "PUT", encode(seed)).Code)
	var updated bool
	require.NoError(t, db.QueryRow("SELECT updated_at > 'epoch' FROM settings WHERE key = $1", settingKey).Scan(&updated))
	require.True(t, updated)
	for _, h := range instances {
		require.Equal(t, saved, adminConfig(t, admin(h, "GET", "")))
		require.JSONEq(t, `{"code":0,"message":"success","data":{"items":[
			{"id":"b","name":"B","group":"regional","platform":"","url":"https://b.invalid","state":"link"},
			{"id":"a","name":"`+saved.Items[1].Name+`","group":"global","platform":"alpha","url":"https://a.invalid/page","state":"unknown"}
		]}}`, list(h, "?catalog=1"))
		require.Contains(t, list(h, ""), saved.Items[1].Name)
		require.Contains(t, list(h, ""), `"operational"`)
	}
	require.EqualValues(t, 4, calls.Load())

	// Even identical writes advance the revision. Clearing or disabling the
	// directory must survive a restart with a valid legacy file still present.
	same := adminConfig(t, admin(first, "PUT", encode(saved)))
	require.NotEqual(t, saved.Revision, same.Revision)
	require.Equal(t, saved.Items, same.Items)
	same.Enabled = new(false)
	off := adminConfig(t, admin(second, "PUT", encode(same)))
	require.Equal(t, saved.Items, off.Items)
	require.JSONEq(t, empty, list(first, ""))
	require.JSONEq(t, empty, list(second, "?catalog=1"))
	require.NoError(t, os.WriteFile(path, []byte("["+onePage+"]"), 0600))
	restarted := managed(t, db, path)
	require.Equal(t, off, adminConfig(t, admin(restarted, "GET", "")))
	off.Enabled, off.Items = new(true), []configItem{}
	cleared := adminConfig(t, admin(restarted, "PUT", encode(off)))
	require.Empty(t, cleared.Items)
	require.JSONEq(t, empty, list(first, ""))
	require.JSONEq(t, empty, list(managed(t, peer, path), ""))
	require.EqualValues(t, 4, calls.Load())
	var unchanged bool
	require.NoError(t, db.QueryRow(`SELECT value = 'untouched' AND updated_at = 'epoch'
		FROM settings WHERE key = 'unrelated'`).Scan(&unchanged))
	require.True(t, unchanged)
}
