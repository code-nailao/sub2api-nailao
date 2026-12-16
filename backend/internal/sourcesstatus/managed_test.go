package sourcesstatus

import (
	"database/sql"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

const (
	managedPage = `{"id":"a","name":"A","group":"global","platform":"","url":"https://a.invalid/page","feed":"/api/v2/status.json","enabled":true}`
	document    = `{"enabled":true,"items":[` + managedPage + `],"revision":"one"}`
)

func managed(t *testing.T, db *sql.DB, path string) *Handler {
	t.Helper()
	h := NewManaged(db, path)
	h.client.Transport = transportFunc(func(*http.Request) (*http.Response, error) {
		t.Error("unexpected outbound request")
		return nil, errors.New("unexpected request")
	})
	return h
}

func admin(h *Handler, method, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(method, "/admin/official-status", strings.NewReader(body))
	c.Request.Header.Set("Content-Type", "application/json")
	if method == http.MethodGet {
		h.GetConfig(c)
	} else {
		h.PutConfig(c)
	}
	return w
}

func adminConfig(t *testing.T, w *httptest.ResponseRecorder) config {
	t.Helper()
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	var result struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    config `json:"data"`
	}
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &result, json.RejectUnknownMembers(true)))
	require.Zero(t, result.Code)
	require.NotEmpty(t, result.Data.Revision)
	require.NotNil(t, result.Data.Enabled)
	require.NotNil(t, result.Data.Items)
	return result.Data
}

func mockHandler(t *testing.T, path string) (*Handler, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, mock.ExpectationsWereMet())
		_ = db.Close()
	})
	return managed(t, db, path), mock
}

func expectSetting(mock sqlmock.Sqlmock, data string) {
	mock.ExpectQuery("SELECT value FROM settings").WithArgs(settingKey).
		WillReturnRows(sqlmock.NewRows([]string{"value"}).AddRow(data))
}

func TestPutRequiresCompleteConfig(t *testing.T) {
	h := managed(t, nil, "")
	replace := func(old, next string) string { return strings.Replace(document, old, next, 1) }
	for name, raw := range map[string]string{
		"not object": "[]", "empty": "", "null": "null", "trailing": document + "{}",
		"large":                 document + strings.Repeat(" ", maxBytes),
		"invalid utf8":          replace(`"A"`, "\"\xff\""),
		"missing revision":      replace(`,"revision":"one"`, ""),
		"empty revision":        replace(`"one"`, `""`),
		"long revision":         replace("one", strings.Repeat("a", 65)),
		"missing enabled":       replace(`"enabled":true,`, ""),
		"null enabled":          replace("true", "null"),
		"string enabled":        replace("true", `"true"`),
		"missing items":         `{"enabled":false,"revision":"one"}`,
		"null items":            replace("["+managedPage+"]", "null"),
		"null row":              replace(managedPage, "null"),
		"missing row enabled":   replace(`,"enabled":true`, ""),
		"null row enabled":      replace(`,"enabled":true`, `,"enabled":null`),
		"unknown row key":       replace(`"name":`, `"other":1,"name":`),
		"unknown key":           replace(`"items":`, `"other":1,"items":`),
		"wrong case":            replace(`"id"`, `"ID"`),
		"duplicate key":         replace(`"items":`, `"items":[],"items":`),
		"duplicate row key":     replace(`"id":`, `"\u0069d":"b","id":`),
		"duplicate disabled ID": replace(managedPage, managedPage+","+strings.Replace(managedPage, "true", "false", 1)),
		"empty ID":              replace(`"a"`, `""`),
		"uppercase ID":          replace(`"a"`, `"Abc"`),
		"punctuation ID":        replace(`"a"`, `"a.b"`),
		"long ID":               replace(`"a"`, `"`+strings.Repeat("b", 65)+`"`),
		"blank name":            replace(`"A"`, `"   "`),
		"long name":             replace(`"A"`, `"`+strings.Repeat("名", maxName+1)+`"`),
		"control":               replace(`"A"`, `"A\nB"`),
		"invalid group":         replace("global", "other"),
		"missing platform":      replace(`"platform":"",`, ""),
		"null platform":         replace(`"platform":""`, `"platform":null`),
		"invalid platform":      replace(`"platform":""`, `"platform":"Alpha"`),
		"missing feed":          replace(`"feed":"/api/v2/status.json",`, ""),
		"null feed":             replace(`"`+feedPath+`"`, "null"),
		"absolute feed":         replace(feedPath, "https://a.invalid"+feedPath),
		"custom path":           replace(feedPath, "/other"),
		"query":                 replace(feedPath, feedPath+"?other"),
		"fragment":              replace(feedPath, feedPath+"#other"),
		"disabled invalid":      strings.ReplaceAll(replace(feedPath, "//other.invalid"), "true", "false"),
		"long url":              replace("page", strings.Repeat("a", maxURL)),
		"local":                 replace("a.invalid", "a.local"),
		"internal":              replace("a.invalid", "a.internal"),
		"loopback":              replace("a.invalid", "a.localhost"),
	} {
		t.Run(name, func(t *testing.T) {
			w := admin(h, "PUT", raw)
			require.Equal(t, http.StatusBadRequest, w.Code)
			require.NotContains(t, w.Body.String(), "invalid/page")
		})
	}
}

