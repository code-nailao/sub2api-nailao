package feed

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const emptyPlaza = `{"code":0,"data":{"groups":[]}}`

// A synthetic public endpoint, a controllable clock and a real state directory.
type testFeed struct {
	config Config
	dir    string
	now    time.Time
	body   atomic.Value
	server *httptest.Server
	*Service
}

func newTestFeed(t *testing.T, c Config) *testFeed {
	t.Helper()
	f := &testFeed{config: c, dir: t.TempDir(), now: localTime(t, "2026-11-30T08:58:00+08:00")}
	f.body.Store(testSource)
	f.server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := f.body.Load().(string)
		if body == "503" {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(f.server.Close)
	f.config.SourceURL = f.server.URL + "/api/v1/model-plaza"
	f.restart(t)
	t.Cleanup(func() { f.Close() })
	return f
}

func (f *testFeed) restart(t *testing.T) {
	t.Helper()
	if f.Service != nil {
		if err := f.Close(); err != nil {
			t.Fatal(err)
		}
	}
	s, err := New(f.config, f.dir, quiet())
	if err != nil {
		t.Fatal(err)
	}
	s.client = f.server.Client()
	s.now = func() time.Time { return f.now }
	f.Service = s
}

func (f *testFeed) sync(t *testing.T, body string, wantError bool) {
	t.Helper()
	f.body.Store(body)
	if err := f.Sync(context.Background()); (err != nil) != wantError {
		t.Fatalf("Sync error = %v, want error = %v", err, wantError)
	}
}

func plazaJSON(t *testing.T, src plazaResponse) string {
	t.Helper()
	raw, err := json.Marshal(src)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// Check the complete ordered list, including all aliases, not just a substring.
func (f *testFeed) check(t *testing.T, updated time.Time, names ...string) *Data {
	t.Helper()
	status := http.StatusOK
	if updated.IsZero() {
		status = http.StatusServiceUnavailable
	}
	ready := httptest.NewRecorder()
	f.Handler().ServeHTTP(ready, httptest.NewRequest("GET", "/readyz", nil))
	w := request(f.Service)
	if w.Code != status || ready.Code != status || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("pricing HTTP %d, ready HTTP %d, want %d", w.Code, ready.Code, status)
	}
	var out Response
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if updated.IsZero() {
		if out.Success || out.Data != nil {
			t.Fatal("unavailable response exposed prices")
		}
		return nil
	}
	if !out.Success || out.Data == nil || !out.Data.UpdatedAt.Equal(updated) || out.Data.Models == nil || len(out.Data.Models) != len(names) {
		t.Fatalf("unexpected response: %s", w.Body)
	}
	for i, name := range names {
		model := out.Data.Models[i]
		if model.Group+"/"+model.Name != name || !model.Enabled {
			t.Fatalf("unexpected model at %d: %s/%s", i, model.Group, model.Name)
		}
	}
	return out.Data
}

func TestAuthoritativeEmptyRevokesAllAliasesUntilRelisted(t *testing.T) {
	for name, body := range map[string]string{
		"empty plaza":   emptyPlaza,
		"missing group": strings.Replace(testSource, `"id":10`, `"id":20`, 1),
		"empty group":   `{"code":0,"data":{"groups":[{"id":10,"rate_multiplier":1,"models":[]}]}}`,
		"missing model": strings.Replace(testSource, "gpt-example", "gpt-other", 1),
		"now private":   strings.Replace(testSource, `"is_exclusive":false`, `"is_exclusive":true`, 1),
		"personal rate": strings.Replace(testSource, `"is_exclusive":false`, `"user_rate_multiplier":1`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			c := testConfig()
			c.Quotes[0].ModelAliases = modelAliases{"gpt-b": "gpt-example", "gpt-a": "gpt-example"}
			f := newTestFeed(t, c)
			full := []string{"stable-group/gpt-example", "stable-group/gpt-a", "stable-group/gpt-b"}
			f.sync(t, testSource, false)
			f.check(t, f.now, full...)
			f.now = f.now.Add(PollInterval)
			f.sync(t, body, false)
			withdrawn := f.now
			f.check(t, withdrawn)
			f.restart(t)
			f.now = withdrawn.Add(MaxStale)
			f.sync(t, "503", true)
			f.check(t, withdrawn)
			f.now = f.now.Add(time.Second)
			f.check(t, time.Time{})
			f.sync(t, testSource, false)
			f.restart(t)
			f.check(t, f.now, full...)
		})
	}
}

