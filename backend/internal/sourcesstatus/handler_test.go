package sourcesstatus

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func reply(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

func configured(t *testing.T, config string) *Handler {
	t.Helper()
	path := filepath.Join(t.TempDir(), "catalog.json")
	require.NoError(t, os.WriteFile(path, []byte(config), 0600))
	h := New(path)
	h.client.Transport = transportFunc(func(*http.Request) (*http.Response, error) {
		t.Error("unexpected outbound request")
		return nil, errors.New("unexpected request")
	})
	return h
}

func list(h *Handler, query string) string {
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/"+query, nil)
	c.Request.Header.Set("Cookie", "private")
	h.List(c)
	return rec.Body.String()
}

const (
	onePage = `{"id":"a","name":"A","group":"global","platform":"alpha","url":"https://a.invalid/page","feed":"/api/v2/status.json"}`
	green   = `{"status":{"indicator":"none"},"page":{"name":"private"}}`
	empty   = `{"code":0,"message":"success","data":{"items":[]}}`
)

func TestEmptyCatalog(t *testing.T) {
	require.JSONEq(t, empty, list(New(""), ""))
	require.JSONEq(t, empty, list(New(t.TempDir()), "?catalog=1"))
	for _, raw := range []string{
		"[]", "null", "malformed", "[" + onePage + "]{}",
		"[" + onePage + "]" + strings.Repeat(" ", maxBytes),
		"[" + strings.Repeat(onePage+",", maxPages) + onePage + "]",
	} {
		require.JSONEq(t, empty, list(configured(t, raw), ""))
	}
}

func TestCatalogAndCache(t *testing.T) {
	h := configured(t, `[`+onePage+`,
		{"id":"b","name":"B","group":"regional","platform":"","url":"https://b.invalid"},
		{"id":"c","name":"C","group":"gateway","platform":"","url":"https://a.invalid","feed":"https://A.invalid/api/v2/status.json"}
	]`)
	const catalog = `{"code":0,"message":"success","data":{"items":[
		{"id":"a","name":"A","group":"global","platform":"alpha","url":"https://a.invalid/page","state":"unknown"},
		{"id":"b","name":"B","group":"regional","platform":"","url":"https://b.invalid","state":"link"},
		{"id":"c","name":"C","group":"gateway","platform":"","url":"https://a.invalid","state":"unknown"}
	]}}`
	require.JSONEq(t, catalog, list(h, "?catalog=1"))
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		h.client.Transport = transportFunc(func(r *http.Request) (*http.Response, error) {
			if r.Method != "GET" || r.URL.String() != "https://a.invalid/api/v2/status.json" || r.Header.Get("Cookie") != "" {
				t.Error("outbound request must only use the configured endpoint")
			}
			if calls.Add(1) > 1 {
				return nil, errors.New("private failure")
			}
			time.Sleep(time.Second)
			return reply(200, green), nil
		})
		results := make(chan string, 10)
		for range cap(results) {
			go func() { results <- list(h, "?feed=https://ignored.invalid") }()
		}
		synctest.Wait()
		require.EqualValues(t, 1, calls.Load())
		require.JSONEq(t, catalog, list(h, "?catalog=1"))
		time.Sleep(time.Second)
		checked := strings.ReplaceAll(catalog, `"unknown"`, `"operational","checked_at":"`+time.Now().UTC().Format(time.RFC3339)+`"`)
		for range cap(results) {
			require.JSONEq(t, checked, <-results)
		}
		time.Sleep(59 * time.Second)
		require.JSONEq(t, checked, list(h, ""))
		require.JSONEq(t, catalog, list(h, "?catalog=1"))
		time.Sleep(time.Second)
		require.JSONEq(t, catalog, list(h, ""))
		require.JSONEq(t, catalog, list(h, ""))
		require.EqualValues(t, 2, calls.Load())
	})
}

