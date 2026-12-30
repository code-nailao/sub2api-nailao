package sourcesinflight

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/alicebob/miniredis/v2/server"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

// Drive the real writer at deterministic batch boundaries. The server hook
// counts nested Lua operations, including COPY, rather than just round trips.
type writeMeter struct {
	mu    sync.Mutex
	count map[string]int
}

func (m *writeMeter) record(_ *server.Peer, command string, _ ...string) bool {
	switch command {
	case "SET", "ZADD", "PEXPIRE", "ZREM", "DEL", "COPY":
		m.mu.Lock()
		m.count[command]++
		m.mu.Unlock()
	}
	return false
}

func (m *writeMeter) take() map[string]int {
	m.mu.Lock()
	defer m.mu.Unlock()
	count := m.count
	m.count = make(map[string]int)
	return count
}

func batchFixture(t *testing.T) (*Store, *miniredis.Miniredis, *writeMeter) {
	t.Helper()
	m := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: m.Addr(), MaxRetries: -1, ContextTimeoutEnabled: true})
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	s := &Store{client: client, ttl: leaseTTL, writer: "fixture", active: map[*Lease]struct{}{}, pending: map[*Lease]struct{}{}}
	s.heartbeat(false)
	meter := &writeMeter{count: make(map[string]int)}
	m.Server().SetPreHook(meter.record)
	return s, m, meter
}

func writeRows(t *testing.T, s *Store, leases ...*Lease) {
	t.Helper()
	batch := make([]change, 0, len(leases))
	for _, l := range leases {
		l.row.UpdatedAt = time.Now().UTC()
		batch = append(batch, change{lease: l, row: l.row, final: l.ended})
	}
	require.NoError(t, s.write(batch))
}

func TestInflightBatchOnlyWritesChangedPayload(t *testing.T) {
	s, m, calls := batchFixture(t)
	var leases []*Lease
	for i := range 8 {
		in := sample()
		in.RequestID = fmt.Sprintf("client:sampleid-%d", i)
		l := s.Begin(in)
		l.Attempt(int64(i+1), "slot")
		leases = append(leases, l)
	}
	writeRows(t, s, leases...)
	start := calls.take()
	require.Equal(t, 2*len(leases), start["SET"])
	// General and shared prefix indexes each have a personal and global
	// scope. Exact indexes differ per instance in this fixture.
	indexes := 4 + 2*len(leases)
	require.Equal(t, indexes, start["ZADD"]+start["COPY"])
	require.Positive(t, start["COPY"])
	require.Equal(t, start["ZADD"], start["PEXPIRE"])

	m.FastForward(time.Second)
	row := leases[0].row
	detail := adminPrefix + member(row)
	before, err := m.Get(detail)
	require.NoError(t, err)
	for _, l := range leases {
		l.FirstToken(7)
	}
	writeRows(t, s, leases...)
	require.Equal(t, map[string]int{"SET": len(leases)}, calls.take())
	after, err := m.Get(detail)
	require.NoError(t, err)
	require.Equal(t, before, after)
	for _, k := range []string{rowPrefix + member(row), detail} {
		require.Equal(t, leaseTTL-time.Second, m.TTL(k))
	}
	for _, k := range append(lookupKeys(row.UserID, row.RequestID), allIndex, userIndex(row.UserID)) {
		require.Equal(t, 2*leaseTTL-time.Second, m.TTL(k))
	}
	one := s.List(t.Context(), query(t, "request_id=sampleid-0", false))
	require.True(t, one.Available)
	require.Len(t, one.Items, 1)
	require.Equal(t, 7, *one.Items[0].FirstTokenMS)
	require.Equal(t, AdminDetails{}, one.Items[0].AdminDetails)

	leases[0].Attempt(41, "next")
	writeRows(t, s, leases[0])
	require.Equal(t, map[string]int{"SET": 2}, calls.take())
	changed := s.List(t.Context(), query(t, "account_id=41", true))
	require.Len(t, changed.Items, 1)
	require.Equal(t, "next", changed.Items[0].AccountName)
	require.Equal(t, row.LiveID, changed.Items[0].LiveID)
	for _, l := range leases {
		l.pub.renew = true
	}
	writeRows(t, s, leases...)
	require.Equal(t, map[string]int{"SET": 2 * len(leases), "ZADD": indexes}, calls.take())
	require.Equal(t, leaseTTL, m.TTL(detail))
	for _, l := range leases {
		l.End()
	}
	writeRows(t, s, leases...)
	require.Equal(t, map[string]int{"DEL": 1}, calls.take())
	require.False(t, m.Exists(detail))
	require.False(t, m.Exists(allIndex))
}

