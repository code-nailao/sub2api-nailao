package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"sync"
	"syscall"
	"testing"

	"sources.local/portal/internal/portal"
)

func TestMainOriginSwitchStartupCheckIsReadOnly(t *testing.T) {
	f := newCheckFixture(t)
	f.env["SUB_INTERNAL_ORIGIN_CANDIDATES"] = "http://127.0.0.1:1"
	writeFile(t, filepath.Join(f.dir, "main-origin.json"), `{"version":1,"origin":"http://127.0.0.1:1"}`, 0600)
	before := treeSnapshot(t, f.root)
	if code, _, stderr := runCheck(f); code != 0 {
		t.Fatalf("config check unexpectedly tried to connect or bind: code=%d stderr=%q", code, stderr)
	}
	if after := treeSnapshot(t, f.root); !reflect.DeepEqual(before, after) {
		t.Fatal("check changed the selection, socket or other state")
	}
	f.env["SUB_INTERNAL_ORIGIN_CANDIDATES"] = "http://127.0.0.1:2"
	if code, _, stderr := runCheck(f); code != 1 || stderr != portal.ErrMainOriginConfig.Error()+"\n" {
		t.Fatalf("expected fail-closed saved origin check: code=%d stderr=%q", code, stderr)
	}
}

func TestMainOriginControlRejectsUnsafeStateBeforeStartup(t *testing.T) {
	for _, name := range []string{"group-writable", "other-writable", "symlink", "symlink-with-trailing-slash", "dot-component", "missing"} {
		t.Run(name, func(t *testing.T) {
			f := newCheckFixture(t)
			f.env["SUB_INTERNAL_ORIGIN_CANDIDATES"] = "http://127.0.0.1:1"
			switch name {
			case "group-writable", "other-writable":
				mode := os.FileMode(0770)
				if name == "other-writable" {
					mode = 0702
				}
				if err := os.Chmod(f.dir, mode); err != nil {
					t.Fatal(err)
				}
			case "symlink", "symlink-with-trailing-slash":
				link := filepath.Join(f.root, "linked-state")
				if err := os.Symlink(f.dir, link); err != nil {
					t.Fatal(err)
				}
				if name == "symlink-with-trailing-slash" {
					link += string(os.PathSeparator)
				}
				f.env["PORTAL_DATA_DIR"] = link
			case "dot-component":
				f.env["PORTAL_DATA_DIR"] = f.dir + string(os.PathSeparator) + "."
			case "missing":
				f.env["PORTAL_DATA_DIR"] = filepath.Join(f.root, "not-provisioned")
			}
			before := treeSnapshot(t, f.root)
			if code, _, stderr := runCheck(f); code != 1 || stderr != errMainOriginControl+"\n" {
				t.Fatalf("startup check accepted unsafe state: code=%d stderr=%q", code, stderr)
			}
			if setup, err := prepare(f.getenv, startState); err == nil {
				setup.close()
				t.Fatal("normal startup accepted unsafe state")
			} else if err.Error() != errMainOriginControl {
				t.Fatal(err)
			}
			if after := treeSnapshot(t, f.root); !sameTree(before, after) {
				t.Fatal("unsafe state path was changed despite startup rejection")
			}
		})
	}
}

