package sourcesstatus

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"io"
	"net/url"
	"os"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/util/urlvalidator"
)

const (
	feedPath = "/api/v2/status.json"
	maxBytes = 64 << 10
	maxPages = 32
	maxName  = 80
	maxURL   = 1024
)

var (
	pageID       = regexp.MustCompile(`^[a-z0-9_-]{1,64}$`)
	platformCode = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)
	domainName   = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)
	errInvalid   = errors.New("invalid official status configuration")
)

// Pointers distinguish a missing or null field from a deliberate false or "".
type config struct {
	Enabled  *bool        `json:"enabled"`
	Items    []configItem `json:"items"`
	Revision string       `json:"revision"`
}

type configItem struct {
	page
	Feed    *string `json:"feed"`
	Enabled *bool   `json:"enabled"`
}

func (p *page) valid() bool {
	if !pageID.MatchString(p.ID) || p.Platform == nil || (*p.Platform != "" && !platformCode.MatchString(*p.Platform)) {
		return false
	}
	if p.Group != "global" && p.Group != "regional" && p.Group != "gateway" {
		return false
	}
	if utf8.RuneCountInString(p.Name) > maxName || strings.IndexFunc(p.Name, unicode.IsControl) >= 0 {
		return false
	}
	p.Name = strings.TrimSpace(p.Name)
	return p.Name != "" && pageURL(p.URL) != nil
}

// Validate persisted documents as strictly as replacements, including disabled rows.
func decodeConfig(raw []byte) (config, error) {
	var cfg config
	if len(raw) > maxBytes || json.Unmarshal(raw, &cfg, json.RejectUnknownMembers(true)) != nil ||
		cfg.Enabled == nil || cfg.Items == nil || len(cfg.Items) > maxPages ||
		cfg.Revision == "" || len(cfg.Revision) > 64 || strings.IndexFunc(cfg.Revision, unicode.IsControl) >= 0 ||
		strings.TrimSpace(cfg.Revision) != cfg.Revision {
		return config{}, errInvalid
	}
	seen := make(map[string]bool, len(cfg.Items))
	for i := range cfg.Items {
		src := &cfg.Items[i]
		if !src.valid() || seen[src.ID] || src.Enabled == nil || src.Feed == nil || (*src.Feed != "" && *src.Feed != feedPath) {
			return config{}, errInvalid
		}
		seen[src.ID] = true
	}
	return cfg, nil
}

func readJSON(r io.Reader, dst any) bool {
	b, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	return err == nil && len(b) <= maxBytes && json.Unmarshal(b, dst) == nil
}

// Legacy files contain a bare array with optional platform and feed fields.
func readCatalog(path string) ([]configItem, error) {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return []configItem{}, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxBytes {
		return nil, errInvalid
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	var rows []jsontext.Value
	if !readJSON(file, &rows) || rows == nil || len(rows) > maxPages {
		return nil, errInvalid
	}

	items := make([]configItem, 0, len(rows))
	seen := make(map[string]bool)
	for _, row := range rows {
		var src struct {
			page
			Feed *string `json:"feed"`
		}
		src.Platform, src.Feed = new(""), new("")
		if json.Unmarshal(row, &src, json.RejectUnknownMembers(true)) != nil {
			continue
		}
		src.ID = strings.TrimSpace(src.ID)
		if !src.valid() || seen[src.ID] || src.Feed == nil {
			continue
		}
		seen[src.ID] = true
		if *src.Feed != "" && *src.Feed != feedPath {
			feed := pageURL(*src.Feed)
			if feed != nil && feed.Host == pageURL(src.URL).Host && feed.EscapedPath() == feedPath {
				src.Feed = new(feedPath)
			}
		}
		items = append(items, configItem{page: src.page, Feed: src.Feed, Enabled: new(true)})
	}
	return items, nil
}

// Validate the public link offline. Only a canonical URL built from its host can be fetched.
func pageURL(raw string) *url.URL {
	if len(raw) > maxURL || strings.IndexFunc(raw, unicode.IsSpace) >= 0 {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || strings.ContainsAny(raw, "\\?#") {
		return nil
	}
	u.Host = strings.ToLower(strings.TrimSuffix(u.Host, ":443"))
	if len(u.Host) > 253 || !domainName.MatchString(u.Host) || urlvalidator.IsBlockedHost(u.Host) ||
		strings.HasSuffix(u.Host, ".local") || strings.HasSuffix(u.Host, ".internal") {
		return nil
	}
	return u
}