func TestRejectUnsafeConfiguration(t *testing.T) {
	for _, bad := range []string{
		"http://a.invalid", "https://user@a.invalid", "https://a.invalid:444",
		"https://a.invalid/?private", "https://a.invalid/#private", "https://" + net.IPv4(127, 0, 0, 1).String(),
	} {
		require.Nil(t, pageURL(bad))
	}
	for _, feed := range []string{
		"https://other.invalid" + feedPath, "//a.invalid" + feedPath, "http://a.invalid" + feedPath,
		"https://a.invalid/%61pi/v2/status.json", feedPath + "?private", feedPath + "/", "/other",
	} {
		h := configured(t, "["+strings.Replace(onePage, feedPath, feed, 1)+"]")
		require.Empty(t, h.feeds)
		require.Len(t, h.catalog, 1)
		require.Equal(t, "unknown", h.catalog[0].State)
	}
	for _, bad := range []string{
		strings.Replace(onePage, "global", "other", 1),
		strings.Replace(onePage, "alpha", "Alpha", 1),
		strings.Replace(onePage, "alpha", "alpha,beta", 1),
		strings.Replace(onePage, `"alpha"`, `[]`, 1),
		strings.Replace(onePage, `"alpha"`, `null`, 1),
		strings.Replace(onePage, `"/api/v2/status.json"`, `null`, 1),
		strings.Replace(onePage, `"A"`, `""`, 1),
	} {
		require.JSONEq(t, empty, list(configured(t, "["+bad+"]"), ""))
	}
}

func TestBlockNonPublicDestinations(t *testing.T) {
	for _, ip := range []net.IP{
		net.IPv6loopback, net.IPv6unspecified, net.IPv4(127, 0, 0, 1), net.IPv4(10, 1, 2, 3),
		net.IPv4(169, 254, 1, 1), net.IPv4(100, 64, 1, 1), net.IP{0: 0xfc, 15: 1},
	} {
		require.Error(t, publicOnly("tcp", net.JoinHostPort(ip.String(), "443"), nil))
	}
	require.Error(t, publicOnly("tcp", "a.invalid:443", nil))
}

func TestFeedProtocol(t *testing.T) {
	h := New("")
	for _, tc := range []struct {
		status int
		body   string
		want   string
	}{
		{200, green, "operational"},
		{200, `{"status":{"indicator":"minor"}}`, "degraded"},
		{200, `{"status":{"indicator":"major"}}`, "outage"},
		{200, `{"status":{"indicator":"critical"}}`, "outage"},
		{200, `{"status":{"indicator":"maintenance"}}`, "maintenance"},
		{200, `{"status":{"indicator":"ok"}}`, ""},
		{200, `{"status":{"indicator":"none","indicator":"none"}}`, ""},
		{200, `{"status":{}}`, ""},
		{200, green + "{}", ""},
		{200, green + strings.Repeat(" ", maxBytes), ""},
		{302, green, ""},
		{503, green, ""},
	} {
		h.client.Transport = transportFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.Host != "a.invalid" {
				t.Error("followed redirect")
			}
			resp := reply(tc.status, tc.body)
			resp.Header.Set("Location", "https://other.invalid")
			return resp, nil
		})
		require.Equal(t, tc.want, h.check(t.Context(), "https://a.invalid"+feedPath))
	}
}

func TestIndependentFailuresAndConcurrencyLimit(t *testing.T) {
	var pages []string
	for i := range 8 {
		pages = append(pages, fmt.Sprintf(`{"id":"%d","name":"A","group":"global","platform":"","url":"https://s%d.invalid","feed":"%s"}`, i, i, feedPath))
	}
	h := configured(t, "["+strings.Join(pages, ",")+"]")
	synctest.Test(t, func(t *testing.T) {
		var active atomic.Int32
		h.client.Transport = transportFunc(func(r *http.Request) (*http.Response, error) {
			if active.Add(1) > 4 {
				t.Error("too many simultaneous requests")
			}
			defer active.Add(-1)
			if r.URL.Host == "s0.invalid" {
				start := time.Now()
				<-r.Context().Done()
				if time.Since(start) != 3*time.Second {
					t.Error("wrong per-request timeout")
				}
				return nil, r.Context().Err()
			}
			time.Sleep(time.Millisecond)
			return reply(200, green), nil
		})
		got := list(h, "")
		require.Equal(t, 1, strings.Count(got, `"unknown"`))
		require.Equal(t, 7, strings.Count(got, `"operational"`))
		require.Equal(t, 7, strings.Count(got, `"checked_at"`))
	})
}