func TestMainOriginControlRejectsStateOwnedByAnotherUser(t *testing.T) {
	// An unprivileged test cannot Chown a temp directory. The filesystem
	// root normally already has a different owner and is only inspected.
	dir := string(os.PathSeparator)
	if os.Geteuid() == 0 {
		dir = t.TempDir()
		if err := os.Chown(dir, 1, -1); err != nil {
			t.Fatal(err)
		}
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if int(info.Sys().(*syscall.Stat_t).Uid) == os.Geteuid() {
		t.Skip("no differently owned directory available to inspect")
	}
	if err := checkMainOriginControl(dir); err == nil {
		t.Fatal("accepted a state directory owned by another user")
	}
}

func TestMainOriginLocalControlAndPersistedRestart(t *testing.T) {
	// UNIX-domain paths have a short, OS-dependent length limit.
	dir, err := os.MkdirTemp("/tmp", "po-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	f := newCheckFixture(t)
	f.dir, f.env["PORTAL_DATA_DIR"] = dir, dir
	f.env["INTELLIGENCE_INITIALIZE_EMPTY"] = "1"
	delete(f.env, "STUDIO_CONFIG_FILE")
	delete(f.env, "PORTAL_HOME_DIR")
	main := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/health":
			_, _ = io.WriteString(w, `{"status":"ok"}`)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/auth/me" && r.Header.Get("Authorization") == "":
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"code":"UNAUTHORIZED","message":"Authorization header is required"}`)
		case r.Method == http.MethodPost && r.URL.Path == "/internal/sources-wallet/snapshot" && r.Header.Get("Authorization") == "Bearer "+testOtherKey:
			b, _ := io.ReadAll(r.Body)
			if string(b) != "[" {
				t.Error("wallet preflight must not send a writeable snapshot")
			}
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"code":400,"message":"Invalid wallet snapshot"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer main.Close()
	f.env["SUB_INTERNAL_ORIGIN_CANDIDATES"] = main.URL
	setup, err := prepare(f.getenv, startState)
	if err != nil {
		t.Fatal(err)
	}
	if setup.control == nil || setup.server.MainOrigins == nil || setup.svc.Bridge.MainOrigins != setup.server.MainOrigins {
		setup.close()
		t.Fatal("server startup did not share a single manager between both pools")
	}
	ctx, stop := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		runMainOriginControl(ctx, setup.control, setup.server.MainOrigins, log.New(io.Discard, "", 0))
	}()
	var closeOnce sync.Once
	closePortal := func() { closeOnce.Do(func() { stop(); <-stopped; setup.close() }) }
	defer closePortal()

	// The control endpoints are never registered on the public listener.
	for _, req := range []struct{ method, path string }{{"GET", "/status"}, {"POST", "/switch"}} {
		resp := httptest.NewRecorder()
		setup.server.Handler().ServeHTTP(resp, httptest.NewRequest(req.method, req.path, nil))
		if resp.Code != http.StatusNotFound {
			t.Fatalf("public listener answered control %s %s with %d", req.method, req.path, resp.Code)
		}
	}
	call := func(args ...string) portal.MainOriginStatus {
		t.Helper()
		var out, errs bytes.Buffer
		if code := run(args, f.getenv, &out, &errs); code != 0 {
			t.Fatalf("control failed: %s", errs.String())
		}
		var status portal.MainOriginStatus
		if err := json.Unmarshal(out.Bytes(), &status); err != nil {
			t.Fatal(err)
		}
		return status
	}
	before := call(mainOriginStatusFlag)
	if before.Current.Origin != f.getenv("SUB_INTERNAL_ORIGIN") {
		t.Fatal("initial origin did not preserve bootstrap")
	}
	after := call(mainOriginSwitchFlag, main.URL, before.Instance, strconv.FormatUint(before.Current.Generation, 10))
	if after.Current.Origin != main.URL || after.Current.Generation != before.Current.Generation+1 || after.Instance != before.Instance {
		t.Fatalf("local command did not switch both pools: %#v", after)
	}
	if fi, err := os.Stat(mainOriginSocketPath(dir)); err != nil || fi.Mode().Perm() != 0600 {
		t.Fatalf("control socket not private: %v", err)
	}
	// A well-permissioned listener is not sufficient when another user can
	// replace its containing path. The CLI must decline even a live socket.
	if err := os.Chmod(dir, 0770); err != nil {
		t.Fatal(err)
	}
	var out, errs bytes.Buffer
	code := run([]string{mainOriginStatusFlag}, f.getenv, &out, &errs)
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if code != 1 || out.Len() != 0 || errs.String() != errMainOriginControl+"\n" {
		t.Fatalf("CLI accepted unsafe state: code=%d stdout=%q stderr=%q", code, out.String(), errs.String())
	}
	closePortal()
	if _, err := os.Stat(mainOriginSocketPath(dir)); !os.IsNotExist(err) {
		t.Fatal("shutdown did not remove socket")
	}
	second, err := prepare(f.getenv, startState)
	if err != nil {
		t.Fatal(err)
	}
	defer second.close()
	if status := second.server.MainOrigins.Status(); status.Current.Origin != main.URL || status.Instance == after.Instance {
		t.Fatalf("restart used wrong selection or reused old identity: %#v", status)
	}
}
