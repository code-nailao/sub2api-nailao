// Run from backend with go run. Discover tests from the files selected by
// the Go toolchain, not a naming convention or a hand-maintained prefix.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

const service = "./internal/service"

var required = []string{
	"TestVerifiedNativePostgresConcurrency",
	"TestVerifiedNativePostgresAuditRollback",
	"TestVerifiedNativePostgresCommittedReceiptRecovery",
	"TestInvoiceRefundPostgres",
	"TestRechargePostgresRechecksSettingsAfterProviderWait",
	"TestProviderPausePostgresRejectsSelectedInstanceAfterConcurrentPause",
}

func files(tags string) (map[string]bool, error) {
	cmd := exec.Command("go", "list", "-mod=readonly", "-tags="+tags, "-json=TestGoFiles,XTestGoFiles", service)
	cmd.Stderr = os.Stderr
	raw, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	var list struct{ TestGoFiles, XTestGoFiles []string }
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, err
	}
	out := make(map[string]bool)
	for _, file := range append(list.TestGoFiles, list.XTestGoFiles...) {
		out[file] = true
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("empty file list for %s", tags)
	}
	return out, nil
}

func testNames(path string) ([]string, error) {
	f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, decl := range f.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil {
			continue
		}
		name := fn.Name.Name
		suffix, test := strings.CutPrefix(name, "Test")
		first, _ := utf8.DecodeRuneInString(suffix)
		if test && !unicode.IsLower(first) && name != "TestMain" {
			names = append(names, name)
		}
	}
	return names, nil
}

func discover() ([]string, error) {
	both, err := files("unit,integration")
	if err != nil {
		return nil, err
	}
	for _, tags := range []string{"unit", "integration"} {
		single, err := files(tags)
		if err != nil {
			return nil, err
		}
		for file := range single {
			delete(both, file)
		}
	}
	var names []string
	for file := range both {
		tests, err := testNames(filepath.Join(service, file))
		if err != nil {
			return nil, err
		}
		names = append(names, tests...)
	}
	sort.Strings(names)
	for _, name := range required {
		i := sort.SearchStrings(names, name)
		if i == len(names) || names[i] != name {
			return nil, fmt.Errorf("missing combined-tag regression: %s", name)
		}
	}
	return names, nil
}

func verify(stream io.Reader, names []string) error {
	if len(names) == 0 {
		return fmt.Errorf("empty combined-tag test list")
	}
	passes := make(map[string]int)
	dec := json.NewDecoder(stream)
	for {
		var e struct{ Action, Test string }
		if err := dec.Decode(&e); err == io.EOF {
			break
		} else if err != nil {
			return err
		}
		switch e.Action {
		case "skip", "fail":
			return fmt.Errorf("unexpected %s: %s", e.Action, e.Test)
		case "pass":
			if e.Test != "" && !strings.Contains(e.Test, "/") {
				passes[e.Test]++
			}
		}
	}
	for _, name := range names {
		if passes[name] != 1 {
			return fmt.Errorf("expected one pass for %s, got %d", name, passes[name])
		}
	}
	if len(passes) != len(names) {
		return fmt.Errorf("unexpected combined-tag test set")
	}
	return nil
}

func run() error {
	names, err := discover()
	if err != nil {
		return err
	}
	fmt.Println("Combined PostgreSQL regressions:", strings.Join(names, " "))
	var patterns []string
	for _, name := range names {
		patterns = append(patterns, regexp.QuoteMeta(name))
	}
	cmd := exec.Command("go", "test", "-mod=readonly", "-tags=unit,integration", "-json", "-count=1",
		"-run", "^("+strings.Join(patterns, "|")+")$", service)
	cmd.Stderr = os.Stderr
	raw, err := cmd.Output()
	if err != nil {
		// This is the isolated test process, never a production database.
		os.Stderr.Write(raw)
		return err
	}
	return verify(bytes.NewReader(raw), names)
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