func TestInflightWriteFreshLeaseAndEarlyRepair(t *testing.T) {
	s, m, calls := batchFixture(t)
	now := time.Now().UTC()
	advance := func(d time.Duration) {
		m.FastForward(d)
		now = now.Add(d)
		m.SetTime(now)
		s.heartbeat(false)
		calls.take()
	}
	advance(0)
	l := s.Begin(sample())
	l.Attempt(1, "fixture")
	writeRows(t, s, l)
	keys := append(lookupKeys(l.row.UserID, l.row.RequestID), allIndex, userIndex(l.row.UserID))
	key := rowPrefix + member(l.row)
	detail := adminPrefix + member(l.row)
	advance(leaseTTL / 3)
	l.FirstToken(5)
	writeRows(t, s, l)
	require.Equal(t, map[string]int{"SET": 1}, calls.take())
	require.Equal(t, 2*leaseTTL/3, m.TTL(detail))
	// Simulate a stale lookup score independently of both healthy payloads.
	// It must not disappear between this check and the next one.
	_, err := m.ZAdd(keys[0], float64(now.Add(-leaseTTL+time.Second).UnixMilli()), member(l.row))
	require.NoError(t, err)
	writeRows(t, s, l)
	require.Equal(t, 1, calls.take()["ZADD"])
	advance(leaseTTL / 6)
	require.Len(t, s.List(t.Context(), query(t, "request_id=same-identifier", false)).Items, 1)
	// Half the lease is still left, but deferring another tick could leave
	// too little time to recover from a transient cache failure.
	writeRows(t, s, l)
	mutations := calls.take()
	require.Equal(t, 2, mutations["SET"])
	require.Equal(t, len(keys), mutations["ZADD"])
	require.Equal(t, leaseTTL, m.TTL(key))
	require.Equal(t, leaseTTL, m.TTL(detail))
	require.True(t, m.Del(detail))
	writeRows(t, s, l)
	require.Equal(t, leaseTTL, m.TTL(detail))
	require.Equal(t, 2, calls.take()["SET"])
}

func TestInflightWriteHeartbeatMaintainsIndependentDeadlines(t *testing.T) {
	s, m, calls := batchFixture(t)
	now := time.Now().UTC()
	for i := 1; i <= 12; i++ {
		m.FastForward(heartbeatEvery)
		m.SetTime(now.Add(time.Duration(i) * heartbeatEvery))
		s.heartbeat(false)
		require.GreaterOrEqual(t, m.TTL(writersKey), rosterTTL)
		require.LessOrEqual(t, m.TTL(writersKey), rosterTTL+heartbeatLease)
	}
	mutations := calls.take()
	require.Equal(t, 12, mutations["ZADD"])
	require.LessOrEqual(t, mutations["PEXPIRE"], 4)
	m.SetTime(now.Add(12*heartbeatEvery + heartbeatLease + time.Millisecond))
	require.False(t, s.List(t.Context(), query(t, "", true)).Available)
	m.FastForward(rosterTTL + heartbeatLease + time.Millisecond)
	require.False(t, m.Exists(writersKey))
}