func TestInvalidCatalogKeepsLastGoodSnapshotWithoutExtendingIt(t *testing.T) {
	f := newTestFeed(t, testConfig())
	f.sync(t, testSource, false)
	fetched := f.now
	want := f.check(t, fetched, "stable-group/gpt-example")
	f.now = f.now.Add(PollInterval)
	for _, body := range []string{
		"503", "{", `{}`, `{"data":{"groups":[]}}`, `{"code":1,"data":{"groups":[]}}`,
		`{"code":1,"code":0,"data":{"groups":[]}}`, `{"code":0,"data":{"groups":null,"groups":[]}}`,
		`{"code":0,"data":{"groups":[{"id":10,"models":[{"name":"gpt-example"}],"models":[]}]}}`,
		`{"code":0,"data":{}}`, `{"code":0,"data":{"groups":null}}`,
		`{"code":0,"data":{"groups":[null]}}`, `{"code":0,"data":{"groups":[{"models":[]}]}}`,
		`{"code":0,"data":{"groups":[{"id":10,"rate_multiplier":1}]}}`,
		`{"code":0,"data":{"groups":[{"id":10,"rate_multiplier":1,"models":null}]}}`,
		`{"code":0,"data":{"groups":[{"id":10,"rate_multiplier":1,"models":[{}]}]}}`,
		`{"code":0,"data":{"groups":[{"id":10,"models":[{"name":"a"},{"name":"a"}]}]}}`,
		`{"code":0,"data":{"groups":[{"id":20,"models":[]},{"id":20,"models":[]}]}}`,
		strings.Replace(testSource, `"input_price":0.000002`, `"input_price":null`, 1),
		strings.Replace(testSource, `"name":`, `"time_pricing":{},"name":`, 1),
	} {
		f.sync(t, body, true)
		if !reflect.DeepEqual(want, f.check(t, fetched, "stable-group/gpt-example")) {
			t.Fatal("a failed poll replaced the last good quote")
		}
	}
	f.restart(t)
	f.check(t, fetched, "stable-group/gpt-example")
	f.server.Close()
	f.sync(t, emptyPlaza, true)
	f.check(t, fetched, "stable-group/gpt-example")
	f.now = fetched.Add(MaxStale + time.Second)
	f.check(t, time.Time{})
}

func TestPartialWithdrawalKeepsIndependentGroupsAndSchedules(t *testing.T) {
	c := testConfig()
	c.Quotes[0].Models = append(c.Quotes[0].Models, "deepseek-example")
	c.Quotes[0].ModelAliases = modelAliases{"gpt-old": "gpt-example", "deepseek-current": "deepseek-example"}
	c.Quotes = append(c.Quotes, Quote{GroupID: 20, GroupName: "other", Models: []string{"gpt-example"}, ModelAliases: modelAliases{"gpt-old": "gpt-example"}})
	f := newTestFeed(t, c)
	src := dynamicSource(t)
	other := source(t, testSource).Data.Groups[0]
	other.ID = 20
	src.Data.Groups = append(src.Data.Groups, other)
	src.Data.Groups[0].Models = append(src.Data.Groups[0].Models, other.Models[0])
	full := plazaJSON(t, src)
	f.sync(t, full, false)
	all := []string{
		"stable-group/gpt-example", "stable-group/deepseek-example", "other/gpt-example",
		"stable-group/deepseek-current", "stable-group/gpt-old", "other/gpt-old",
	}
	f.check(t, f.now, all...)
	src.Data.Groups[0].Models = src.Data.Groups[0].Models[:1]
	src.Data.Groups[1].Rate = "0.75"
	f.now = f.now.Add(time.Minute)
	f.sync(t, plazaJSON(t, src), false)
	fetched := f.now
	remaining := []string{all[1], all[2], all[3], all[5]}
	before := f.check(t, fetched, remaining...)
	if before.Models[0].Input != "1" {
		t.Fatal("wrong base quote")
	}
	f.restart(t)
	f.now = fetched.Add(time.Minute)
	f.sync(t, "503", true)
	after := f.check(t, f.now, remaining...)
	if after.Models[0].Input != "2" || after.Models[2].Input != "2" || after.Models[1].Input != "3" || after.Models[3].Input != "3" {
		t.Fatal("surviving schedule, alias or independent group changed incorrectly")
	}
	f.now = fetched.Add(MaxStale + time.Second)
	f.check(t, time.Time{})
	src.Data.Groups = src.Data.Groups[:1]
	f.sync(t, plazaJSON(t, src), false)
	f.restart(t)
	f.check(t, f.now, all[1], all[3])
	f.config.CNYPerCredit = "3"
	f.restart(t)
	f.check(t, time.Time{})
	f.sync(t, full, false)
	f.restart(t)
	f.check(t, f.now, all...)
}

