package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestIntelligenceGuardRejectsIncompleteState(t *testing.T) {
	for name, raw := range map[string]string{
		"empty": "", "object": "{}", "null": "null", "invalid": "{",
		"no version":        `{"plans":{},"runs":{},"requests":{}}`,
		"no plans":          `{"version":1,"runs":{},"requests":{}}`,
		"no runs":           `{"version":1,"plans":{},"requests":{}}`,
		"no requests":       `{"version":1,"plans":{},"runs":{}}`,
		"null plans":        `{"version":1,"plans":null,"runs":{},"requests":{}}`,
		"null runs":         `{"version":1,"plans":{},"runs":null,"requests":{}}`,
		"null requests":     `{"version":1,"plans":{},"runs":{},"requests":null}`,
		"v2 missing marker": `{"version":2,"plans":{},"runs":{},"requests":{}}`,
		"v1 with marker":    `{"version":1,"model_selection":true,"plans":{},"runs":{},"requests":{}}`,
	} {
		t.Run(name, func(t *testing.T) {
			f := newCheckFixture(t)
			file := filepath.Join(f.dir, "intelligence", "state.json")
			writeFile(t, file, raw, 0600)
			for _, flag := range []string{"", "1"} {
				f.env["INTELLIGENCE_INITIALIZE_EMPTY"] = flag
				if code, _, msg := runCheck(f); code != 1 || msg != errIntelligenceStore+"\n" {
					t.Errorf("preflight consumed corrupt state: %d", code)
				}
				setup, err := prepare(f.getenv, startState)
				if setup != nil {
					setup.close()
				}
				if err != startupError(errIntelligenceStore) {
					t.Errorf("startup consumed corrupt state")
				}
				if got, err := os.ReadFile(file); err != nil || string(got) != raw {
					t.Fatal("corrupt state changed")
				}
			}
		})
	}
}

func TestIntelligenceGuardFreshAndExistingState(t *testing.T) {
	for _, mode := range []string{"missing", "missing-file", "new", "empty-v1", "full-v1", "v2"} {
		t.Run(mode, func(t *testing.T) {
			f := newCheckFixture(t)
			dir := filepath.Join(f.dir, "intelligence")
			file := filepath.Join(dir, "state.json")
			switch mode {
			case "missing", "missing-file", "new":
				if err := os.RemoveAll(dir); err != nil {
					t.Fatal(err)
				}
				if mode == "missing-file" {
					if err := os.Mkdir(dir, 0700); err != nil {
						t.Fatal(err)
					}
				}
				if mode != "missing" {
					f.env["INTELLIGENCE_INITIALIZE_EMPTY"] = "1"
				}
			case "empty-v1":
				writeFile(t, file, `{"version":1,"plans":{},"runs":{},"requests":{}}`, 0600)
			case "v2":
				writeFile(t, file, `{"version":2,"model_selection":true,"plans":{},"runs":{},"requests":{}}`, 0600)
			}
			before := treeSnapshot(t, f.dir)
			code, _, _ := runCheck(f)
			if !sameTree(before, treeSnapshot(t, f.dir)) {
				t.Fatal("preflight wrote state")
			}
			setup, err := prepare(f.getenv, startState)
			if setup != nil {
				setup.close()
			}
			if mode == "missing" || mode == "missing-file" {
				if code != 1 || err != startupError(errIntelligenceStore) {
					t.Fatal("upgrade silently created state")
				}
				if _, err := os.Stat(file); !os.IsNotExist(err) {
					t.Fatal("unexpected file")
				}
				return
			}
			if code != 0 || err != nil {
				t.Fatal("startup rejected valid state", code, err)
			}
			raw, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			var header struct{ Version int }
			if json.Unmarshal(raw, &header) != nil || (header.Version == 2) != (mode == "v2") {
				t.Fatal("implicit upgrade")
			}
			delete(f.env, "INTELLIGENCE_INITIALIZE_EMPTY")
			next, err := prepare(f.getenv, startState)
			if err != nil {
				t.Fatal("restart", err)
			}
			defer next.close()
			if next.svc.Intelligence.Store.ModelGuard() != (mode != "v2") {
				t.Fatal("wrong model guard after restart")
			}
			if after, err := os.ReadFile(file); err != nil || !bytes.Equal(raw, after) {
				t.Fatal("restart modified state")
			}
		})
	}
}
