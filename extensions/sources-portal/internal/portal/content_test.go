package portal

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHomeContentDraftPublishRestore(t *testing.T) {
	dir := t.TempDir()
	s, e := OpenContentStore(dir)
	if e != nil {
		t.Fatal(e)
	}
	initial := s.Read()
	c := initial.Draft
	c.Brand.HeroTitle = "草稿 <script>alert(1)</script>" // plain text, rendered by Vue interpolation
	c.StatusURL = "/service-status"
	c.DocURL = "https://docs.example.test/guide"
	next, e := s.Change("draft", 1, 0, 9, &c)
	if e != nil {
		t.Fatal(e)
	}
	if next.Versions[0].Config.Brand.HeroTitle == c.Brand.HeroTitle {
		t.Fatal("draft leaked")
	}
	if next.Draft.StatusURL != c.StatusURL || next.Draft.DocURL != c.DocURL {
		t.Fatal("draft navigation links not saved")
	}
	if published := s.Published(); published.StatusURL != initial.Draft.StatusURL || published.DocURL != initial.Draft.DocURL {
		t.Fatal("draft navigation links leaked into public content")
	}
	if _, e = s.Change("publish", 1, 0, 9, nil); e != ErrConflict {
		t.Fatal("missing CAS")
	}
	next, e = s.Change("publish", next.Revision, 0, 9, nil)
	if e != nil || next.Versions[1].Config.Brand.HeroTitle != c.Brand.HeroTitle {
		t.Fatal(e)
	}
	if published := s.Published(); published.StatusURL != c.StatusURL || published.DocURL != c.DocURL {
		t.Fatal("published navigation links not updated")
	}
	s, e = OpenContentStore(dir)
	if e != nil {
		t.Fatal(e)
	}
	if reopened := s.Read(); reopened.Draft.StatusURL != c.StatusURL || reopened.Draft.DocURL != c.DocURL {
		t.Fatal("draft navigation links not persisted")
	}
	if published := s.Published(); published.StatusURL != c.StatusURL || published.DocURL != c.DocURL {
		t.Fatal("published navigation links not persisted")
	}
	next, e = s.Change("restore", next.Revision, 1, 9, nil)
	if e != nil {
		t.Fatal(e)
	}
	if next.Draft.Brand.HeroTitle != initial.Draft.Brand.HeroTitle || next.Versions[len(next.Versions)-1].Config.Brand.HeroTitle != c.Brand.HeroTitle {
		t.Fatal("restore must only change draft")
	}
	if next.Draft.StatusURL != initial.Draft.StatusURL || next.Draft.DocURL != initial.Draft.DocURL {
		t.Fatal("restore did not recover the original draft navigation links")
	}
	if published := s.Published(); published.StatusURL != c.StatusURL || published.DocURL != c.DocURL {
		t.Fatal("restore changed published navigation links")
	}
	info, _ := os.Stat(filepath.Join(dir, "home.json"))
	if info.Mode().Perm() != 0600 {
		t.Fatal("permissions")
	}
	// Old private business fields are rejected by decoder, not silently re-enabled.
	var input HomeContent
	d := json.NewDecoder(strings.NewReader(`{"site_name":"x","subscription":{}}`))
	d.DisallowUnknownFields()
	if d.Decode(&input) == nil {
		t.Fatal("old subscription accepted")
	}
}
func TestHomeContentLinkValidation(t *testing.T) {
	s, e := OpenContentStore(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	base := s.Read().Draft
	for _, field := range []string{"doc_url", "status_url"} {
		t.Run(field, func(t *testing.T) {
			withURL := func(value string) HomeContent {
				c := base
				if field == "doc_url" {
					c.DocURL = value
				} else {
					c.StatusURL = value
				}
				return c
			}
			for _, value := range []string{"", "/service-status", "/service-status?view=summary#health", "#health", "https://status.example.test", "https://status.example.test/health"} {
				if err := validateContent(withURL(value)); err != nil {
					t.Errorf("rejected allowed URL %q: %v", value, err)
				}
			}
			for _, value := range []string{"javascript:alert(1)", "JaVaScRiPt:alert(1)", "//evil.test", "///evil.test", "data:text/html,hi", "https://a:b@evil.test", "/\\evil.test", "http://evil.test", "ftp://evil.test", "file:///status", "https:status.example.test", "relative/status", "/status\nheader", "#status\tvalue"} {
				if validateContent(withURL(value)) == nil {
					t.Errorf("allowed unsafe URL %q", value)
				}
			}
		})
	}
	for _, path := range []string{"/login?redirect=https://evil.test", "https://evil.test", "/custom/x/../../admin"} {
		c := base
		c.WelfarePath = path
		if validateContent(c) == nil {
			t.Fatal(path)
		}
	}
}

func TestHomeContentStatusURLBackwardCompatible(t *testing.T) {
	dir := t.TempDir()
	s, err := OpenContentStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	initial := s.Read()
	initial.Draft.StatusURL = ""
	initial.Versions[0].Config.StatusURL = ""
	legacy, err := json.Marshal(initial)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(legacy), `"status_url"`) {
		t.Fatal("empty status URL must be omitted from stored content")
	}
	if err = os.WriteFile(filepath.Join(dir, "home.json"), legacy, 0600); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenContentStore(dir)
	if err != nil {
		t.Fatal("legacy store without status URL could not be opened", err)
	}
	if content := reopened.Published(); content.StatusURL != "" || content.DocURL != initial.Draft.DocURL {
		t.Fatal("legacy navigation links changed when reopening content")
	}

	for _, field := range []string{"missing", "empty"} {
		t.Run(field, func(t *testing.T) {
			data, err := json.Marshal(initial.Draft)
			if err != nil {
				t.Fatal(err)
			}
			if field == "empty" {
				data = append([]byte(`{"status_url":"",`), data[1:]...)
			}
			var content HomeContent
			decoder := json.NewDecoder(strings.NewReader(string(data)))
			decoder.DisallowUnknownFields()
			if err = decoder.Decode(&content); err != nil {
				t.Fatal(err)
			}
			if content.StatusURL != "" || content.DocURL != initial.Draft.DocURL {
				t.Fatal("optional status URL changed the existing document URL")
			}
			if err = validateContent(content); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestHomeRenameCommittedButSyncFailed(t *testing.T) {
	dir := t.TempDir()
	s, e := OpenContentStore(dir)
	if e != nil {
		t.Fatal(e)
	}
	s.writer = func(path string, v any) error {
		return writeJSONAtomicWithSync(path, v, func(string) error { return os.ErrPermission })
	}
	c := s.Read().Draft
	c.SiteName = "new committed content"
	if _, e = s.Change("draft", 1, 0, 9, &c); e == nil || !writeCommitted(e) {
		t.Fatal("not recorded committed error", e)
	}
	if s.Read().Revision != 2 || s.Read().Draft.SiteName != c.SiteName {
		t.Fatal("memory diverged from renamed file")
	}
	reopened, e := OpenContentStore(dir)
	if e != nil || reopened.Read().Revision != 2 {
		t.Fatal(e)
	}
	if _, e = s.Change("publish", 2, 0, 9, nil); e != ErrPersistenceUncertain {
		t.Fatal("must stop writes after uncertain durability", e)
	}
}

func TestHomeRejectsNullArraysRatherThanPublishingBrokenPage(t *testing.T) {
	s, e := OpenContentStore(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	c := s.Read().Draft
	c.Brand.Contacts = nil
	if validateContent(c) == nil {
		t.Fatal("null contacts accepted")
	}
	c = s.Read().Draft
	c.Brand.Stats = nil
	if validateContent(c) == nil {
		t.Fatal("null stats accepted")
	}
}