func TestInflightBatchPartialLossAndSharedRelease(t *testing.T) {
	s, m, _ := batchFixture(t)
	in := sample()
	first := s.Begin(in)
	in.APIKeyID++
	sibling := s.Begin(in)
	in.UserID++
	foreign := s.Begin(in)
	writeRows(t, s, first, sibling, foreign)
	old := first.row
	id := member(old)
	owned := userIndex(old.UserID)
	exact := lookupIndex(owned, old.RequestID, false)
	global := lookupIndex(allIndex, old.RequestID, false)
	// Members must never be copied across distinct owners or substituted
	// with a pre-existing bucket, including buckets of the same size.
	members, err := m.ZMembers(owned)
	require.NoError(t, err)
	require.ElementsMatch(t, []string{id, member(sibling.row)}, members)
	for _, k := range []string{rowPrefix + id, adminPrefix + id, owned, exact, global} {
		require.True(t, m.Del(k))
		first.Streaming()
		writeRows(t, s, first)
		require.Positive(t, m.TTL(k))
	}
	// A normal renewal repairs the rest of a partially lost shared index.
	sibling.pub.renew = true
	foreign.pub.renew = true
	writeRows(t, s, sibling, foreign)
	for _, admin := range []bool{true, false} {
		q := query(t, "request_id=same-identifier", admin)
		got := s.List(t.Context(), q)
		require.True(t, got.Available)
		if admin {
			require.Len(t, got.Items, 3)
		} else {
			require.Len(t, got.Items, 2)
		}
	}
	ok, err := m.ZRem(exact, id)
	require.NoError(t, err)
	require.True(t, ok)
	writeRows(t, s, first)
	members, err = m.ZMembers(exact)
	require.NoError(t, err)
	require.Len(t, members, 2)

	// Only the sibling remains in this index, so ZCARD == len(removes)
	// is true even though this removal must be a no-op.
	ok, err = m.ZRem(exact, id)
	require.NoError(t, err)
	require.True(t, ok)
	first.End()
	writeRows(t, s, first)
	members, err = m.ZMembers(exact)
	require.NoError(t, err)
	require.Equal(t, []string{member(sibling.row)}, members)
	// A same-ID successor can start in the very batch that closes its peer.
	next := s.Begin(in)
	foreign.End()
	writeRows(t, s, foreign, next)
	got := s.List(t.Context(), query(t, "request_prefix=same-ide", true))
	require.True(t, got.Available)
	require.Len(t, got.Items, 2)
	require.ElementsMatch(t, []string{sibling.row.LiveID, next.row.LiveID}, []string{got.Items[0].LiveID, got.Items[1].LiveID})
}

type lostWriteReply struct{ lose atomic.Bool }

func (h *lostWriteReply) DialHook(next redis.DialHook) redis.DialHook { return next }
func (h *lostWriteReply) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return next
}
func (h *lostWriteReply) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		err := next(ctx, cmd)
		if err == nil && cmd.Name() == "evalsha" && h.lose.Swap(false) {
			err = errors.New("synthetic lost acknowledgement")
			cmd.SetErr(err)
		}
		return err
	}
}

func TestInflightBatchAmbiguousMoveAndCleanup(t *testing.T) {
	for _, finish := range []bool{false, true} {
		t.Run(fmt.Sprintf("finish-%t", finish), func(t *testing.T) {
			s, m, _ := batchFixture(t)
			hook := new(lostWriteReply)
			s.client.AddHook(hook)
			l := s.Begin(sample())
			writeRows(t, s, l)
			old := lookupKeys(l.row.UserID, l.row.RequestID)
			l.row.RequestID = "client:second-identity"
			intermediate := lookupKeys(l.row.UserID, l.row.RequestID)
			hook.lose.Store(true)
			err := s.write([]change{{lease: l, row: l.row}})
			require.ErrorContains(t, err, "lost acknowledgement")
			require.True(t, m.Exists(intermediate[0]))
			l.pub.renew = true
			if finish {
				l.End()
			} else {
				l.row.RequestID = "client:third-identity"
			}
			writeRows(t, s, l)
			for _, key := range append(old, intermediate...) {
				require.False(t, m.Exists(key))
			}
			if !finish {
				got := s.List(t.Context(), query(t, "request_id=third-identity", false))
				require.Len(t, got.Items, 1)
				require.Equal(t, l.row.LiveID, got.Items[0].LiveID)
			}
		})
	}
}

