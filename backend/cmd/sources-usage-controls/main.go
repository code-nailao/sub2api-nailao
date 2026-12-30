// Command sources-usage-controls checks one closed day against the published
// dashboard using an explicitly selected local read-only PostgreSQL connection.
package main

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/lib/pq"
)

//go:embed control.sql
var controlSQL string

var (
	revisionForm = regexp.MustCompile("^[0-9a-f]{64}$")
	instantForm  = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]{1,9})?(Z|[+-]([01][0-9]|2[0-3]):[0-5][0-9])$`)
)

type options struct {
	date, asOf, expected string
	legacy               bool
	start, end, cutoff   time.Time
}

type record struct {
	Date     string      `json:"date"`
	Requests json.Number `json:"requests"`
	Spend    string      `json:"spend"`
	Matched  bool        `json:"matched"`
	*revision
}

type revision struct {
	AsOf           string `json:"asOf"`
	Complete       bool   `json:"complete"`
	SourceRevision string `json:"sourceRevision"`
}

func parseOptions(args []string) (options, error) {
	var o options
	f := flag.NewFlagSet("sources-usage-controls", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	f.StringVar(&o.date, "date", "", "closed day in Asia/Shanghai")
	f.StringVar(&o.asOf, "as-of", "", "common RFC3339 cutoff")
	f.Func("expect-revision", "previous sourceRevision for the same day", func(value string) error {
		if o.expected != "" || !revisionForm.MatchString(value) {
			return errors.New("invalid expected revision")
		}
		o.expected = value
		return nil
	})
	f.BoolVar(&o.legacy, "legacy", false, "emit only date, requests, spend, matched")
	if err := f.Parse(args); err != nil || f.NArg() != 0 {
		return o, errors.New("usage: sources-usage-controls -date YYYY-MM-DD -as-of RFC3339 [-expect-revision SHA256] [-legacy]")
	}
	zone, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return o, err
	}
	o.start, err = time.ParseInLocation(time.DateOnly, o.date, zone)
	if err != nil || o.start.Year() == 0 {
		return o, errors.New("invalid Beijing date")
	}
	o.end = o.start.AddDate(0, 0, 1)
	o.cutoff, err = time.Parse(time.RFC3339Nano, o.asOf)
	if err != nil || !instantForm.MatchString(o.asOf) || o.cutoff.Before(o.end) {
		return o, errors.New("as-of must be an RFC3339 instant at or after the end of the Beijing day")
	}
	return o, nil
}

func readControl(ctx context.Context, db *sql.DB, o options) (record, []string, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if err != nil {
		return record{}, nil, err
	}
	defer func() { _ = tx.Rollback() }()
	r := record{Date: o.date, revision: &revision{AsOf: o.asOf}}
	var valid, reached bool
	var gaps []string
	err = tx.QueryRowContext(ctx, controlSQL, o.start, o.end, o.cutoff.Truncate(time.Microsecond), o.date).
		Scan(&r.Requests, &r.Spend, &valid, &reached, &r.SourceRevision, pq.Array(&gaps))
	if err != nil {
		return record{}, nil, err
	}
	if !valid || !reached || !revisionForm.MatchString(r.SourceRevision) {
		return record{}, nil, errors.New("invalid contribution or future cutoff")
	}
	if err := tx.Commit(); err != nil {
		return record{}, nil, err
	}
	r.Complete = len(gaps) == 0
	if o.expected != "" && r.SourceRevision != o.expected {
		gaps = append(gaps, "revision_changed")
	}
	r.Matched = len(gaps) == 0
	if o.legacy {
		r.revision = nil
	}
	return r, gaps, nil
}

func run(args []string, out, diagnostics io.Writer) error {
	o, err := parseOptions(args)
	if err != nil {
		return err
	}
	if !filepath.IsAbs(os.Getenv("PGHOST")) || os.Getenv("PGUSER") == "" || os.Getenv("PGDATABASE") == "" {
		return errors.New("explicit local PostgreSQL socket, user and database required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	db, err := sql.Open("postgres", "connect_timeout=3 default_transaction_read_only=on search_path=pg_catalog lock_timeout=500 statement_timeout=25000 max_parallel_workers_per_gather=0")
	if err != nil {
		return errors.New("cannot open read-only connection")
	}
	defer func() { _ = db.Close() }()
	r, gaps, err := readControl(ctx, db, o)
	if err != nil {
		// Do not echo connection settings, PostgreSQL errors or row contents.
		return errors.New("cannot verify usage controls, check cutoff, source data and read access")
	}
	if len(gaps) != 0 {
		fmt.Fprintln(diagnostics, strings.Join(gaps, ","))
	}
	return json.NewEncoder(out).Encode(r)
}

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
