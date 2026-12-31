package sourcesinflight

import (
	"context"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

func TestInflightModelBatchWindow(t *testing.T) {
	for _, admin := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			var ids, public, private []any
			now := time.Now().UTC()
			// Supplying the sparse match last must not lose it behind dense results.
			for i := maxCandidates; i > 0; i-- {
				r := listFixtureRow(i)
				r.StartedAt = now.Add(-time.Duration(i/2) * time.Second)
				if i == 1 {
					r.Model = "rare"
				}
				a, b := listPayload(t, r)
				ids = append(ids, member(r))
				public = append(public, a)
				if admin {
					private = append(private, b)
				}
			}
			batch := []any{"ok", ids, append(public, private...)}
			release := make(chan struct{})
			unblock := sync.OnceFunc(func() { close(release) })
			defer unblock()
			probe := &listProbe{result: func(_ context.Context, cmd *redis.Cmd) { <-release; cmd.SetVal(batch) }}
			reader := blockedReader(t, probe)
			var calls []<-chan Snapshot
			var filters []Filter
			for _, name := range []string{"model-a", "rare", "unknown", "rare"} {
				f := query(t, "model="+name, admin)
				calls = append(calls, asyncList(t.Context(), reader, f))
				filters = append(filters, f)
			}
			synctest.Wait()
			require.EqualValues(t, 1, probe.reads.Load())
			require.Len(t, reader.reads.pending, 3)
			require.Equal(t, 3, reader.reads.running)
			unblock()
			for i, ch := range calls {
				out := <-ch
				ref := decodeList(t.Context(), filters[i], batch)
				require.True(t, out.Available)
				require.Equal(t, ref.Truncated, out.Truncated)
				require.Equal(t, ref.Items, out.Items)
				require.Equal(t, []int{maxRows, 1, 0, 1}[i], len(out.Items))
				require.Equal(t, i == 0, out.Truncated)
				if i == 1 {
					require.Equal(t, listFixtureRow(1).LiveID, out.Items[0].LiveID)
					out.Items[0].Model = "mutated"
					*out.Items[0].FirstTokenMS = 42
				}
			}
			synctest.Wait()
			require.Empty(t, reader.reads.pending)
			require.Zero(t, reader.reads.running)
			require.True(t, reader.List(t.Context(), filters[1]).Available)
			require.EqualValues(t, 2, probe.reads.Load())
		})
	}
}

func TestInflightModelBatchAuthorization(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		unblock := sync.OnceFunc(func() { close(release) })
		defer unblock()
		probe := &listProbe{result: func(_ context.Context, cmd *redis.Cmd) { <-release; cmd.SetVal([]any{"partial", []any{}, []any{}}) }}
		reader, other := blockedReader(t, probe), blockedReader(t, probe)
		var all []<-chan Snapshot
		start := func(s *Store, viewer int64, admin bool, key string, creator int64, full bool, extra string) {
			t.Helper()
			ctx := t.Context()
			if key != "" || creator != 0 {
				ctx = adminaccess.WithPrincipal(ctx, &adminaccess.Principal{KeyID: key, CreatorID: creator, Policy: adminaccess.Policy{FullAccess: full}})
			}
			for _, model := range []string{"a", "b"} {
				f, ok := Parse("model="+model+extra, viewer, admin)
				require.True(t, ok)
				all = append(all, asyncList(ctx, s, f))
			}
		}
		start(reader, 7, false, "", 0, false, "")
		start(reader, 8, false, "", 0, false, "")
		start(reader, 7, true, "", 0, false, "")
		start(reader, 8, true, "", 0, false, "")
		start(other, 7, true, "", 0, false, "")
		start(reader, 7, true, "a", 7, true, "")
		start(reader, 7, true, "a", 8, true, "")
		start(reader, 7, true, "b", 7, true, "")
		synctest.Wait()
		require.EqualValues(t, 8, probe.reads.Load())
		start(reader, 7, true, "a", 7, false, "")
		start(reader, 7, true, "", 7, true, "")
		for _, extra := range []string{"&user_id=7", "&api_key_id=11", "&account_id=31", "&group_id=21", "&request_id=same-identifier", "&request_prefix=same-ide"} {
			start(reader, 7, true, "", 0, false, extra)
		}
		synctest.Wait()
		require.EqualValues(t, 8+2*(2+6), probe.reads.Load())
		unblock()
		for _, ch := range all {
			out := <-ch
			require.True(t, out.Available && out.Truncated)
			require.Equal(t, []Record{}, out.Items)
		}
	})
}