func TestInvalidPriceCannotUndoAnotherWithdrawal(t *testing.T) {
	c := testConfig()
	c.Quotes[0].Models = append(c.Quotes[0].Models, "deepseek-example")
	c.Quotes[0].ModelAliases = modelAliases{"gpt-old": "gpt-example", "deepseek-current": "deepseek-example"}
	f := newTestFeed(t, c)
	src := dynamicSource(t)
	src.Data.Groups[0].Models = append(src.Data.Groups[0].Models, source(t, testSource).Data.Groups[0].Models[0])
	f.sync(t, plazaJSON(t, src), false)
	fetched := f.now
	src.Data.Groups[0].Models = src.Data.Groups[0].Models[:1]
	src.Data.Groups[0].Models[0].Pricing.Input = nil
	f.now = fetched.Add(time.Minute)
	f.sync(t, plazaJSON(t, src), true)
	remaining := []string{"stable-group/deepseek-example", "stable-group/deepseek-current"}
	f.check(t, fetched, remaining...)
	f.restart(t)
	f.now = fetched.Add(2 * time.Minute)
	got := f.check(t, f.now, remaining...)
	if got.Models[0].Input != "2" || got.Models[1].Input != "2" {
		t.Fatal("prior schedule did not survive a bad price")
	}
	f.now = fetched.Add(MaxStale + time.Second)
	f.check(t, time.Time{})
	f.sync(t, testSource, false)
	f.check(t, f.now, "stable-group/gpt-example", "stable-group/gpt-old")
	// The only remaining target now has an invalid price. There is neither
	// proof of an empty catalog nor a safe last-known quote to serve.
	f.sync(t, plazaJSON(t, src), true)
	f.check(t, time.Time{})
	f.restart(t)
	f.check(t, time.Time{})
}

func TestSharedSourceWithdrawalRestoresOnlyVisibleQuotes(t *testing.T) {
	c := testConfig()
	c.Quotes[0].Models = []string{"gpt-example", "deepseek-example"}
	c.Quotes[0].ModelAliases = modelAliases{"gpt-alias": "gpt-example", "deepseek-alias": "deepseek-example"}
	c.Quotes = append(c.Quotes, Quote{
		GroupID: c.Quotes[0].GroupID, GroupName: "secondary", Models: []string{"gpt-example"},
		ModelAliases: modelAliases{"gpt-secondary": "gpt-example"},
	})
	f := newTestFeed(t, c)
	src := dynamicSource(t)
	group := &src.Data.Groups[0]
	group.Models = append(group.Models, source(t, testSource).Data.Groups[0].Models[0])
	full := plazaJSON(t, src)
	all := []string{
		"stable-group/gpt-example", "stable-group/deepseek-example", "secondary/gpt-example",
		"stable-group/deepseek-alias", "stable-group/gpt-alias", "secondary/gpt-secondary",
	}
	f.sync(t, full, false)
	fetched := f.now
	f.check(t, fetched, all...)

	// Withdraw the shared model and force fallback to the surviving old price.
	group.Models = group.Models[:1]
	group.Models[0].Pricing = nil
	f.now = fetched.Add(time.Minute)
	f.sync(t, plazaJSON(t, src), true)
	remaining := []string{"stable-group/deepseek-example", "stable-group/deepseek-alias"}
	f.check(t, fetched, remaining...)
	f.restart(t)

	boundary := localTime(t, "2026-11-30T09:00:00+08:00")
	f.now = boundary.Add(-time.Second)
	if before := f.check(t, fetched, remaining...); before.Models[0].Input != "1" || before.Models[1].Input != "1" {
		t.Fatal("restored quotes changed before the schedule boundary")
	}
	f.now = boundary
	if after := f.check(t, boundary, remaining...); after.Models[0].Input != "2" || after.Models[1].Input != "2" {
		t.Fatal("restored quotes did not change at the schedule boundary")
	}
	f.now = fetched.Add(MaxStale)
	f.check(t, boundary, remaining...)
	f.now = f.now.Add(time.Second)
	f.check(t, time.Time{})

	f.sync(t, emptyPlaza, false)
	f.restart(t)
	f.check(t, f.now)
	f.sync(t, full, false)
	f.check(t, f.now, all...)
}