func TestManagedLimits(t *testing.T) {
	items := make([]string, maxPages+1)
	for i := range items {
		id := fmt.Sprintf("page_%059d", i)
		items[i] = strings.Replace(managedPage, `"a"`, `"`+id+`"`, 1)
	}
	items[0] = strings.Replace(managedPage, `"a"`, `"f2020854-8a31-4a20-a683-7be8bac4861b"`, 1)
	items[0] = strings.Replace(items[0], `"A"`, `"`+strings.Repeat("名", maxName)+`"`, 1)
	items[0] = strings.Replace(items[0], "/page", "/"+strings.Repeat("a", maxURL-len("https://a.invalid/")), 1)
	raw := strings.Replace(document, managedPage, strings.Join(items[:maxPages], ","), 1)
	_, err := decodeConfig([]byte(raw + strings.Repeat(" ", maxBytes-len(raw))))
	require.NoError(t, err)
	tooMany := strings.Replace(document, managedPage, strings.Join(items, ","), 1)
	require.Equal(t, 400, admin(managed(t, nil, ""), "PUT", tooMany).Code)
}

func TestManagedReadFailures(t *testing.T) {
	path := filepath.Join(t.TempDir(), "catalog.json")
	require.NoError(t, os.WriteFile(path, []byte("["+onePage+"]"), 0600))
	h, mock := mockHandler(t, path)
	private := errors.New("private failure")
	mock.ExpectQuery("SELECT").WillReturnError(private)
	w := admin(h, "GET", "")
	require.Equal(t, 503, w.Code)
	require.NotContains(t, w.Body.String(), "private")

	// Once stored, a corrupt row or read error must not revive a private file
	// or return the last successfully cached catalog.
	expectSetting(mock, document)
	require.Contains(t, list(h, "?catalog=1"), `"state":"unknown"`)
	mock.ExpectQuery("SELECT").WillReturnError(private)
	require.Contains(t, list(h, ""), `"code":503`)
	for _, raw := range []string{"", "null", document + "{}", strings.Replace(document, feedPath, "/other", 1)} {
		expectSetting(mock, raw)
		require.Equal(t, 503, admin(h, "GET", "").Code)
		expectSetting(mock, raw)
		require.Equal(t, 503, admin(h, "PUT", document).Code)
		expectSetting(mock, raw)
		require.Contains(t, list(h, "?catalog=1"), `"code":503`)
	}
	mock.ExpectQuery("SELECT").WillReturnError(sql.ErrNoRows)
	mock.ExpectExec("INSERT").WillReturnError(private)
	require.Equal(t, 503, admin(h, "GET", "").Code)
	require.NoError(t, os.WriteFile(path, []byte("null"), 0600))
	mock.ExpectQuery("SELECT").WillReturnError(sql.ErrNoRows)
	require.Equal(t, 503, admin(h, "GET", "").Code)
}

