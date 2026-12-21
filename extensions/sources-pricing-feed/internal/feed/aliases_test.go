package feed

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestModelAliasesPreserveOriginalRowsAndValues(t *testing.T) {
	c := testConfig()
	s := source(t, testSource)
	other := s.Data.Groups[0]
	other.ID = 20
	s.Data.Groups = append(s.Data.Groups, other)
	c.Quotes = append(c.Quotes, Quote{GroupID: 20, GroupName: "another", Models: []string{"gpt-example"}})
	now := time.Now()
	original, err := convert(c, s, now)
	if err != nil {
		t.Fatal(err)
	}
	c.Quotes[0].ModelAliases = modelAliases{"gpt-z-alias": "gpt-example", "gpt-a-alias": "gpt-example"}
	c.Quotes[1].ModelAliases = modelAliases{"gpt-other-alias": "gpt-example"}
	withAliases, err := convert(c, s, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(withAliases.Data.Models) != 5 || !reflect.DeepEqual(original.Data.Models, withAliases.Data.Models[:2]) {
		t.Fatal("aliases changed the original rows or their order")
	}
	for i, name := range []string{"gpt-a-alias", "gpt-z-alias", "gpt-other-alias"} {
		alias := withAliases.Data.Models[i+2]
		if alias.Name != name {
			t.Fatal("unstable alias order")
		}
		alias.Name = "gpt-example"
		origin := original.Data.Models[0]
		if i == 2 {
			origin = original.Data.Models[1]
		}
		if !reflect.DeepEqual(alias, origin) {
			t.Fatal("alias lost source values, nulls, zero or metadata")
		}
	}
}

func TestModelAliasesValidationAndDuplicateJSONKeys(t *testing.T) {
	for name, aliases := range map[string]modelAliases{
		"unselected source": {"gpt-alias": "gpt-missing"},
		"self reference":    {"gpt-alias": "gpt-alias"},
		"source collision":  {"gpt-example": "gpt-example"},
		"chain":             {"gpt-a": "gpt-example", "gpt-b": "gpt-a"},
		"wildcard":          {"gpt-*": "gpt-example"},
		"media":             {"gpt-image": "gpt-example"},
		"empty":             {"": "gpt-example"},
		"whitespace":        {" gpt-alias": "gpt-example"},
		"newline":           {"gpt-alias\nextra": "gpt-example"},
	} {
		t.Run(name, func(t *testing.T) {
			c := testConfig()
			c.Quotes[0].ModelAliases = aliases
			if c.Validate() == nil {
				t.Fatal("accepted invalid aliases")
			}
			if _, err := convert(c, source(t, testSource), time.Now()); err == nil {
				t.Fatal("converted invalid aliases")
			}
		})
	}
	c := testConfig()
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "config.json")
	for _, aliases := range []string{
		`{"gpt-alias":"gpt-example","gpt-alias":"gpt-example"}`,
		`{"gpt-alias":"gpt-example","gpt-\u0061lias":"gpt-example"}`,
		`{"gpt-alias":false}`,
		`[]`,
	} {
		document := strings.Replace(string(raw), `"models":["gpt-example"]`, `"models":["gpt-example"],"model_aliases":`+aliases, 1)
		if err := os.WriteFile(path, []byte(document), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadConfig(path); err == nil {
			t.Fatal("accepted duplicate or invalid alias JSON", aliases)
		}
	}
}

func TestModelAliasesKeepLegacyConfigFingerprint(t *testing.T) {
	c := testConfig()
	const legacy = `{"source_url":"https://gateway.example/api/v1/model-plaza","site_name":"Example","site_domain":"gateway.example","cny_per_credit":2,"quotes":[{"group_id":10,"group_name":"stable-group","models":["gpt-example"]}]}`
	want := sha256.Sum256([]byte(legacy))
	for _, aliases := range []modelAliases{nil, {}} {
		c.Quotes[0].ModelAliases = aliases
		if c.fingerprint() != hex.EncodeToString(want[:]) {
			t.Fatal("no-alias config invalidated a legacy snapshot fingerprint")
		}
	}
	c.Quotes[0].ModelAliases = modelAliases{"gpt-alias": "gpt-example"}
	if c.fingerprint() == hex.EncodeToString(want[:]) {
		t.Fatal("configured aliases did not invalidate the old snapshot")
	}
}

func TestSharedSourceNamesFollowScheduleRestoreAndStaleness(t *testing.T) {
	src := dynamicSource(t)
	static := source(t, testSource).Data.Groups[0].Models[0]
	src.Data.Groups[0].Models = append(src.Data.Groups[0].Models, static)
	raw, err := json.Marshal(src)
	if err != nil {
		t.Fatal(err)
	}
	hits := 0
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		_, _ = w.Write(raw)
	}))
	defer ts.Close()
	c := testConfig()
	c.SourceURL = ts.URL + "/api/v1/model-plaza"
	c.Quotes[0].Models = []string{"deepseek-example", "gpt-example"}
	c.Quotes[0].ModelAliases = modelAliases{"deepseek-example-alias": "deepseek-example"}
	c.Quotes = append(c.Quotes, Quote{GroupID: c.Quotes[0].GroupID, GroupName: "another", Models: []string{"gpt-example"}})
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	s, err := New(c, dir, quiet())
	if err != nil {
		t.Fatal(err)
	}
	s.client = ts.Client()
	fetched := localTime(t, "2026-11-30T08:59:00+08:00")
	now := fetched
	s.now = func() time.Time { return now }
	if err := s.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	read := func(s *Service, wantInput string) Response {
		t.Helper()
		w := request(s)
		if w.Code != http.StatusOK {
			t.Fatalf("HTTP %d: %s", w.Code, w.Body)
		}
		var response Response
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		rows := response.Data.Models
		if len(rows) != 4 || rows[0].Group != "stable-group" || rows[0].Name != "deepseek-example" || string(rows[0].Input) != wantInput {
			t.Fatal("unexpected scheduled quote")
		}
		if rows[1].Group != "stable-group" || rows[1].Name != "gpt-example" || rows[1].Input != "1" || rows[2].Group != "another" {
			t.Fatal("unexpected public model selection")
		}
		shared := rows[2]
		shared.Group = rows[1].Group
		if !reflect.DeepEqual(shared, rows[1]) {
			t.Fatal("shared model prices diverged")
		}
		alias := rows[3]
		if alias.Name != "deepseek-example-alias" {
			t.Fatal("missing alias")
		}
		alias.Name = response.Data.Models[0].Name
		if !reflect.DeepEqual(alias, response.Data.Models[0]) {
			t.Fatal("alias diverged from source")
		}
		return response
	}
	read(s, "1")
	now = fetched.Add(time.Minute)
	after := read(s, "2")
	if !after.Data.UpdatedAt.Equal(now) || hits != 1 {
		t.Fatal("alias broke schedule time or fetched during a public read")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	restored, err := New(c, dir, quiet())
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	restored.now = func() time.Time { return now }
	if !reflect.DeepEqual(read(restored, "2"), after) {
		t.Fatal("alias snapshot did not restore identically")
	}
	now = fetched.Add(MaxStale + time.Second)
	if request(restored).Code != http.StatusServiceUnavailable {
		t.Fatal("alias kept stale source alive")
	}
}

func TestModelAliasesRejectSnapshotWithoutSource(t *testing.T) {
	c := testConfig()
	c.Quotes[0].ModelAliases = modelAliases{"gpt-alias": "gpt-example"}
	dir := t.TempDir()
	s, err := New(c, dir, quiet())
	if err != nil {
		t.Fatal(err)
	}
	r, err := convert(c, source(t, testSource), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := s.persist(snapshot{Config: c.fingerprint(), Response: r}); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	restored := makeService(t, c, dir)
	if request(restored).Code != http.StatusServiceUnavailable {
		t.Fatal("alias snapshot without source was accepted")
	}
}
