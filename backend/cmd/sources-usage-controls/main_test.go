package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestClosedDay(t *testing.T) {
	args := []string{"-date", "2024-02-29", "-as-of", "2024-02-29T16:00:00Z"}
	o, err := parseOptions(args)
	require.NoError(t, err)
	require.Equal(t, "2024-02-28T16:00:00Z", o.start.UTC().Format(time.RFC3339))
	require.True(t, o.end.Equal(o.cutoff))
	for _, s := range []string{"2024-02-29T16:00:00.123456789Z", "2024-03-01T00:00:00+08:00", "2024-02-29T11:00:00-05:00"} {
		_, err = parseOptions([]string{"-date", o.date, "-as-of", s})
		require.NoError(t, err)
	}
	for _, s := range []string{"", "2024-02-29T15:59:59.999999999Z", "2024-03-01", "2024-03-01T00:00:00",
		"2024-03-01T00:00:00-24:00", "2024-03-01T00:00:00+01:60", "2024-03-01T00:00:00.1234567891Z"} {
		_, err = parseOptions([]string{"-date", o.date, "-as-of", s})
		require.Error(t, err)
	}
	for _, a := range [][]string{nil, {"-date", "2024-02-30", "-as-of", o.asOf},
		{"-date", "2024-2-29", "-as-of", o.asOf}, append(args, "-expect-revision="),
		append(args, "-expect-revision", "invalid"), append(args, "extra")} {
		_, err = parseOptions(a)
		require.Error(t, err)
	}
}

func TestControlFields(t *testing.T) {
	r := record{Date: "2024-02-29", Requests: json.Number("9007199254740993"), Spend: "0.0000000001"}
	b, err := json.Marshal(r)
	require.NoError(t, err)
	require.Equal(t, `{"date":"2024-02-29","requests":9007199254740993,"spend":"0.0000000001","matched":false}`, string(b))
	r.revision = &revision{AsOf: "2024-02-29T16:00:00Z", SourceRevision: strings.Repeat("a", 64)}
	b, err = json.Marshal(r)
	require.NoError(t, err)
	require.Contains(t, string(b), `"asOf":"2024-02-29T16:00:00Z","complete":false,"sourceRevision":"`)
}

func TestNoImplicitDatabase(t *testing.T) {
	args := []string{"-date", "2024-02-29", "-as-of", "2024-02-29T16:00:00Z"}
	t.Setenv("PGHOST", "not-a-socket")
	t.Setenv("PGUSER", "fixture")
	t.Setenv("PGDATABASE", "fixture")
	var out, diag bytes.Buffer
	require.ErrorContains(t, run(args, &out, &diag), "local PostgreSQL socket")
	require.Empty(t, out.String())
	require.Empty(t, diag.String())
}
