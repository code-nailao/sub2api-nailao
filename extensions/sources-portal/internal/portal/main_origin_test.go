package portal

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const testBridgeCapability = "synthetic-wallet-test-token"

func mainOriginFixture(t *testing.T, handle http.HandlerFunc) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(handle)
	t.Cleanup(server.Close)
	return server
}

func fixtureMainProbe(w http.ResponseWriter, r *http.Request) bool {
	switch {
	case r.URL.Path == "/health":
		jsonResponse(w, http.StatusOK, map[string]string{"status": "ok"})
	case r.Header.Get("Authorization") == "":
		message := "Authorization required"
		if r.URL.Path == "/api/v1/auth/me" {
			message = "Authorization header is required"
		}
		jsonResponse(w, http.StatusUnauthorized, map[string]string{"code": "UNAUTHORIZED", "message": message})
	case r.URL.Path == walletSnapshotPath:
		body, _ := io.ReadAll(r.Body)
		if string(body) != "[" {
			return false
		}
		if r.Header.Get("Authorization") != "Bearer "+testBridgeCapability {
			http.NotFound(w, r)
			return true
		}
		jsonResponse(w, http.StatusBadRequest, originRejection{Code: http.StatusBadRequest, Message: walletSnapshotRejected})
	default:
		return false
	}
	return true
}

func receiveMainOrigin[T any](t *testing.T, channel <-chan T) T {
	t.Helper()
	select {
	case value := <-channel:
		return value
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for origin switch test")
		var zero T
		return zero
	}
}

func originRequest() *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/studio", nil)
	r.Header.Set("Authorization", "Bearer synthetic-admin")
	return r
}

func TestMainOriginSwitchDrainsBothPoolsAndDoesNotReplayUnknownWrite(t *testing.T) {
	oldWrite, oldWallet, oldRead := make(chan struct{}, 1), make(chan struct{}, 1), make(chan struct{}, 1)
	releaseWrite, releaseWallet, releaseRead := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var writeOnce, walletOnce, readOnce sync.Once
	doneWrite := func() { writeOnce.Do(func() { close(releaseWrite) }) }
	doneWallet := func() { walletOnce.Do(func() { close(releaseWallet) }) }
	doneRead := func() { readOnce.Do(func() { close(releaseRead) }) }
	var oldWrites, newWrites, newWallets atomic.Int32
	var remoteWarm, remoteWrite atomic.Value
	old := mainOriginFixture(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/me":
			remoteWarm.Store(r.RemoteAddr)
			jsonResponse(w, 200, map[string]any{"code": 0, "data": "old"})
		case "/api/v1/keys/1":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"code":0,"data":`))
			w.(http.Flusher).Flush()
			oldRead <- struct{}{}
			select {
			case <-releaseRead:
			case <-r.Context().Done():
				return
			}
			_, _ = w.Write([]byte(`"still old"}`))
		case "/api/v1/keys":
			oldWrites.Add(1)
			remoteWrite.Store(r.RemoteAddr)
			if body, err := io.ReadAll(r.Body); err != nil || !json.Valid(body) || r.Header.Get("Idempotency-Key") != "stable-operation" {
				t.Error("original write did not reach old Main intact")
			}
			oldWrite <- struct{}{}
			select {
			case <-releaseWrite:
			case <-r.Context().Done():
				return
			}
			conn, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			_ = conn.Close() // the request was accepted; its result is unknown
		case walletSnapshotPath:
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"code":0,"data":`))
			w.(http.Flusher).Flush()
			oldWallet <- struct{}{}
			select {
			case <-releaseWallet:
			case <-r.Context().Done():
				return
			}
			_, _ = w.Write([]byte(`{"synchronized":true}}`))
		default:
			http.NotFound(w, r)
		}
	})
	candidate := mainOriginFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if fixtureMainProbe(w, r) {
			return
		}
		switch r.URL.Path {
		case "/api/v1/keys":
			newWrites.Add(1)
			jsonResponse(w, 200, map[string]any{"code": 0, "data": "new"})
		case "/api/v1/auth/me":
			jsonResponse(w, 200, map[string]any{"code": 0, "data": "new"})
		case walletSnapshotPath:
			newWallets.Add(1)
			jsonResponse(w, 200, map[string]any{"code": 0, "data": map[string]bool{"synchronized": true}})
		default:
			http.NotFound(w, r)
		}
	})
	// A failed assertion must never keep httptest.Server.Close blocked.
	defer doneWrite()
	defer doneWallet()
	defer doneRead()
	dir := t.TempDir()
	switcher, err := OpenMainOrigins(dir, old.URL, candidate.URL, testBridgeCapability, true)
	if err != nil {
		t.Fatal(err)
	}
	server := &Server{MainOrigins: switcher}
	bridge := NewWalletBridge(old.URL, testBridgeCapability)
	bridge.MainOrigins = switcher
	store, err := OpenStore(dir, make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	var warm string
	if err := server.mainAPI(originRequest(), http.MethodGet, "/api/v1/auth/me", nil, "", &warm); err != nil || warm != "old" {
		t.Fatalf("warm old keep-alive: result=%q err=%v", warm, err)
	}
	writeResult, bridgeResult := make(chan error, 1), make(chan error, 1)
	go func() {
		writeResult <- server.mainAPI(originRequest(), http.MethodPost, "/api/v1/keys", map[string]string{"name": "example"}, "stable-operation", nil)
	}()
	go func() { bridgeResult <- bridge.Push(context.Background(), store) }()
	receiveMainOrigin(t, oldWrite)
	receiveMainOrigin(t, oldWallet)
	readResult := make(chan error, 1)
	go func() {
		var body string
		err := server.mainAPI(originRequest(), http.MethodGet, "/api/v1/keys/1", nil, "", &body)
		if err == nil && body != "still old" {
			err = errors.New("old identity request got wrong body")
		}
		readResult <- err
	}()
	receiveMainOrigin(t, oldRead)
	if remoteWarm.Load() != remoteWrite.Load() {
		t.Fatal("unknown write needs a reused HTTP connection to exercise the replay guard")
	}
	before := switcher.Status()
	if err := switcher.Switch(context.Background(), candidate.URL, before.Instance, before.Current.Generation); err != nil {
		t.Fatal(err)
	}
	after := switcher.Status()
	if after.Instance != before.Instance || after.Current.Origin != candidate.URL || after.Current.Generation != 2 || len(after.Draining) != 1 || after.Draining[0].ActiveAuth != 2 || after.Draining[0].ActiveWallet != 1 {
		t.Fatalf("switch did not report both old pools: %#v", after)
	}
	var got string
	if err := server.mainAPI(originRequest(), http.MethodGet, "/api/v1/auth/me", nil, "", &got); err != nil || got != "new" {
		t.Fatalf("new identity request did not go to new Main: result=%q err=%v", got, err)
	}
	doneWrite()
	if err := receiveMainOrigin(t, writeResult); !errors.Is(err, ErrTransport) {
		t.Fatalf("unknown write must return its own error: %v", err)
	}
	doneRead()
	if err := receiveMainOrigin(t, readResult); err != nil {
		t.Fatalf("in-flight identity response was interrupted: %v", err)
	}
	if status := switcher.Status(); len(status.Draining) != 1 || status.Draining[0].ActiveAuth != 0 || status.Draining[0].ActiveWallet != 1 {
		t.Fatalf("wallet body still drains after identity ended: %#v", status)
	}
	doneWallet()
	if err := receiveMainOrigin(t, bridgeResult); err != nil {
		t.Fatalf("in-flight wallet response was interrupted: %v", err)
	}
	if status := switcher.Status(); len(status.Draining) != 0 {
		t.Fatalf("old generations should be closed: %#v", status)
	}
	if err := bridge.Push(context.Background(), store); err != nil {
		t.Fatal(err)
	}
	if oldWrites.Load() != 1 || newWrites.Load() != 0 || newWallets.Load() != 1 {
		t.Fatalf("unexpected replay or missing new wallet write: old writes=%d new writes=%d new wallet=%d", oldWrites.Load(), newWrites.Load(), newWallets.Load())
	}
	reopened, err := OpenMainOrigins(dir, old.URL, candidate.URL, testBridgeCapability, true)
	if err != nil || reopened.Status().Current.Origin != candidate.URL || reopened.Status().Instance == before.Instance {
		t.Fatalf("committed origin was not restored with fresh process identity: %v", err)
	}
}