func TestInflightFailedEndRecoversWithoutRetainedPayload(t *testing.T) {
	m := miniredis.RunT(t)
	s := fixture(t, m.Addr())
	l := s.Begin(sample())
	l.Attempt(37, "slot")
	prev := waitList(t, s, query(t, "", true), 1, "waiting")[0]
	m.SetError("ERR synthetic cache unavailable")
	l.End()
	require.Eventually(t, func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return !s.unavailableUntil.IsZero() && l.row.Model == "" && l.row.RequestID == "" && l.row.AdminDetails == (AdminDetails{})
	}, time.Second, 5*time.Millisecond)
	m.SetError("")
	require.Eventually(t, func() bool {
		return !m.Exists(rowPrefix+member(prev)) && !m.Exists(adminPrefix+member(prev)) && !m.Exists(allIndex)
	}, 3*time.Second, 10*time.Millisecond)
	for _, key := range lookupKeys(prev.UserID, prev.RequestID) {
		require.False(t, m.Exists(key))
	}
}

func TestInflightStaleWritersReleaseRosterCapacity(t *testing.T) {
	s, m, _ := batchFixture(t)
	now := time.Now().UTC()
	m.SetTime(now)
	// The fixture has already registered its own generation.
	for i := range maxWriters - 1 {
		_, err := m.ZAdd(writersKey, float64(now.UnixMilli()), fmt.Sprintf("writer-%d", i))
		require.NoError(t, err)
	}
	s.writer = "replacement"
	m.SetTime(now.Add(heartbeatLease + time.Second))
	s.heartbeat(false)
	require.False(t, s.List(t.Context(), query(t, "", true)).Available)
	m.FastForward(heartbeatLease + time.Second)
	m.SetTime(now.Add(rosterTTL + time.Second))
	s.heartbeat(false)
	recovered := s.List(t.Context(), query(t, "", true))
	require.True(t, recovered.Available)
	require.False(t, recovered.Truncated)
	names, err := m.ZMembers(writersKey)
	require.NoError(t, err)
	require.Equal(t, []string{s.writer}, names)
}

func TestInflightWriteCopyFallbackAndLeaseRepair(t *testing.T) {
	s, m, _ := batchFixture(t)
	var denied atomic.Bool
	m.Server().SetPreHook(func(c *server.Peer, cmd string, _ ...string) bool {
		if cmd == "COPY" {
			denied.Store(true)
			c.WriteError("ERR unsupported command")
			return true
		}
		return false
	})
	in := sample()
	a, b := s.Begin(in), s.Begin(in)
	writeRows(t, s, a, b)
	require.True(t, denied.Load())
	keys := append(lookupKeys(in.UserID, in.RequestID), allIndex, userIndex(in.UserID))
	for _, k := range keys {
		require.Equal(t, 2*leaseTTL, m.TTL(k))
	}
	m.Server().SetPreHook(nil)
	// Simulate a cache that lost expiry metadata and part of its keyspace.
	_, err := s.client.Persist(t.Context(), keys[0]).Result()
	require.NoError(t, err)
	m.SetTTL(keys[1], time.Second)
	require.True(t, m.Del(rowPrefix+member(a.row)))
	require.True(t, m.Del(adminPrefix+member(b.row)))
	a.Streaming()
	b.Streaming()
	writeRows(t, s, a, b)
	for _, k := range keys {
		require.GreaterOrEqual(t, m.TTL(k), leaseTTL)
	}
	for _, l := range []*Lease{a, b} {
		require.Equal(t, leaseTTL, m.TTL(rowPrefix+member(l.row)))
		require.Equal(t, leaseTTL, m.TTL(adminPrefix+member(l.row)))
	}
	before := time.Now()
	m.SetTime(before.Add(leaseTTL + time.Second))
	m.FastForward(leaseTTL + time.Second)
	// Only a is alive. Refresh must prune b from all touched buckets.
	a.pub.renew = true
	writeRows(t, s, a)
	for _, k := range keys {
		members, err := m.ZMembers(k)
		require.NoError(t, err)
		require.Equal(t, []string{member(a.row)}, members)
		require.Greater(t, m.TTL(k), leaseTTL)
	}
}