func TestManagedSaveConflictsAndErrors(t *testing.T) {
	h, mock := mockHandler(t, "")
	mock.ExpectQuery("SELECT").WillReturnError(sql.ErrNoRows)
	require.Equal(t, 409, admin(h, "PUT", document).Code)
	expectSetting(mock, strings.Replace(document, "one", "two", 1))
	require.Equal(t, 409, admin(h, "PUT", document).Code)
	write := func() *sqlmock.ExpectedExec {
		expectSetting(mock, document)
		return mock.ExpectExec("UPDATE settings").WithArgs(settingKey, sqlmock.AnyArg(), document)
	}
	write().WillReturnResult(sqlmock.NewResult(0, 0))
	require.Equal(t, 409, admin(h, "PUT", document).Code)
	private := errors.New("private failure")
	mock.ExpectQuery("SELECT").WillReturnError(private)
	require.Equal(t, 503, admin(h, "PUT", document).Code)
	write().WillReturnError(private)
	w := admin(h, "PUT", document)
	require.Equal(t, 503, w.Code)
	require.NotContains(t, w.Body.String(), "private")
	write().WillReturnResult(sqlmock.NewErrorResult(private))
	require.Equal(t, 503, admin(h, "PUT", document).Code)
	write().WillReturnResult(sqlmock.NewResult(0, 1))
	require.NotEqual(t, "one", adminConfig(t, admin(h, "PUT", document)).Revision)
}

func TestManagedRefreshIsolatedByVersion(t *testing.T) {
	h, mock := mockHandler(t, "")
	next := strings.NewReplacer("a.invalid", "b.invalid", `"one"`, `"two"`).Replace(document)
	expectSetting(mock, document)
	expectSetting(mock, next)
	expectSetting(mock, next)
	started, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	h.client.Transport = transportFunc(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		if r.Method != "GET" || r.URL.RequestURI() != feedPath || r.Header.Get("Cookie") != "" {
			t.Error("only standard status requests are permitted")
		}
		switch r.URL.Host {
		case "a.invalid":
			close(started)
			select {
			case <-release:
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
		case "b.invalid":
		default:
			t.Error("unexpected host")
		}
		return reply(200, green), nil
	})
	old := make(chan string, 1)
	go func() { old <- list(h, "") }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("first refresh did not start")
	}
	current := list(h, "?url=https://other.invalid&feed=/other")
	close(release)
	require.Contains(t, <-old, "a.invalid")
	require.Contains(t, current, "b.invalid")
	require.Contains(t, current, `"operational"`)
	require.NotContains(t, current, "revision")
	require.NotContains(t, current, "feed")
	require.NotContains(t, current, "enabled")
	require.JSONEq(t, current, list(h, ""))
	require.EqualValues(t, 2, calls.Load())
}

func TestOverlappingVersionsShareCheckLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := managed(t, nil, "")
		var active, calls atomic.Int32
		h.client.Transport = transportFunc(func(*http.Request) (*http.Response, error) {
			if active.Add(1) > 4 {
				t.Error("versions exceeded the shared check limit")
			}
			defer active.Add(-1)
			calls.Add(1)
			time.Sleep(time.Second)
			return reply(200, green), nil
		})
		var rows []string
		for i := range 4 {
			rows = append(rows, strings.NewReplacer(`"a"`, fmt.Sprintf(`"%d"`, i),
				"a.invalid", fmt.Sprintf("s%d.invalid", i)).Replace(managedPage))
		}
		cfg, err := decodeConfig([]byte(strings.Replace(document, managedPage, strings.Join(rows, ","), 1)))
		require.NoError(t, err)
		var wg sync.WaitGroup
		for _, version := range []string{"one", "two"} {
			v := newListing(version, cfg.Items)
			wg.Go(func() { h.snapshot(v) })
		}
		wg.Wait()
		require.EqualValues(t, 8, calls.Load())
	})
}