func TestMainOriginSwitchPreservesCurrentOnProbeOrWriteFailure(t *testing.T) {
	var redirects atomic.Int32
	notCandidate := mainOriginFixture(t, func(w http.ResponseWriter, r *http.Request) {
		redirects.Add(1)
		jsonResponse(w, 200, map[string]string{"status": "ok"})
	})
	redirect := mainOriginFixture(t, func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, notCandidate.URL, 307) })
	unauthenticatedWallet := mainOriginFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == walletSnapshotPath {
			http.NotFound(w, r)
			return
		}
		fixtureMainProbe(w, r)
	})
	servingOnly := mainOriginFixture(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == mainGroupListPath {
			http.Error(w, "administration must use the background owner", 503)
			return
		}
		fixtureMainProbe(w, r)
	})
	service := mainOriginFixture(t, func(w http.ResponseWriter, r *http.Request) { fixtureMainProbe(w, r) })
	dir := t.TempDir()
	bootstrap := "http://main-legacy.internal"
	m, err := OpenMainOrigins(dir, bootstrap, redirect.URL+","+unauthenticatedWallet.URL+","+servingOnly.URL+","+service.URL, testBridgeCapability, true)
	if err != nil {
		t.Fatal(err)
	}
	before := m.Status()
	tests := []struct {
		endpoint string
		want     error
	}{
		{notCandidate.URL, ErrMainOriginConfig},
		{redirect.URL, ErrMainOriginRejected},
		{unauthenticatedWallet.URL, ErrMainOriginRejected},
		{servingOnly.URL, ErrMainOriginRejected},
	}
	for _, test := range tests {
		if err := m.Switch(context.Background(), test.endpoint, before.Instance, before.Current.Generation); !errors.Is(err, test.want) {
			t.Fatalf("candidate returned %v, wanted %v", err, test.want)
		}
	}
	if redirects.Load() != 0 {
		t.Fatal("unapproved or redirected origin received a request")
	}
	if err := m.Switch(context.Background(), service.URL, "old-process", before.Current.Generation); !errors.Is(err, ErrMainOriginConflict) {
		t.Fatalf("stale operator evidence should fail: %v", err)
	}
	m.save = func(string) error { return errors.New("test disk failure") }
	if err := m.Switch(context.Background(), service.URL, before.Instance, before.Current.Generation); !errors.Is(err, ErrMainOriginSave) {
		t.Fatalf("failed persistence should block switch: %v", err)
	}
	if status := m.Status(); status.Current != before.Current || len(status.Draining) != 0 || status.PersistenceUncertain {
		t.Fatalf("failed switch changed live state: %#v", status)
	}
	m.save = func(string) error { return &committedWriteError{cause: errors.New("test directory sync failure")} }
	if err := m.Switch(context.Background(), service.URL, before.Instance, before.Current.Generation); !errors.Is(err, ErrPersistenceUncertain) {
		t.Fatalf("uncertain persistence should be reported: %v", err)
	}
	if status := m.Status(); status.Current != before.Current || len(status.Draining) != 0 || !status.PersistenceUncertain {
		t.Fatalf("uncertain persistence must retain live current and block retirement evidence: %#v", status)
	}
	if _, err := os.Stat(filepath.Join(dir, mainOriginStateFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed switch unexpectedly saved selection: %v", err)
	}
}