func TestInflightWriteProgressDoesNotRescheduleIdenticalWork(t *testing.T) {
	s, _, calls := batchFixture(t)
	l := s.Begin(sample())
	l.Attempt(31, "slot")
	l.FirstToken(11)
	writeRows(t, s, l)
	clear(s.pending)
	calls.take()
	for range 2048 {
		l.Streaming()
		l.FirstToken(12)
	}
	require.Empty(t, s.pending)
	first := l.Settle()
	require.Contains(t, s.pending, l)
	writeRows(t, s, l)
	clear(s.pending)
	require.Equal(t, map[string]int{"SET": 1}, calls.take())
	second := l.Settle()
	require.Empty(t, s.pending)
	l.Result(nil, 3, 5)
	require.Contains(t, s.pending, l)
	writeRows(t, s, l)
	clear(s.pending)
	l.Result(nil, 3, 5)
	require.Empty(t, s.pending)
	l.End()
	first()
	require.Empty(t, s.pending)
	second()
	require.Contains(t, s.pending, l)
}

func TestInflightWriteParallelReleaseAndVisibility(t *testing.T) {
	m := miniredis.RunT(t)
	s := fixture(t, m.Addr())
	base := redis.NewClient(&redis.Options{Addr: m.Addr()})
	t.Cleanup(func() { require.NoError(t, base.Close()) })
	reader := NewReader(base)
	t.Cleanup(func() { require.NoError(t, reader.Close()) })
	const perOwner = 6
	var leases []*Lease
	for i := range 2 * perOwner {
		in := sample()
		in.UserID += int64(i / perOwner)
		in.APIKeyID += int64(i)
		l := s.Begin(in)
		l.Attempt(31, "slot")
		leases = append(leases, l)
	}
	personal := query(t, "request_prefix=same-ide", false)
	all := query(t, "request_id=same-identifier", true)
	initial := waitList(t, reader, all, len(leases), "waiting")
	ids := make(map[string]bool)
	for _, r := range initial {
		ids[r.LiveID] = true
	}
	require.Len(t, ids, len(leases))

	var wg sync.WaitGroup
	start := make(chan struct{})
	for _, l := range leases {
		wg.Go(func() {
			<-start
			l.FirstToken(9)
			for range 128 {
				l.Streaming()
			}
		})
	}
	close(start)
	require.Eventually(t, func() bool {
		out := reader.List(t.Context(), all)
		if !out.Available || out.Truncated || len(out.Items) != len(leases) {
			return false
		}
		for _, r := range out.Items {
			if !ids[r.LiveID] || r.Stage != "streaming" || r.FirstTokenMS == nil || *r.FirstTokenMS != 9 {
				return false
			}
		}
		return true
	}, 2*time.Second, 5*time.Millisecond)
	wg.Wait()
	for _, l := range leases {
		wg.Go(func() {
			done := l.Settle()
			l.End()
			done()
			done()
		})
	}
	for range 6 {
		out := reader.List(t.Context(), personal)
		require.True(t, out.Available)
		for _, r := range out.Items {
			require.True(t, ids[r.LiveID])
			require.Less(t, r.APIKeyID, int64(11+perOwner))
			require.Equal(t, AdminDetails{}, r.AdminDetails)
		}
	}
	wg.Wait()
	waitList(t, reader, all, 0, "")
	require.False(t, m.Exists(allIndex))
}

func TestInflightWriteCloseDrainsPendingRelease(t *testing.T) {
	m := miniredis.RunT(t)
	s := fixture(t, m.Addr())
	l := s.Begin(sample())
	waitList(t, s, query(t, "", true), 1, "waiting")
	l.End()
	require.NoError(t, s.Close())
	require.False(t, m.Exists(allIndex))
	require.False(t, m.Exists(writersKey))
}

