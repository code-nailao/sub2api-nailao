package portal

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const mainOriginStateFile = "main-origin.json"

var (
	ErrMainOriginConfig   = errors.New("invalid Main origin switch configuration")
	ErrMainOriginConflict = errors.New("Main origin changed; read current status")
	ErrMainOriginRejected = errors.New("Main candidate did not pass route preflight")
	ErrMainOriginSave     = errors.New("Main origin selection could not be saved")
)

// MainOrigins holds both private HTTP clients in one generation. A request
// leases a generation for its entire operation, including response body reads.
// Rotating pools does not cancel already leased work or replay it on the new one.
type MainOrigins struct {
	mu         sync.Mutex
	switchMu   sync.Mutex
	current    *mainOriginGeneration
	draining   []*mainOriginGeneration
	candidates map[string]bool
	instance   string
	studio     bool
	wallet     string
	uncertain  bool
	save       func(string) error
}

type mainOriginGeneration struct {
	MainOriginGeneration
	auth, wallet *http.Client
}

type MainOriginGeneration struct {
	Origin       string `json:"origin"`
	Generation   uint64 `json:"generation"`
	ActiveAuth   int    `json:"active_auth"`
	ActiveWallet int    `json:"active_wallet"`
}

type MainOriginStatus struct {
	Instance             string                 `json:"portal_instance"`
	Current              MainOriginGeneration   `json:"current"`
	Draining             []MainOriginGeneration `json:"draining"`
	PersistenceUncertain bool                   `json:"persistence_uncertain"`
}

type mainOriginSelection struct {
	Version int    `json:"version"`
	Origin  string `json:"origin"`
}

// privateMainCandidate accepts only an explicit, canonical private IP and port.
// Hostnames, public addresses and link-local metadata endpoints are not valid
// destinations. The operator allowlist must still contain the exact origin.
func privateMainCandidate(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "http" || u.User != nil || u.Path != "" || u.Opaque != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return false
	}
	addr, err := netip.ParseAddr(u.Hostname())
	if err != nil || addr.Zone() != "" || addr.Is4In6() || (!addr.IsPrivate() && !addr.IsLoopback()) {
		return false
	}
	port, err := strconv.ParseUint(u.Port(), 10, 16)
	return err == nil && port != 0 && raw == "http://"+net.JoinHostPort(addr.String(), strconv.FormatUint(port, 10))
}

// OpenMainOrigins is read-only and does not probe the network. A saved origin
// is valid only while the operator still explicitly allows it.
func OpenMainOrigins(dir, bootstrap, candidates, walletToken string, studio bool) (*MainOrigins, error) {
	if bootstrap == "" {
		return nil, ErrMainOriginConfig
	}
	origins := strings.Split(candidates, ",")
	if len(origins) > 8 {
		return nil, ErrMainOriginConfig
	}
	allowed := make(map[string]bool, len(origins))
	for _, origin := range origins {
		if !privateMainCandidate(origin) || allowed[origin] {
			return nil, ErrMainOriginConfig
		}
		allowed[origin] = true
	}
	file := filepath.Join(dir, mainOriginStateFile)
	origin := bootstrap
	saved, err := readMainOriginSelection(file)
	if err == nil {
		if saved.Version != 1 || !allowed[saved.Origin] {
			return nil, ErrMainOriginConfig
		}
		origin = saved.Origin
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, ErrMainOriginConfig
	}
	return &MainOrigins{
		current:    newMainOriginGeneration(origin, 1),
		candidates: allowed,
		instance:   randomID(),
		wallet:     walletToken,
		studio:     studio,
		save: func(selected string) error {
			return writeJSONAtomic(file, mainOriginSelection{Version: 1, Origin: selected})
		},
	}, nil
}

func readMainOriginSelection(path string) (mainOriginSelection, error) {
	var selection mainOriginSelection
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return selection, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 1024 {
		return selection, ErrMainOriginConfig
	}
	owner, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(owner.Uid) != os.Geteuid() {
		return selection, ErrMainOriginConfig
	}
	d := json.NewDecoder(io.LimitReader(f, 1025))
	d.DisallowUnknownFields()
	if d.Decode(&selection) != nil || d.Decode(new(any)) != io.EOF {
		return selection, ErrMainOriginConfig
	}
	return selection, nil
}

func newMainOriginGeneration(origin string, generation uint64) *mainOriginGeneration {
	return &mainOriginGeneration{
		MainOriginGeneration: MainOriginGeneration{Origin: origin, Generation: generation},
		auth:                 newInternalMainClient(8 * time.Second),
		wallet:               newInternalMainClient(5 * time.Second),
	}
}

func newInternalMainClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Transport: &http.Transport{ResponseHeaderTimeout: timeout, IdleConnTimeout: time.Minute},
		Timeout:   timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func (g *mainOriginGeneration) closeIdle() {
	g.auth.CloseIdleConnections()
	g.wallet.CloseIdleConnections()
}

func (m *MainOrigins) lease(wallet bool) (origin string, client *http.Client, release func()) {
	m.mu.Lock()
	g := m.current
	if wallet {
		g.ActiveWallet++
		client = g.wallet
	} else {
		g.ActiveAuth++
		client = g.auth
	}
	m.mu.Unlock()
	return g.Origin, client, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if wallet {
			g.ActiveWallet--
		} else {
			g.ActiveAuth--
		}
		if g != m.current && g.ActiveAuth == 0 && g.ActiveWallet == 0 {
			g.closeIdle()
			for i, pending := range m.draining {
				if pending == g {
					copy(m.draining[i:], m.draining[i+1:])
					m.draining[len(m.draining)-1] = nil
					m.draining = m.draining[:len(m.draining)-1]
					break
				}
			}
		}
	}
}

func (m *MainOrigins) Status() MainOriginStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	status := MainOriginStatus{
		Instance: m.instance, Current: m.current.MainOriginGeneration,
		Draining: make([]MainOriginGeneration, 0, len(m.draining)), PersistenceUncertain: m.uncertain,
	}
	for _, g := range m.draining {
		status.Draining = append(status.Draining, g.MainOriginGeneration)
	}
	return status
}

// Switch commits only a verified candidate. Expected instance and generation
// make an operator decision on stale evidence fail after a switch or restart.
func (m *MainOrigins) Switch(ctx context.Context, origin, instance string, generation uint64) error {
	if !m.candidates[origin] {
		return ErrMainOriginConfig
	}
	m.switchMu.Lock()
	defer m.switchMu.Unlock()
	before := m.Status()
	if before.PersistenceUncertain {
		return ErrPersistenceUncertain
	}
	if instance != before.Instance || generation != before.Current.Generation {
		return ErrMainOriginConflict
	}
	if origin == before.Current.Origin {
		return nil
	}
	next := newMainOriginGeneration(origin, generation+1)
	probe, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	verified := m.preflight(probe, next)
	next.closeIdle() // Do not inherit preflight connections into user traffic.
	if !verified || probe.Err() != nil {
		return ErrMainOriginRejected
	}
	if err := m.save(origin); err != nil {
		if writeCommitted(err) {
			m.mu.Lock()
			m.uncertain = true
			m.mu.Unlock()
			return ErrPersistenceUncertain
		}
		return ErrMainOriginSave
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	old := m.current
	m.current = next
	old.closeIdle()
	if old.ActiveAuth != 0 || old.ActiveWallet != 0 {
		m.draining = append(m.draining, old)
	}
	return nil
}

func (m *MainOrigins) preflight(ctx context.Context, g *mainOriginGeneration) bool {
	var health struct {
		Status string `json:"status"`
	}
	if !originProbe(ctx, g.auth, http.MethodGet, g.Origin+"/health", "", "", http.StatusOK, &health) || health.Status != "ok" {
		return false
	}
	if !originAuthProbe(ctx, g, "/api/v1/auth/me", "Authorization header is required") {
		return false
	}
	if m.studio {
		for _, path := range []string{mainGroupListPath, "/api/v1/admin/groups/1/model-allowlist-candidates"} {
			if !originAuthProbe(ctx, g, path, "Authorization required") {
				return false
			}
		}
	}
	if m.wallet != "" {
		var rejection originRejection
		// This is malformed JSON, so native Main must reject it before invoking
		// the synchronization. The exact rejection also proves the existing
		// wallet capability is recognized on this private route (not a 404).
		if !originProbe(ctx, g.wallet, http.MethodPost, g.Origin+walletSnapshotPath, m.wallet, "[", http.StatusBadRequest, &rejection) ||
			rejection.Code != http.StatusBadRequest || rejection.Message != walletSnapshotRejected {
			return false
		}
	}
	return true
}

func originAuthProbe(ctx context.Context, g *mainOriginGeneration, path, message string) bool {
	var challenge struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	return originProbe(ctx, g.auth, http.MethodGet, g.Origin+path, "", "", http.StatusUnauthorized, &challenge) &&
		challenge.Code == "UNAUTHORIZED" && challenge.Message == message
}

type originRejection struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func originProbe(ctx context.Context, client *http.Client, method, endpoint, bearer, body string, expect int, result any) bool {
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return false
	}
	req.GetBody = nil
	req.Header.Set("Accept", "application/json")
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	mediaType, _, parseErr := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if resp.StatusCode != expect || parseErr != nil || mediaType != "application/json" {
		return false
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4097))
	return err == nil && len(data) <= 4096 && json.Unmarshal(data, result) == nil
}
