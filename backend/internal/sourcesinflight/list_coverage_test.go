package sourcesinflight

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestInflightFreshMemberWithoutRow(t *testing.T) {
	s, m, meter := batchFixture(t)
	now := time.Now().UTC()
	m.SetTime(now)
	a, b := s.Begin(sample()), s.Begin(sample())
	b.Attempt(31, "fixture-slot")
	writeRows(t, s, a, b)
	first := rowPrefix + member(a.row)
	require.True(t, m.Del(first))
	meter.take()
	for _, admin := range []bool{false, true} {
		for _, raw := range []string{"", "request_id=same-identifier", "request_prefix=same-ide", "model=model-a"} {
			got := s.List(t.Context(), query(t, raw, admin))
			require.True(t, got.Available)
			require.True(t, got.Truncated)
			require.Len(t, got.Items, 1)
			if admin {
				require.Equal(t, b.row, got.Items[0])
			} else {
				require.Equal(t, Record{Item: b.row.Item}, got.Items[0])
			}
		}
	}
	require.Empty(t, meter.take())
	writeRows(t, s, a)
	f := query(t, "request_id=same-identifier", false)
	repaired := s.List(t.Context(), f)
	require.True(t, repaired.Available)
	require.False(t, repaired.Truncated)
	require.Len(t, repaired.Items, 2)
	a.End()
	writeRows(t, s, a)
	ended := s.List(t.Context(), f)
	require.True(t, ended.Available)
	require.False(t, ended.Truncated)
	require.Equal(t, []Record{{Item: b.row.Item}}, ended.Items)
	// The index key survives for two leases. The score cutoff alone retires b.
	m.FastForward(leaseTTL)
	m.SetTime(now.Add(leaseTTL))
	s.heartbeat(false)
	require.True(t, m.Exists(lookupIndex(userIndex(7), f.exact, false)))
	require.False(t, m.Exists(rowPrefix+member(b.row)))
	expired := s.List(t.Context(), f)
	require.True(t, expired.Available)
	require.False(t, expired.Truncated)
	require.Equal(t, []Record{}, expired.Items)
}

func TestInflightEmptyLookupNeedsMatchingEvidence(t *testing.T) {
	s, m, meter := batchFixture(t)
	a := s.Begin(sample())
	a.Attempt(31, "fixture-slot")
	in := sample()
	in.RequestID = "client:same-ide-neighbor"
	b := s.Begin(in)
	in.UserID++
	in.RequestID = "client:same-ide-foreign"
	c := s.Begin(in)
	writeRows(t, s, a, b, c)
	scope := userIndex(7)
	id := "request_id=same-identifier"
	require.True(t, m.Del(lookupIndex(scope, a.row.RequestID, false)))
	meter.take()
	empty := func(raw string, admin, partial bool) {
		t.Helper()
		out := s.List(t.Context(), query(t, raw, admin))
		require.True(t, out.Available, raw)
		require.Equal(t, partial, out.Truncated, raw)
		require.Equal(t, []Record{}, out.Items, raw)
	}
	empty(id, false, true)
	empty("request_id=client:same-identifier", false, true)
	empty("request_id=local:same-identifier", false, false)
	empty("request_id=same-ide-absent", false, false)
	empty("request_id=same-ide-foreign", false, false)
	empty(id+"&api_key_id=12", false, false)
	empty(id+"&model=other", false, false)
	empty(id+"&user_id=7&account_id=31", true, true)
	empty(id+"&user_id=7&account_id=32", true, false)
	require.Equal(t, []Record{a.row}, s.List(t.Context(), query(t, id, true)).Items)
	require.Empty(t, meter.take())
	writeRows(t, s, a)
	require.Equal(t, []Record{{Item: a.row.Item}}, s.List(t.Context(), query(t, id, false)).Items)
	require.True(t, m.Del(lookupIndex(allIndex, a.row.RequestID, true)))
	empty("request_prefix=client:same-ide", true, true)
	empty("request_prefix=local:same-ide", true, false)
	empty("request_prefix=same-ide-absent", true, false)
	require.Len(t, s.List(t.Context(), query(t, "request_prefix=same-ide", false)).Items, 2)
	a.End()
	writeRows(t, s, a)
	// A healthy neighbor still owns the prefix, but cannot prove an exact hit.
	empty(id, false, false)
	empty(id, true, false)
}