// Simulate loss of both payloads and all their indexes while a quiet stream
// remains open. No new progress event may be required to restore lookup.
func TestInflightWriteQuietStreamRecoversOnLease(t *testing.T) {
	m := miniredis.RunT(t)
	s := newStore(redis.NewClient(&redis.Options{Addr: m.Addr(), MaxRetries: -1}), 750*time.Millisecond)
	t.Cleanup(func() { require.NoError(t, s.Close()) })
	l := s.Begin(sample())
	defer l.End()
	l.Attempt(31, "slot")
	l.FirstToken(5)
	f := query(t, "request_id=same-identifier", true)
	original := waitList(t, s, f, 1, "streaming")[0]
	for _, key := range append(lookupKeys(original.UserID, original.RequestID), allIndex, userIndex(original.UserID),
		rowPrefix+member(original), adminPrefix+member(original), writersKey) {
		m.Del(key)
	}
	require.Eventually(t, func() bool {
		out := s.List(t.Context(), f)
		if !out.Available || out.Truncated || len(out.Items) != 1 {
			return false
		}
		r := out.Items[0]
		return r.AccountName == "slot" && r.LiveID == original.LiveID && r.StartedAt.Equal(original.StartedAt) &&
			r.UpdatedAt.After(original.UpdatedAt) && r.FirstTokenMS != nil && *r.FirstTokenMS == 5
	}, 3*time.Second, 10*time.Millisecond)
	found := s.List(t.Context(), query(t, "request_prefix=same-ide", false))
	require.Len(t, found.Items, 1)
	require.Equal(t, original.LiveID, found.Items[0].LiveID)
	require.Equal(t, AdminDetails{}, found.Items[0].AdminDetails)
}

// A's superseded bucket can become unusable after an uncertain write. B's
// renewals must still take effect even when every tick shares the same batch.
func TestInflightWriteBrokenAliasCannotStarvePeer(t *testing.T) {
	s, m, _ := batchFixture(t)
	hook := new(lostWriteReply)
	s.client.AddHook(hook)
	now := time.Now().UTC()
	m.SetTime(now)
	a := s.Begin(sample())
	in := sample()
	in.UserID++
	in.RequestID = "client:healthy-live"
	b := s.Begin(in)
	writeRows(t, s, a, b)
	a.row.RequestID = "client:uncertain-alias"
	hook.lose.Store(true)
	require.ErrorContains(t, s.write([]change{{lease: a, row: a.row}}), "lost acknowledgement")
	bad := lookupIndex(userIndex(a.row.UserID), a.row.RequestID, false)
	require.True(t, m.Del(bad))
	require.NoError(t, m.Set(bad, "wrong-type"))
	a.row.RequestID = "client:next-alias"
	for range 4 {
		m.FastForward(s.ttl / 3)
		now = now.Add(s.ttl / 3)
		m.SetTime(now)
		s.heartbeat(false)
		a.pub.renew, b.pub.renew = true, true
		a.row.UpdatedAt, b.row.UpdatedAt = now, now
		err := s.write([]change{{lease: a, row: a.row}, {lease: b, row: b.row}})
		require.ErrorIs(t, err, errIndexMaintenance, "the broken index must still be reported")
	}
	require.True(t, m.Exists(rowPrefix+member(b.row)), "healthy row lost its lease")
	require.True(t, m.Exists(adminPrefix+member(b.row)))
	f, ok := Parse("request_id=healthy-live", b.row.UserID, false)
	require.True(t, ok)
	out := s.List(t.Context(), f)
	require.True(t, out.Available)
	require.Len(t, out.Items, 1)
	require.Equal(t, now, out.Items[0].UpdatedAt)
	require.False(t, b.pub.renew, "healthy renewal needs a positive acknowledgement")
	require.True(t, m.Del(bad))
	writeRows(t, s, a, b)
	require.Len(t, s.List(t.Context(), query(t, "request_id=next-alias", false)).Items, 1)
}