func TestFailedPriceOnlyWriteDoesNotRefreshOrReplaceLastQuote(t *testing.T) {
	f := newTestFeed(t, testConfig())
	f.sync(t, testSource, false)
	fetched := f.now
	want := f.check(t, fetched, "stable-group/gpt-example")
	f.Service.dir = filepath.Join(f.dir, "snapshot.json")
	f.now = fetched.Add(PollInterval)
	f.sync(t, strings.Replace(testSource, "0.25", "0.5", 1), true)
	if !reflect.DeepEqual(want, f.check(t, fetched, "stable-group/gpt-example")) {
		t.Fatal("uncommitted rate replaced a good price")
	}
	f.restart(t)
	f.check(t, fetched, "stable-group/gpt-example")
}

func TestWithdrawalWithFailedPersistenceCannotRestoreOldPrices(t *testing.T) {
	c := testConfig()
	c.Quotes[0].Models = append(c.Quotes[0].Models, "deepseek-example")
	c.Quotes[0].ModelAliases = modelAliases{"gpt-alias": "gpt-example", "deepseek-alias": "deepseek-example"}
	f := newTestFeed(t, c)
	src := dynamicSource(t)
	src.Data.Groups[0].Models = append(src.Data.Groups[0].Models, source(t, testSource).Data.Groups[0].Models[0])
	f.sync(t, plazaJSON(t, src), false)
	full := []string{"stable-group/gpt-example", "stable-group/deepseek-example", "stable-group/deepseek-alias", "stable-group/gpt-alias"}
	f.check(t, f.now, full...)
	// Make creation of a replacement impossible without touching the existing
	// snapshot or the locked file. This also works under privileged test users.
	f.Service.dir = filepath.Join(f.dir, "snapshot.json")
	f.now = f.now.Add(PollInterval)
	f.sync(t, testSource, true)
	f.check(t, f.now, full[0], full[3])
	f.restart(t)
	f.check(t, time.Time{})
	f.sync(t, plazaJSON(t, src), false)
	f.Service.dir = filepath.Join(f.dir, "snapshot.json")
	f.sync(t, emptyPlaza, true)
	f.check(t, f.now)
	if _, err := os.Stat(filepath.Join(f.dir, "snapshot.json")); err != nil {
		t.Fatal("fixture lost the original disk snapshot", err)
	}
	f.Service.dir = f.dir
	f.sync(t, "{}", true)
	f.restart(t)
	f.check(t, time.Time{})
	f.sync(t, "503", true)
	f.restart(t)
	f.check(t, time.Time{})
	f.sync(t, emptyPlaza, false)
	f.restart(t)
	f.check(t, f.now)
	f.sync(t, plazaJSON(t, src), false)
	f.restart(t)
	f.check(t, f.now, full...)
}

func TestConfigRollbackCannotReviveUncommittedWithdrawal(t *testing.T) {
	c := testConfig()
	c.Quotes[0].ModelAliases = modelAliases{"gpt-alias": "gpt-example"}
	f := newTestFeed(t, c)
	f.sync(t, testSource, false)
	previous := f.config
	f.config.Quotes = []Quote{{GroupID: 10, GroupName: "stable-group", Models: []string{"gpt-other"}}}
	f.restart(t)
	f.check(t, time.Time{})
	f.Service.dir = filepath.Join(f.dir, "snapshot.json")
	f.sync(t, strings.Replace(testSource, "gpt-example", "gpt-other", 1), true)
	f.config = previous
	f.restart(t)
	f.check(t, time.Time{})
	f.sync(t, testSource, false)
	f.restart(t)
	f.check(t, f.now, "stable-group/gpt-example", "stable-group/gpt-alias")
}

func TestLegacyStaticSnapshotCanBeWithdrawn(t *testing.T) {
	f := newTestFeed(t, testConfig())
	r, err := convert(f.config, source(t, testSource), f.now)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.persist(snapshot{Config: f.config.fingerprint(), Response: r}); err != nil {
		t.Fatal(err)
	}
	f.restart(t)
	f.check(t, f.now, "stable-group/gpt-example")
	f.now = f.now.Add(PollInterval)
	f.sync(t, emptyPlaza, false)
	f.restart(t)
	f.check(t, f.now)
}