func TestInflightModelBatchInvalidUnrequestedRow(t *testing.T) {
	for _, damage := range []string{"owner", "private", "public", "missing", "partial"} {
		t.Run(damage, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a, b := listFixtureRow(1), listFixtureRow(2)
				b.Model = "other"
				x, y := listPayload(t, a)
				z, w := listPayload(t, b)
				ids := []any{member(a), member(b)}
				values := []any{x, z, y, w}
				state := "ok"
				switch damage {
				case "owner":
					ids[1] = "8:" + b.LiveID
				case "private":
					values[3] = y
				case "public":
					values[1] = "bad"
				case "missing":
					values[1] = nil
				case "partial":
					state = "partial"
				}
				release := make(chan struct{})
				probe := &listProbe{result: func(_ context.Context, cmd *redis.Cmd) { <-release; cmd.SetVal([]any{state, ids, values}) }}
				reader := blockedReader(t, probe)
				var results []<-chan Snapshot
				for _, model := range []string{"model-a", "absent"} {
					results = append(results, asyncList(t.Context(), reader, query(t, "model="+model, true)))
				}
				synctest.Wait()
				close(release)
				require.EqualValues(t, 1, probe.reads.Load())
				for i, ch := range results {
					out := <-ch
					ref := decodeList(t.Context(), query(t, []string{"model=model-a", "model=absent"}[i], true), []any{state, ids, values})
					require.Equal(t, ref.Available, out.Available)
					if damage == "partial" || damage == "missing" {
						require.True(t, out.Available)
						require.Equal(t, ref.Truncated, out.Truncated)
						require.Equal(t, ref.Items, out.Items)
					} else {
						require.False(t, out.Available)
						require.Equal(t, []Record{}, out.Items)
					}
				}
			})
		})
	}
}

func TestInflightModelBatchCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		unblock := sync.OnceFunc(func() { close(release) })
		defer unblock()
		commands := make(chan context.Context, 3)
		probe := &listProbe{result: func(ctx context.Context, cmd *redis.Cmd) {
			commands <- ctx
			<-release
			cmd.SetVal([]any{"ok", []any{}, []any{}})
		}}
		reader := blockedReader(t, probe)
		f, g := query(t, "model=one", false), query(t, "model=two", false)
		ctx, leave := context.WithCancel(t.Context())
		other, stop := context.WithCancel(t.Context())
		a := asyncList(ctx, reader, f)
		work := <-commands
		b := asyncList(other, reader, g)
		synctest.Wait()
		leave()
		require.False(t, (<-a).Available)
		require.NoError(t, work.Err())
		stop()
		require.False(t, (<-b).Available)
		require.ErrorIs(t, work.Err(), context.Canceled)
		synctest.Wait()
		require.Empty(t, reader.reads.pending)
		require.Equal(t, 2, reader.reads.running)
		c, d := asyncList(t.Context(), reader, f), asyncList(t.Context(), reader, g)
		synctest.Wait()
		require.EqualValues(t, 2, probe.reads.Load())
		require.Equal(t, 4, reader.reads.running)
		require.NoError(t, reader.Close())
		unblock()
		require.False(t, (<-c).Available)
		require.False(t, (<-d).Available)
		synctest.Wait()
		require.Zero(t, reader.reads.running)
	})
}