// A runtime error on one index used to abort Lua before the deferred DEL,
// independently of map iteration order.
func TestInflightWriteWrongTypeCannotBlockPeerRemoval(t *testing.T) {
	s, m, _ := batchFixture(t)
	a := s.Begin(sample())
	in := sample()
	in.UserID++
	in.RequestID = "client:finished-peer"
	b := s.Begin(in)
	live := in
	live.RequestID = "client:renewing-peer"
	c := s.Begin(live)
	writeRows(t, s, a, b, c)
	bad := lookupIndex(allIndex, a.row.RequestID, false)
	require.True(t, m.Del(bad))
	require.NoError(t, m.Set(bad, "wrong-type"))
	a.Streaming()
	b.End()
	c.pub.renew = true
	m.FastForward(s.ttl / 2)
	batch := []change{{lease: a, row: a.row}, {lease: b, row: b.row, final: true}, {lease: c, row: c.row}}
	require.ErrorIs(t, s.write(batch), errIndexMaintenance)
	require.True(t, batch[0].failed)
	require.False(t, batch[1].failed)
	require.False(t, batch[2].failed)
	require.False(t, c.pub.renew)
	require.Equal(t, s.ttl, m.TTL(rowPrefix+member(c.row)))
	require.False(t, m.Exists(rowPrefix+member(b.row)), "healthy row deletion was skipped")
	require.False(t, m.Exists(adminPrefix+member(b.row)))
	for _, key := range lookupKeys(in.UserID, in.RequestID) {
		require.False(t, m.Exists(key))
	}
	value, err := m.Get(bad)
	require.NoError(t, err)
	require.Equal(t, "wrong-type", value)
	require.True(t, m.Del(bad))
	writeRows(t, s, a)
	require.Len(t, s.List(t.Context(), query(t, "request_id=same-identifier", true)).Items, 1)
}

func TestInflightWriteFaultReportsPartialAndBoundsRetirement(t *testing.T) {
	m := miniredis.RunT(t)
	s := newStore(redis.NewClient(&redis.Options{Addr: m.Addr(), MaxRetries: -1, ContextTimeoutEnabled: true}), 450*time.Millisecond)
	t.Cleanup(func() { require.NoError(t, s.Close()) })
	a := s.Begin(sample())
	in := sample()
	in.RequestID = "client:healthy-live"
	in.UserID++
	b := s.Begin(in)
	waitList(t, s, query(t, "", true), 2, "waiting")
	bad := lookupIndex(allIndex, sample().RequestID, false)
	require.True(t, m.Del(bad))
	require.NoError(t, m.Set(bad, "wrong-type"))
	a.FirstToken(1)
	b.FirstToken(2)
	q := query(t, "request_id=healthy-live", true)
	require.Eventually(t, func() bool {
		out := s.List(t.Context(), q)
		return out.Available && out.Truncated && len(out.Items) == 1 && out.Items[0].Stage == "streaming"
	}, 2*time.Second, 5*time.Millisecond)
	// Repeated failed maintenance cannot mask a healthy owner, even to
	// another store. The marker must be published by the original writer.
	base := redis.NewClient(&redis.Options{Addr: m.Addr()})
	t.Cleanup(func() { require.NoError(t, base.Close()) })
	reader := NewReader(base)
	t.Cleanup(func() { require.NoError(t, reader.Close()) })
	require.Eventually(t, func() bool {
		out := reader.List(t.Context(), q)
		return out.Available && out.Truncated && len(out.Items) == 1
	}, time.Second, 5*time.Millisecond)
	a.End()
	require.Eventually(t, func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		_, aActive := s.active[a]
		_, bActive := s.active[b]
		return !aActive && bActive
	}, 2*time.Second, 10*time.Millisecond)
	require.Len(t, reader.List(t.Context(), q).Items, 1)
	b.End()
	waitList(t, reader, q, 0, "")
	value, err := m.Get(bad)
	require.NoError(t, err)
	require.Equal(t, "wrong-type", value)
}

func TestInflightWriteFailedPriorAliasExpiresAndDoesNotLeak(t *testing.T) {
	s, m, _ := batchFixture(t)
	a := s.Begin(sample())
	writeRows(t, s, a)
	old := a.row.RequestID
	bad := lookupIndex(userIndex(a.row.UserID), old, false)
	require.True(t, m.Del(bad))
	require.NoError(t, m.Set(bad, "wrong-type"))
	a.row.RequestID = "client:current-id"
	batch := []change{{lease: a, row: a.row}}
	require.ErrorIs(t, s.write(batch), errIndexMaintenance)
	require.True(t, batch[0].failed)
	require.Equal(t, []string{bad}, a.pub.uncertain)
	require.ErrorIs(t, s.write(batch), errIndexMaintenance)
	require.True(t, batch[0].blocked)
	// Model an expired cleanup window without waiting for real time.
	a.pub.uncertainUntil = time.Now().Add(-time.Second)
	require.NoError(t, s.write(batch))
	require.False(t, batch[0].blocked)
	require.Empty(t, a.pub.uncertain)
	require.Len(t, s.List(t.Context(), query(t, "request_id=current-id", false)).Items, 1)
	require.Empty(t, s.List(t.Context(), query(t, "request_id=same-identifier", true)).Items)
}

