package feed

import (
	"bytes"
	"context"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

const (
	PollInterval = 5 * time.Minute
	MaxStale     = 30 * time.Minute
	maxBody      = 8 << 20
)

var errSnapshotUnconfirmed = errors.New("snapshot renamed but directory sync failed")

type snapshot struct {
	Config   string         `json:"config_fingerprint"`
	Response Response       `json:"response"`
	Source   *plazaResponse `json:"source,omitempty"`
}

// The response, its source rules and its fetch time change as a single unit.
type publication struct {
	snapshot
	body      []byte
	scheduled bool
}

type Service struct {
	config Config
	dir    string
	lock   *os.File
	client *http.Client
	logger *slog.Logger
	now    func() time.Time

	syncMu sync.Mutex
	live   atomic.Pointer[publication]
}

func New(c Config, dir string, logger *slog.Logger) (*Service, error) {
	if err := c.Validate(); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, fmt.Errorf("create state directory: %w", err)
	}
	f, err := os.OpenFile(filepath.Join(dir, "feed.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, fmt.Errorf("open process lock: %w", err)
	}
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, fmt.Errorf("state directory already in use")
	}
	if logger == nil {
		logger = slog.Default()
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.MaxConnsPerHost = 2
	transport.MaxIdleConnsPerHost = 2
	transport.ResponseHeaderTimeout = 8 * time.Second
	s := &Service{config: c, dir: dir, lock: f, logger: logger, now: time.Now,
		client: &http.Client{Timeout: 12 * time.Second, Transport: transport,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
	if err := s.restore(); err != nil && !errors.Is(err, os.ErrNotExist) {
		logger.Warn("snapshot_restore_failed")
	}
	return s, nil
}

// Close must follow worker/server shutdown so the process lock covers all writes.
func (s *Service) Close() error {
	s.client.CloseIdleConnections()
	return s.lock.Close()
}

func (s *Service) Run(ctx context.Context) {
	ticker := time.NewTicker(PollInterval)
	defer ticker.Stop()
	for {
		if err := s.Sync(ctx); err != nil {
			if ctx.Err() != nil {
				return
			}
			s.logger.Warn("price_sync_failed", "reason", err.Error())
		} else {
			s.logger.Info("price_sync_succeeded")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Service) Sync(ctx context.Context) error {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.config.SourceURL, nil)
	if err != nil {
		return fmt.Errorf("source request invalid")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Accept-Language", "zh-CN")
	req.Header.Set("Cache-Control", "no-cache")
	req.Header.Set("User-Agent", "Sources-Pricing-Feed/1.0")
	r, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("source request failed")
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return fmt.Errorf("source returned HTTP %d", r.StatusCode)
	}

	// Fence the old disk image *before* reading a new directory. Trying to
	// delete snapshot.json after a failed write can fail for the same reason.
	pending, err := s.snapshotPending()
	if err != nil || s.setSnapshotPending(true) != nil {
		return fmt.Errorf("cannot protect snapshot before refresh")
	}
	previous := s.live.Load()
	next, withdrawn, syncErr := s.readSnapshot(ctx, r.Body, previous)
	// Only a known, still-visible disk image may be reused on failure. In
	// particular the file might belong to a different config on rollback.
	blockRestore := pending || previous == nil || withdrawn
	if withdrawn {
		// A confirmed removal takes precedence over the usual persist-first
		// policy. Never fall back to the old rows, even if the write fails.
		s.publish(next)
	}
	if next != nil {
		if err := s.persist(*next); err != nil {
			// The file may already contain new rows not in the live view.
			// A later withdrawal would otherwise miss them on restart.
			blockRestore = blockRestore || errors.Is(err, errSnapshotUnconfirmed)
			syncErr = fmt.Errorf("snapshot persistence failed")
		} else {
			blockRestore = false
			if !withdrawn {
				s.publish(next)
			}
		}
	}
	// An invalid response must never clear a previous failed commit.
	if !blockRestore && s.setSnapshotPending(false) != nil {
		return fmt.Errorf("snapshot commit failed")
	}
	return syncErr
}

// A withdrawal and a price conversion error can occur on the same poll.
// In that case the replacement is the still-visible part of the last good
// source, at its original age, or nil if no verifiable quotes remain.
func (s *Service) readSnapshot(ctx context.Context, r io.Reader, old *publication) (next *snapshot, withdrawn bool, err error) {
	body, err := io.ReadAll(io.LimitReader(r, maxBody+1))
	if err != nil || len(body) > maxBody {
		return nil, false, fmt.Errorf("source body unreadable or too large")
	}
	if ctx.Err() != nil {
		return nil, false, fmt.Errorf("source request cancelled")
	}
	var source plazaResponse
	// Reject ambiguous inputs such as two "groups" keys (last one empty).
	if jsonv2.Unmarshal(body, &source) != nil {
		return nil, false, fmt.Errorf("source body is not valid JSON")
	}
	visible, err := s.config.visibleModels(source)
	if err != nil {
		return nil, false, err
	}
	var retained plazaResponse
	if old != nil && old.Source != nil {
		retained, withdrawn = old.Source.retain(visible)
	} else if old != nil {
		// A legacy static snapshot necessarily contains every selected row.
		// The visible set may cover several public names for a source group.
	quotes:
		for _, q := range s.config.Quotes {
			names := visible[q.GroupID]
			for _, name := range q.Models {
				if !names[name] {
					withdrawn = true
					break quotes
				}
			}
		}
	}
	selected, _ := source.retain(visible)
	converted, priceErr := convert(s.config, selected, s.now())
	if priceErr != nil {
		if !withdrawn || retained.Data == nil || len(retained.Data.Groups) == 0 {
			return nil, withdrawn, priceErr
		}
		selected = retained
		converted, err = convert(s.config, selected, old.Response.Data.UpdatedAt)
		if err != nil {
			return nil, true, err
		}
	}
	return &snapshot{Config: s.config.fingerprint(), Response: converted, Source: &selected}, withdrawn, priceErr
}

func (s *Service) publish(value *snapshot) {
	if value == nil {
		s.live.Store(nil)
		return
	}
	body, _ := json.Marshal(value.Response)
	s.live.Store(&publication{snapshot: *value, body: body, scheduled: selectedSourceHasSchedules(s.config, value.Source)})
}

func (s *Service) current() ([]byte, bool) {
	for {
		v := s.live.Load()
		if v == nil {
			return nil, false
		}
		body, ok := v.quote(s.config, s.now())
		// A slow schedule calculation may overlap a withdrawal. Retry from
		// the new publication rather than returning superseded rows.
		if s.live.Load() == v {
			return body, ok
		}
	}
}

func (v *publication) quote(c Config, now time.Time) ([]byte, bool) {
	fetchedAt := v.Response.Data.UpdatedAt
	age := now.Sub(fetchedAt)
	if len(v.body) == 0 || age < -time.Second || age > MaxStale {
		return nil, false
	}
	if !v.scheduled {
		return v.body, true
	}
	response, err := convert(c, *v.Source, now)
	if err != nil {
		return nil, false
	}
	// A real schedule boundary advances the public quote version without
	// extending the source's freshness. Repeated GETs do not rewrite time.
	quoteTime, err := scheduleQuoteTime(c, v.Source, fetchedAt, now)
	if err != nil {
		return nil, false
	}
	response.Data.UpdatedAt = quoteTime
	body, err := json.Marshal(response)
	return body, err == nil
}

func (s *Service) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if _, ok := s.current(); !ok {
			http.Error(w, "price snapshot unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte("ready\n"))
	})
	mux.HandleFunc("GET /api/provider/pricing", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		body, ok := s.current()
		if !ok {
			w.WriteHeader(http.StatusServiceUnavailable)
			json.NewEncoder(w).Encode(Response{Version: "1.1", Success: false, Message: "Price snapshot temporarily unavailable"})
			return
		}
		w.Write(body)
	})
	return mux
}

// The already exclusively locked file survives failed temp file creation,
// rename and process exit. Its legacy zero length means safe to restore.
func (s *Service) snapshotPending() (bool, error) {
	info, err := s.lock.Stat()
	if err != nil {
		return false, err
	}
	return info.Size() != 0, nil
}

func (s *Service) setSnapshotPending(pending bool) error {
	var size int64
	if pending {
		size = 1
	}
	if err := s.lock.Truncate(size); err != nil {
		return err
	}
	return s.lock.Sync()
}

func (s *Service) persist(value snapshot) error {
	body, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if len(body) > maxBody {
		return fmt.Errorf("snapshot too large to restore")
	}
	f, err := os.CreateTemp(s.dir, ".snapshot-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(body); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	dir, err := os.Open(s.dir)
	if err != nil {
		return err
	}
	defer dir.Close()
	if err = os.Rename(f.Name(), filepath.Join(s.dir, "snapshot.json")); err != nil {
		return err
	}
	if err := dir.Sync(); err != nil {
		return errSnapshotUnconfirmed
	}
	return nil
}

func (s *Service) restore() error {
	if pending, err := s.snapshotPending(); err != nil || pending {
		return fmt.Errorf("snapshot commit incomplete")
	}
	f, err := os.Open(filepath.Join(s.dir, "snapshot.json"))
	if err != nil {
		return err
	}
	defer f.Close()
	body, err := io.ReadAll(io.LimitReader(f, maxBody+1))
	if err != nil || len(body) > maxBody {
		return fmt.Errorf("invalid stored snapshot")
	}
	var value snapshot
	if jsonv2.Unmarshal(body, &value) != nil || value.Config != s.config.fingerprint() {
		return fmt.Errorf("invalid or incompatible snapshot")
	}
	r := value.Response
	if r.Version != "1.1" || !r.Success || r.Data == nil || r.Data.Currency != "CNY" || r.Data.PriceUnit != "per_1m_tokens" || r.Data.SiteName != s.config.SiteName || r.Data.Domain != s.config.SiteDomain || r.Data.UpdatedAt.IsZero() {
		return fmt.Errorf("invalid stored response")
	}
	wanted := map[string]bool{}
	for _, q := range s.config.Quotes {
		for _, model := range q.Models {
			wanted[q.GroupName+"\x00"+model] = true
		}
		for alias := range q.ModelAliases {
			wanted[q.GroupName+"\x00"+alias] = true
		}
	}
	for _, m := range r.Data.Models {
		key := m.Group + "\x00" + m.Name
		p, err := number(m.Input)
		if !wanted[key] || !m.Enabled || err != nil || p.Sign() <= 0 {
			return fmt.Errorf("invalid stored model")
		}
		delete(wanted, key)
		for _, v := range []*json.Number{m.Output, m.CacheRead, m.CacheWrite, m.Cache1h} {
			if v != nil {
				if _, err := number(*v); err != nil {
					return fmt.Errorf("invalid stored price")
				}
			}
		}
	}
	if value.Source != nil {
		visible, err := s.config.visibleModels(*value.Source)
		if err != nil {
			return fmt.Errorf("invalid stored directory")
		}
		selected, _ := value.Source.retain(visible)
		value.Source = &selected
		rebuilt, err := convert(s.config, selected, r.Data.UpdatedAt)
		if err != nil {
			return fmt.Errorf("invalid stored source")
		}
		original, _ := json.Marshal(r)
		checked, _ := json.Marshal(rebuilt)
		if !bytes.Equal(original, checked) {
			return fmt.Errorf("stored source and response differ")
		}
	} else {
		if len(wanted) != 0 {
			return fmt.Errorf("incomplete stored snapshot")
		}
		// Alias-enabled snapshots were introduced with source persistence.
		// Require that source so every alias is checked against its origin.
		for _, q := range s.config.Quotes {
			if len(q.ModelAliases) > 0 {
				return fmt.Errorf("stored alias source missing")
			}
		}
		// Legacy snapshots contain no schedule. A dynamic response cannot be
		// restored without its source rule, or it would freeze a time slot.
		for _, m := range r.Data.Models {
			if strings.Contains(m.Note, "当前时段报价") {
				return fmt.Errorf("stored schedule source missing")
			}
		}
	}
	s.publish(&value)
	return nil
}
