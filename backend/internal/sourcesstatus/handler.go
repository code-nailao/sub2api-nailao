// Package sourcesstatus aggregates the site's configured public status pages.
package sourcesstatus

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/gin-gonic/gin"
	"golang.org/x/sync/semaphore"
	"golang.org/x/sync/singleflight"
)

const settingKey = "sources_official_status"

type page struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Group    string  `json:"group"`
	Platform *string `json:"platform"`
	URL      string  `json:"url"`
}

type item struct {
	page
	State     string `json:"state"`
	CheckedAt string `json:"checked_at,omitempty"`
}

type Handler struct {
	db     *sql.DB
	path   string
	client *http.Client
	checks *semaphore.Weighted // Overlapping versions share the same outbound limit.

	mu sync.Mutex
	*listing
}

// Each version owns its flight and cache. A late refresh can only publish to
// its own listing, even if a different instance has already saved a new one.
type listing struct {
	raw     string
	catalog []item
	feeds   map[string][]int // One fetch per endpoint, even when several pages share it.

	// Only the singleflight callback accesses the cache. Published slices are immutable.
	flight  singleflight.Group
	cached  []item
	expires time.Time
}

// New reads the private catalog once, without resolving any hosts.
func New(path string) *Handler {
	items, _ := readCatalog(path)
	h := NewManaged(nil, "")
	h.listing = newListing("", items)
	return h
}

// NewManaged uses the private catalog only to seed an absent setting.
func NewManaged(db *sql.DB, path string) *Handler {
	return &Handler{db: db, path: path, client: newClient(), checks: semaphore.NewWeighted(4)}
}

func (h *Handler) readSetting(ctx context.Context) (string, error) {
	if h.db == nil {
		return "", errInvalid
	}
	var raw string
	err := h.db.QueryRowContext(ctx, "SELECT value FROM settings WHERE key = $1", settingKey).Scan(&raw)
	return raw, err
}

// An absent row can only be inserted. A replacement has to match the exact
// document we read, even if a concurrent writer committed after that read.
func (h *Handler) saveSetting(ctx context.Context, previous, next string) (bool, error) {
	var result sql.Result
	var err error
	if previous == "" {
		result, err = h.db.ExecContext(ctx, `
			INSERT INTO settings (key, value, updated_at) VALUES ($1, $2, NOW())
			ON CONFLICT (key) DO NOTHING`, settingKey, next)
	} else {
		result, err = h.db.ExecContext(ctx, `
			UPDATE settings SET value = $2, updated_at = NOW()
			WHERE key = $1 AND value = $3`, settingKey, next, previous)
	}
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n == 1, err
}

func (h *Handler) loadSetting(ctx context.Context) (string, error) {
	raw, err := h.readSetting(ctx)
	if !errors.Is(err, sql.ErrNoRows) {
		return raw, err
	}
	items, err := readCatalog(h.path)
	if err != nil {
		return "", err
	}
	// An instance without a legacy catalog must not preempt one that has it.
	if len(items) == 0 {
		return "", sql.ErrNoRows
	}
	for i := range items {
		// Unsupported legacy feeds were never fetched. Import just the link.
		if *items[i].Feed != feedPath {
			items[i].Feed = new("")
		}
	}
	seed := config{Enabled: new(true), Items: items, Revision: rand.Text()}
	data, err := json.Marshal(seed)
	if err != nil || len(data) > maxBytes {
		return "", errInvalid
	}
	inserted, err := h.saveSetting(ctx, "", string(data))
	if err != nil {
		return "", err
	}
	if inserted {
		return string(data), nil
	}
	// Read the winning initializer's or administrator's document.
	return h.readSetting(ctx)
}

func (h *Handler) currentConfig(ctx context.Context) (config, string, error) {
	raw, err := h.loadSetting(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return config{Enabled: new(false), Items: []configItem{}, Revision: "initial"}, "", nil
	}
	if err != nil {
		return config{}, "", err
	}
	cfg, err := decodeConfig([]byte(raw))
	return cfg, raw, err
}

