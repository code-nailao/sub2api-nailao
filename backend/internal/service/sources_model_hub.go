package service

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync/atomic"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/processrole"
)

// The operator registry is deliberately separate from the editable catalog.
// Losing a file may never turn an existing dedicated key into a normal key.
type hubRegistry struct {
	groups   map[int64]HubBinding
	accounts map[int64]bool
}

var currentHub atomic.Pointer[hubRegistry]
var hubIcon = regexp.MustCompile(`^/ops-assets/[A-Za-z0-9_-]{1,96}\.(svg|png)$`)

func readHubBindings(path string) ([]HubBinding, error) {
	if path == "" {
		return nil, nil
	}
	invalid := errors.New("invalid model hub registry")
	// The operator chooses the directory. A final symlink must not escape it.
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return nil, invalid
	}
	f, err := os.OpenInRoot(filepath.Dir(path), filepath.Base(path))
	if err != nil {
		return nil, invalid
	}
	defer func() { _ = f.Close() }()
	stat, err := f.Stat()
	if err != nil || !stat.Mode().IsRegular() || stat.Size() > 1<<20 {
		return nil, invalid
	}
	var rows []HubBinding
	raw, err := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	if err != nil || len(raw) > 1<<20 || !jsontext.Value(raw).IsValid() {
		return nil, invalid
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&rows) != nil || rows == nil || d.Decode(new(any)) != io.EOF {
		return nil, invalid
	}
	groups, accounts := map[int64]bool{}, map[int64]bool{}
	for _, row := range rows {
		if row.GroupID <= 0 || groups[row.GroupID] || len(row.AccountIDs) == 0 || row.Icon != "" && !hubIcon.MatchString(row.Icon) {
			return nil, invalid
		}
		groups[row.GroupID] = true
		for _, id := range row.AccountIDs {
			if id <= 0 || accounts[id] {
				return nil, invalid
			}
			accounts[id] = true
		}
		for _, origin := range row.PollOrigins {
			if !validHubOrigin(origin) {
				return nil, invalid
			}
		}
	}
	return rows, nil
}

func SetHubBindings(rows []HubBinding) func() {
	r := &hubRegistry{groups: make(map[int64]HubBinding, len(rows)), accounts: map[int64]bool{}}
	for _, b := range rows {
		b.AccountIDs = slices.Clone(b.AccountIDs)
		b.PollOrigins = slices.Clone(b.PollOrigins)
		r.groups[b.GroupID] = b
		for _, id := range b.AccountIDs {
			r.accounts[id] = true
		}
	}
	old := currentHub.Swap(r)
	return func() { currentHub.CompareAndSwap(r, old) }
}
func HubGroup(id int64) (HubBinding, bool) {
	if r := currentHub.Load(); r != nil {
		b, ok := r.groups[id]
		return b, ok
	}
	return HubBinding{}, false
}
func HubAccount(id int64) bool { r := currentHub.Load(); return r != nil && r.accounts[id] }
func (m *ModelHub) Binding(id int64) (HubBinding, bool) {
	if m == nil {
		return HubBinding{}, false
	}
	b, ok := m.bindings[id]
	return b, ok
}
func (m *ModelHub) Bindings() []HubBinding {
	if m == nil {
		return nil
	}
	out := make([]HubBinding, 0, len(m.bindings))
	for _, b := range m.bindings {
		out = append(out, b)
	}
	slices.SortFunc(out, func(a, b HubBinding) int {
		if a.GroupID < b.GroupID {
			return -1
		}
		if a.GroupID == b.GroupID {
			return 0
		}
		return 1
	})
	return out
}

func NewModelHub(db *sql.DB, g *OpenAIGatewayService, keys *APIKeyService, cache *BillingCacheService, repo UsageBillingBatchRepository) (*ModelHub, error) {
	rows, err := readHubBindings(os.Getenv("SOURCES_MODEL_HUB_FILE"))
	if err != nil {
		return nil, err
	}
	if len(rows) > 0 && (g == nil || g.cfg == nil || g.cfg.RunMode == config.RunModeSimple) {
		return nil, errors.New("model hub requires standard billing")
	}
	if rows != nil && processrole.BackgroundEnabled() && !processrole.Default().Status().OwnsBackground {
		return nil, errors.New("model hub requires native background lock")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := validateHubRegistry(ctx, db, rows, processrole.BackgroundEnabled()); err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	ledger, ok := repo.(HubLedger)
	if !ok {
		return nil, errors.New("model hub ledger unavailable")
	}
	SetHubBindings(rows)
	m := &ModelHub{db: db, gateway: g, keys: keys, cache: cache, ledger: ledger, bindings: currentHub.Load().groups}
	processrole.StartBackground("SourcesModelHub", func() {
		bg, stop := context.WithCancel(context.Background())
		m.cancel, m.done = stop, make(chan struct{})
		go func() { defer close(m.done); m.Run(bg) }()
	})
	return m, nil
}

func (m *ModelHub) Stop() {
	if m != nil && m.cancel != nil {
		m.cancel()
		<-m.done
	}
}
