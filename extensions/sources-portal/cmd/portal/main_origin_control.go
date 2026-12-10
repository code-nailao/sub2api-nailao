package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"sources.local/portal/internal/portal"
)

const (
	mainOriginStatusFlag = "-main-origin-status"
	mainOriginSwitchFlag = "-switch-main-origin"
	mainOriginControlDir = "main-origin-control"
	mainOriginSocket     = "control.sock"
	errMainOriginControl = "Main origin control unavailable"
)

type mainOriginCommand struct {
	Origin     string `json:"origin"`
	Instance   string `json:"portal_instance"`
	Generation uint64 `json:"generation"`
}

func mainOriginSocketPath(dir string) string {
	return filepath.Join(dir, mainOriginControlDir, mainOriginSocket)
}

// Require a path to be owned by the process user and to have the expected
// type and permissions. Lstat rejects symlinks in the final component.
func ownedControlPath(path string, mode, forbidden os.FileMode) (bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	owner, ok := info.Sys().(*syscall.Stat_t)
	if info.Mode().Type() != mode || info.Mode().Perm()&forbidden != 0 || !ok || int(owner.Uid) != os.Geteuid() {
		return false, errors.New(errMainOriginControl)
	}
	return true, nil
}

func checkMainOriginControl(dir string) error {
	// Use the same ordinary, absolute path for Lstat and for the socket.
	// A trailing slash or dot component could hide a final symlink.
	if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir {
		return errors.New(errMainOriginControl)
	}
	// Checking only the control subdirectory would allow a writer of the
	// state directory to replace the whole subdirectory (or the selection).
	// The operator must also control the ancestors of the state directory.
	if exists, err := ownedControlPath(dir, os.ModeDir, 0022); err != nil || !exists {
		return errors.New(errMainOriginControl)
	}
	path := mainOriginSocketPath(dir)
	if _, err := ownedControlPath(filepath.Dir(path), os.ModeDir, 0077); err != nil {
		return err
	}
	_, err := ownedControlPath(path, os.ModeSocket, 0077)
	return err
}

// The caller already owns Portal's state lock, so a private socket at this
// path can only belong to the previous process and may be replaced.
func listenMainOriginControl(dir string) (net.Listener, error) {
	if err := checkMainOriginControl(dir); err != nil {
		return nil, err
	}
	path := mainOriginSocketPath(dir)
	if err := os.Mkdir(filepath.Dir(path), 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	listener, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0600); err != nil {
		_ = listener.Close()
		return nil, err
	}
	return listener, nil
}

func mainOriginControlHandler(origins *portal.MainOrigins) http.Handler {
	mux := http.NewServeMux()
	status := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(origins.Status())
	}
	mux.HandleFunc("GET /status", status)
	mux.HandleFunc("POST /switch", func(w http.ResponseWriter, r *http.Request) {
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		decoder.DisallowUnknownFields()
		var input mainOriginCommand
		if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF || input.Origin == "" || input.Instance == "" || input.Generation == 0 {
			http.Error(w, "invalid Main origin command", http.StatusBadRequest)
			return
		}
		if err := origins.Switch(r.Context(), input.Origin, input.Instance, input.Generation); err != nil {
			code := http.StatusConflict
			if errors.Is(err, portal.ErrMainOriginConfig) {
				code = http.StatusBadRequest
			}
			http.Error(w, err.Error(), code)
			return
		}
		status(w, r)
	})
	return mux
}

func runMainOriginControl(ctx context.Context, listener net.Listener, origins *portal.MainOrigins, logger *log.Logger) {
	server := &http.Server{Handler: mainOriginControlHandler(origins), ReadTimeout: 3 * time.Second, WriteTimeout: 15 * time.Second, MaxHeaderBytes: 4096}
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		<-ctx.Done()
		// Wait for an accepted switch to finish before releasing the state lock.
		_ = server.Shutdown(context.Background())
	}()
	if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Print(errMainOriginControl)
	}
	<-stopped
}

func mainOriginCLI(args []string, dir string, stdout, stderr io.Writer) int {
	fail := func(message string) int { fmt.Fprintln(stderr, message); return 1 }
	if dir == "" || checkMainOriginControl(dir) != nil {
		return fail(errMainOriginControl)
	}
	method, path := http.MethodGet, "/status"
	var body io.Reader
	if args[0] == mainOriginSwitchFlag {
		generation, err := strconv.ParseUint(args[3], 10, 64)
		if err != nil || generation == 0 {
			return fail("expected positive Main origin generation")
		}
		raw, _ := json.Marshal(mainOriginCommand{Origin: args[1], Instance: args[2], Generation: generation})
		method, path, body = http.MethodPost, "/switch", bytes.NewReader(raw)
	}
	client := &http.Client{Timeout: 16 * time.Second, Transport: &http.Transport{DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", mainOriginSocketPath(dir))
		}}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequest(method, "http://localhost"+path, body)
	if err != nil {
		return fail(errMainOriginControl)
	}
	res, err := client.Do(req)
	if err != nil {
		return fail(errMainOriginControl)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, (16<<10)+1))
	if err != nil || len(raw) > 16<<10 {
		return fail(errMainOriginControl)
	}
	if res.StatusCode != http.StatusOK {
		return fail(string(bytes.TrimSpace(raw)))
	}
	_, _ = stdout.Write(raw)
	return 0
}