func TestInflightLookupEvidenceValidatesBothProjections(t *testing.T) {
	s, m, _ := batchFixture(t)
	in := sample()
	in.RequestID = "client:short"
	a := s.Begin(in)
	writeRows(t, s, a)
	scope := userIndex(7)
	require.True(t, m.Del(lookupIndex(scope, in.RequestID, false)))
	personal := query(t, "request_id=short", false)
	admin := query(t, "request_id=short&user_id=7", true)
	first := s.List(t.Context(), admin)
	require.True(t, first.Available && first.Truncated)
	require.Empty(t, first.Items)
	// An absent or mispaired detail fails only the privileged read.
	key := adminPrefix + member(a.row)
	require.True(t, m.Del(key))
	require.False(t, s.List(t.Context(), admin).Available)
	bad := a.row
	bad.APIKeyID++
	_, private := listPayload(t, bad)
	require.NoError(t, m.Set(key, private))
	require.False(t, s.List(t.Context(), admin).Available)
	got := s.List(t.Context(), personal)
	require.True(t, got.Available && got.Truncated)
	require.Equal(t, []Record{}, got.Items)
	require.NoError(t, m.Set(rowPrefix+member(a.row), "invalid"))
	require.False(t, s.List(t.Context(), personal).Available)
	writeRows(t, s, a)
	require.True(t, m.Del(lookupIndex(scope, in.RequestID, false)))
	_, err := m.ZAdd(scope, float64(time.Now().UnixMilli()), "8:"+a.row.LiveID)
	require.NoError(t, err)
	require.False(t, s.List(t.Context(), personal).Available)
}

func TestInflightEvidenceDoesNotWidenTheWindow(t *testing.T) {
	s, m, _ := batchFixture(t)
	now := time.Now().UTC()
	m.SetTime(now)
	f := query(t, "request_id=same-identifier", false)
	key := lookupIndex(userIndex(7), f.exact, true)
	for i := 0; i <= maxEvidence; i++ {
		r := listFixtureRow(i)
		if i != 0 {
			r.RequestID = "client:same-ide-neighbor"
		}
		public, _ := listPayload(t, r)
		require.NoError(t, m.Set(rowPrefix+member(r), public))
		_, err := m.ZAdd(key, float64(now.UnixMilli()-int64(maxEvidence-i)), member(r))
		require.NoError(t, err)
	}
	got := s.List(t.Context(), f)
	require.True(t, got.Available)
	require.False(t, got.Truncated)
	require.Empty(t, got.Items)
	_, err := m.ZAdd(key, float64(now.UnixMilli()), member(listFixtureRow(0)))
	require.NoError(t, err)
	got = s.List(t.Context(), f)
	require.True(t, got.Available && got.Truncated)
	require.Empty(t, got.Items)
	require.False(t, decodeList(t.Context(), query(t, "", false), []any{"evidence", []any{}, []any{}}).Available)
	require.False(t, decodeList(t.Context(), f, []any{"evidence", make([]any, maxEvidence+1), make([]any, maxEvidence+1)}).Available)
}

func TestInflightStreamField(t *testing.T) {
	a, b := listFixtureRow(1), listFixtureRow(2)
	b.Model = "other"
	ids := []any{member(a), member(b)}
	first, detailA := listPayload(t, a)
	for _, admin := range []bool{false, true} {
		f := query(t, "", admin)
		payload := func(second, detailB string) []any {
			values := []any{first, second}
			if admin {
				values = append(values, detailA, detailB)
			}
			return values
		}
		// Both booleans are legal in the original stored representation.
		for _, stream := range []bool{true, false} {
			b.Stream = stream
			second, detailB := listPayload(t, b)
			out := decodeList(t.Context(), f, []any{"ok", ids, payload(second, detailB)})
			require.True(t, out.Available)
			require.False(t, out.Truncated)
			want := []Record{a, b}
			if !admin {
				want = []Record{{Item: a.Item}, {Item: b.Item}}
			}
			require.ElementsMatch(t, want, out.Items)
		}
		valid, detailB := listPayload(t, b)
		for _, value := range []string{"", "null", "0", "1", "\"false\"", "[]", "{}"} {
			var fields map[string]json.RawMessage
			require.NoError(t, json.Unmarshal([]byte(valid), &fields))
			if value == "" {
				delete(fields, "stream")
			} else {
				fields["stream"] = json.RawMessage(value)
			}
			broken, err := json.Marshal(fields)
			require.NoError(t, err)
			values := payload(string(broken), detailB)
			// An unrelated bad row must fail even after a valid row was decoded.
			batch := []any{"ok", ids, values}
			q := query(t, "model=model-a", admin)
			got := decodeList(t.Context(), q, batch)
			require.False(t, got.Available, value)
			require.Empty(t, got.Items)
			call := listRead{models: map[string]Snapshot{"model-a": {}, "absent": {}}}
			call.decode(t.Context(), q, batch)
			for _, result := range call.models {
				require.False(t, result.Available, value)
			}
			proof := decodeList(t.Context(), query(t, "request_id=same-identifier", admin), []any{"evidence", ids, values})
			require.False(t, proof.Available, value)
		}
	}
}