func TestLegacySharedSourceSnapshotDetectsWithdrawalByName(t *testing.T) {
	c := testConfig()
	c.Quotes = append(c.Quotes, Quote{
		GroupID: c.Quotes[0].GroupID, GroupName: "secondary", Models: []string{"gpt-other"},
	})
	f := newTestFeed(t, c)
	src := source(t, testSource)
	group := &src.Data.Groups[0]
	other := group.Models[0]
	other.Name = "gpt-other"
	group.Models = append(group.Models, other)
	fetched := f.now
	response, err := convert(f.config, src, fetched)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.persist(snapshot{Config: f.config.fingerprint(), Response: response}); err != nil {
		t.Fatal(err)
	}
	f.restart(t)
	all := []string{"stable-group/gpt-example", "secondary/gpt-other"}
	f.check(t, fetched, all...)

	// Failed persistence must preserve a legacy snapshot when both lists
	// remain visible, even though their union is larger than either list.
	f.Service.dir = filepath.Join(f.dir, "snapshot.json")
	f.now = fetched.Add(PollInterval)
	f.sync(t, plazaJSON(t, src), true)
	f.check(t, fetched, all...)
	f.restart(t)
	f.check(t, fetched, all...)

	// One visible model is the size of either list. Match names to detect
	// the withdrawal and block the old snapshot if replacing it fails.
	f.Service.dir = filepath.Join(f.dir, "snapshot.json")
	group.Models = []plazaModel{other}
	f.sync(t, plazaJSON(t, src), true)
	f.check(t, f.now, "secondary/gpt-other")
	f.restart(t)
	f.check(t, time.Time{})
}

func TestRestoreRequiresProofForPartialOrEmptyQuotes(t *testing.T) {
	c := testConfig()
	c.Quotes[0].Models = append(c.Quotes[0].Models, "gpt-other")
	f := newTestFeed(t, c)
	src := source(t, testSource)
	r, err := convert(f.config, src, f.now)
	if err != nil {
		t.Fatal(err)
	}
	empty := source(t, emptyPlaza)
	invalid := source(t, `{"code":0,"data":{"groups":null}}`)
	for _, proof := range []*plazaResponse{nil, {}, &empty, &invalid} {
		if err := f.persist(snapshot{Config: f.config.fingerprint(), Response: r, Source: proof}); err != nil {
			t.Fatal(err)
		}
		f.restart(t)
		f.check(t, time.Time{})
	}
	f.sync(t, testSource, false)
	f.restart(t)
	f.check(t, f.now, "stable-group/gpt-example")
	r.Data.Models = []Model{}
	if err := f.persist(snapshot{Config: f.config.fingerprint(), Response: r, Source: &src}); err != nil {
		t.Fatal(err)
	}
	f.restart(t)
	f.check(t, time.Time{})
}

func TestReadOverlappingWithdrawalDiscardsSupersededQuote(t *testing.T) {
	c := testConfig()
	c.Quotes[0].Models = []string{"deepseek-example"}
	c.Quotes[0].ModelAliases = modelAliases{"deepseek-alias": "deepseek-example"}
	f := newTestFeed(t, c)
	f.sync(t, plazaJSON(t, dynamicSource(t)), false)
	started, resume := make(chan struct{}), make(chan struct{})
	var first atomic.Bool
	f.Service.now = func() time.Time {
		if first.CompareAndSwap(false, true) {
			close(started)
			<-resume
		}
		return f.now
	}
	result := make(chan *httptest.ResponseRecorder, 1)
	go func() { result <- request(f.Service) }()
	<-started
	f.body.Store(emptyPlaza)
	err := f.Sync(context.Background())
	close(resume)
	if err != nil {
		t.Fatal(err)
	}
	got := <-result
	if got.Code != http.StatusOK || !bytes.Equal(got.Body.Bytes(), request(f.Service).Body.Bytes()) {
		t.Fatal("in-flight schedule calculation returned a withdrawn model")
	}
}

func TestConcurrentWithdrawalPublishesWholeSnapshots(t *testing.T) {
	c := testConfig()
	c.Quotes[0].ModelAliases = modelAliases{"gpt-alias": "gpt-example"}
	f := newTestFeed(t, c)
	f.sync(t, testSource, false)
	full := request(f.Service).Body.Bytes()
	f.sync(t, emptyPlaza, false)
	empty := request(f.Service).Body.Bytes()
	var readers sync.WaitGroup
	stop := make(chan struct{})
	for range 4 {
		readers.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				body, ok := f.current()
				if !ok || (!bytes.Equal(body, full) && !bytes.Equal(body, empty)) {
					t.Error("read a partial publication")
					return
				}
			}
		})
	}
	defer func() { close(stop); readers.Wait() }()
	for range 3 {
		f.sync(t, testSource, false)
		f.check(t, f.now, "stable-group/gpt-example", "stable-group/gpt-alias")
		f.sync(t, emptyPlaza, false)
		f.check(t, f.now)
	}
}