func unavailable(c *gin.Context) {
	response.Error(c, http.StatusServiceUnavailable, "Official status configuration unavailable")
}

func (h *Handler) GetConfig(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	cfg, _, err := h.currentConfig(c.Request.Context())
	if err != nil {
		unavailable(c)
		return
	}
	response.Success(c, cfg)
}

func (h *Handler) PutConfig(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, maxBytes+1))
	if err != nil {
		response.BadRequest(c, "Cannot read official status configuration")
		return
	}
	next, err := decodeConfig(body)
	if err != nil {
		response.BadRequest(c, "Invalid official status configuration")
		return
	}

	ctx := c.Request.Context()
	current, raw, err := h.currentConfig(ctx)
	const conflict = "Official status configuration changed. Reload before saving."
	if err != nil {
		unavailable(c)
		return
	}
	if current.Revision != next.Revision {
		response.Error(c, http.StatusConflict, conflict)
		return
	}
	// Advance the revision even for an identical replacement.
	next.Revision = rand.Text()
	data, err := json.Marshal(next)
	if err != nil || len(data) > maxBytes {
		response.BadRequest(c, "Invalid official status configuration")
		return
	}
	saved, err := h.saveSetting(ctx, raw, string(data))
	if err != nil {
		unavailable(c)
		return
	}
	if !saved {
		response.Error(c, http.StatusConflict, conflict)
		return
	}
	response.Success(c, next)
}

func newListing(raw string, items []configItem) *listing {
	v := &listing{raw: raw, catalog: []item{}, feeds: make(map[string][]int)}
	for _, src := range items {
		if !*src.Enabled {
			continue
		}
		entry := item{page: src.page, State: "link"}
		if *src.Feed != "" {
			entry.State = "unknown"
			if *src.Feed == feedPath {
				endpoint := "https://" + pageURL(src.URL).Host + feedPath
				v.feeds[endpoint] = append(v.feeds[endpoint], len(v.catalog))
			}
		}
		v.catalog = append(v.catalog, entry)
	}
	return v
}

func (h *Handler) currentListing(ctx context.Context) (*listing, error) {
	if h.db == nil && h.listing != nil {
		return h.listing, nil // New(path) uses a fixed, offline catalog.
	}
	raw, err := h.loadSetting(ctx)
	if errors.Is(err, sql.ErrNoRows) {
		return newListing("", nil), nil
	}
	if err != nil {
		return nil, err
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.listing != nil && h.raw == raw {
		return h.listing, nil
	}
	cfg, err := decodeConfig([]byte(raw))
	if err != nil {
		return nil, err
	}
	if !*cfg.Enabled {
		cfg.Items = nil
	}
	h.listing = newListing(raw, cfg.Items)
	return h.listing, nil
}

func (h *Handler) List(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	v, err := h.currentListing(c.Request.Context())
	if err != nil {
		unavailable(c)
		return
	}
	if c.Query("catalog") == "1" || len(v.feeds) == 0 {
		response.Success(c, gin.H{"items": v.catalog})
		return
	}

	// A caller can leave without cancelling the other callers' refresh.
	select {
	case result := <-v.flight.DoChan("list", func() (any, error) { return h.snapshot(v), nil }):
		response.Success(c, gin.H{"items": result.Val})
	case <-c.Request.Context().Done():
	}
}

func (h *Handler) snapshot(v *listing) []item {
	if time.Now().Before(v.expires) {
		return v.cached
	}

	// Always start with unknown/link, never the previous successful checks.
	items := slices.Clone(v.catalog)
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for feed, indices := range v.feeds {
		if err := h.checks.Acquire(ctx, 1); err != nil {
			break
		}
		wg.Go(func() {
			defer h.checks.Release(1)
			if state := h.check(ctx, feed); state != "" {
				checked := time.Now().UTC().Format(time.RFC3339)
				for _, i := range indices {
					items[i].State, items[i].CheckedAt = state, checked
				}
			}
		})
	}
	wg.Wait()
	v.cached, v.expires = items, time.Now().Add(time.Minute)
	return items
}
