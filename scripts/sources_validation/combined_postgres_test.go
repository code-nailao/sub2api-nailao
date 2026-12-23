package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNoPrefixAssumption(t *testing.T) {
	path := filepath.Join(t.TempDir(), "different_test.go")
	if err := os.WriteFile(path, []byte("package service\nfunc TestNewCase(t *testing.T) {}\nfunc Testhelper() {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	names, err := testNames(path)
	if err != nil || len(names) != 1 || names[0] != "TestNewCase" {
		t.Fatal(names, err)
	}
}

func TestExactExecution(t *testing.T) {
	const pass = `{"Action":"pass","Test":"TestNewCase"}`
	names := []string{"TestNewCase"}
	if err := verify(strings.NewReader(pass), names); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "invalid", pass + pass, pass + `{"Action":"skip","Test":"TestNewCase/sub"}`,
		pass + `{"Action":"fail"}`, `{"Action":"pass","Test":"TestOldCase"}`} {
		if verify(strings.NewReader(bad), names) == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
	if verify(strings.NewReader(""), nil) == nil {
		t.Fatal("empty selection accepted")
	}
}