func TestMainOriginSelectionRejectsUnapprovedOrUnsafeCandidates(t *testing.T) {
	const valid = "http://127.0.0.1:8100"
	for _, raw := range []string{
		"http://alias.internal:8100", "http://169.254.1.2:80", "http://0.0.0.0:80", "http://192.0.2.1:80",
		"http://127.0.0.1", "http://127.0.0.1:0", "http://127.0.0.1:08100", "http://127.0.0.1:65536", "http://127.0.0.1:8100/path",
		"https://127.0.0.1:8100", "http://127.0.0.1:8100?", "http://127.0.0.1:8100#", "http://user@127.0.0.1:8100", "http://[::ffff:127.0.0.1]:8100",
		valid + "," + valid, valid + ",",
	} {
		if _, err := OpenMainOrigins(t.TempDir(), "http://legacy.internal", raw, "", false); !errors.Is(err, ErrMainOriginConfig) {
			t.Fatalf("invalid origin configuration %q accepted", raw)
		}
	}
	dir := t.TempDir()
	const saved = "http://[::1]:8100"
	path := filepath.Join(dir, mainOriginStateFile)
	if err := writeJSONAtomic(path, mainOriginSelection{Version: 1, Origin: saved}); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenMainOrigins(dir, "http://legacy.internal", valid, "", false); !errors.Is(err, ErrMainOriginConfig) {
		t.Fatalf("origin removed from allowlist was accepted: %v", err)
	}
	if m, err := OpenMainOrigins(dir, "http://legacy.internal", saved, "", false); err != nil || m.Status().Current.Origin != saved {
		t.Fatalf("approved exact IPv6 origin was not loaded: %v", err)
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenMainOrigins(dir, "http://legacy.internal", saved, "", false); !errors.Is(err, ErrMainOriginConfig) {
		t.Fatalf("selection not restricted to owner: %v", err)
	}
}

func TestMainOriginSwitchClosesOldIdleConnections(t *testing.T) {
	closed := make(chan struct{}, 4)
	old := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == walletSnapshotPath {
			jsonResponse(w, 200, map[string]any{"code": 0, "data": map[string]bool{"synchronized": true}})
		} else {
			jsonResponse(w, 200, map[string]any{"code": 0, "data": "old"})
		}
	}))
	old.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateClosed {
			closed <- struct{}{}
		}
	}
	old.Start()
	defer old.Close()
	candidate := mainOriginFixture(t, func(w http.ResponseWriter, r *http.Request) { fixtureMainProbe(w, r) })
	m, err := OpenMainOrigins(t.TempDir(), old.URL, candidate.URL, testBridgeCapability, false)
	if err != nil {
		t.Fatal(err)
	}
	bridge := NewWalletBridge(old.URL, testBridgeCapability)
	bridge.MainOrigins = m
	store, err := OpenStore(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	server := Server{MainOrigins: m}
	if err := server.mainAPI(originRequest(), http.MethodGet, "/api/v1/auth/me", nil, "", nil); err != nil {
		t.Fatal(err)
	}
	if err := bridge.Push(context.Background(), store); err != nil {
		t.Fatal(err)
	}
	select {
	case <-closed:
		t.Fatal("old pool closed before the switch")
	default:
	}
	status := m.Status()
	if err := m.Switch(context.Background(), candidate.URL, status.Instance, status.Current.Generation); err != nil {
		t.Fatal(err)
	}
	receiveMainOrigin(t, closed)
	receiveMainOrigin(t, closed)
}