func TestInflightWriteIndependentRepairsInOnePipeline(t *testing.T) {
	s, m, _ := batchFixture(t)
	hook := new(lostWriteReply)
	s.client.AddHook(hook)
	a := s.Begin(sample())
	in := sample()
	in.UserID++
	in.RequestID = "client:prior-peer"
	b := s.Begin(in)
	writeRows(t, s, a, b)
	a.row.RequestID = "client:pending-a"
	b.row.RequestID = "client:pending-b"
	hook.lose.Store(true)
	require.ErrorContains(t, s.write([]change{{lease: a, row: a.row}, {lease: b, row: b.row}}), "lost acknowledgement")
	bad := lookupIndex(userIndex(a.row.UserID), a.row.RequestID, false)
	require.True(t, m.Del(bad))
	require.NoError(t, m.Set(bad, "wrong-type"))
	a.row.RequestID = "client:current-a"
	b.row.RequestID = "client:current-b"
	batch := []change{{lease: a, row: a.row}, {lease: b, row: b.row}}
	require.ErrorIs(t, s.write(batch), errIndexMaintenance)
	require.True(t, batch[0].blocked)
	require.False(t, batch[1].blocked)
	require.Equal(t, b.row.RequestID, b.pub.id)
	require.Empty(t, b.pub.uncertain)
	require.Len(t, s.List(t.Context(), query(t, "request_id=current-b", true)).Items, 1)
	require.Empty(t, s.List(t.Context(), query(t, "request_id=pending-b", true)).Items)
	require.True(t, m.Del(bad))
	require.NoError(t, s.write(batch))
	require.Len(t, s.List(t.Context(), query(t, "request_id=current-a", true)).Items, 1)
}

func TestInflightWriteRetiredAliasDoesNotStarveCurrentID(t *testing.T) {
	s, m, _ := batchFixture(t)
	now := time.Now().UTC()
	m.SetTime(now)
	lease := s.Begin(sample())
	writeRows(t, s, lease)
	original := lease.row.RequestID
	broken := lookupIndex(userIndex(lease.row.UserID), original, false)
	require.True(t, m.Del(broken))
	require.NoError(t, m.Set(broken, "wrong-type"))
	advance := func(d time.Duration) {
		m.FastForward(d)
		now = now.Add(d)
		m.SetTime(now)
		s.heartbeat(false)
		lease.row.UpdatedAt = now
	}
	advance(5 * time.Second)
	lease.row.RequestID = "client:confirmed-next"
	save := func() error { return s.write([]change{{lease: lease, row: lease.row}}) }
	require.ErrorIs(t, save(), errIndexMaintenance)
	require.Equal(t, "client:confirmed-next", lease.pub.id)
	repairedBy := lease.pub.uncertainUntil
	// The failed removal stays pending. Renew the new ID independently.
	for _, d := range []time.Duration{5 * time.Second, 10 * time.Second, 10 * time.Second, time.Second} {
		advance(d)
		lease.pub.renew = true
		require.ErrorIs(t, save(), errIndexMaintenance)
		require.Equal(t, repairedBy, lease.pub.uncertainUntil)
		require.Equal(t, []string{broken}, lease.pub.uncertain)
	}
	for _, admin := range []bool{false, true} {
		out := s.List(t.Context(), query(t, "request_id=confirmed-next", admin))
		require.True(t, out.Available)
		require.Len(t, out.Items, 1)
		require.Equal(t, now, out.Items[0].UpdatedAt)
	}
	require.True(t, m.Del(broken))
	require.NoError(t, save())
	require.Empty(t, lease.pub.uncertain)
	lease.End()
	writeRows(t, s, lease)
	require.Empty(t, s.List(t.Context(), query(t, "request_id=confirmed-next", true)).Items)
}
