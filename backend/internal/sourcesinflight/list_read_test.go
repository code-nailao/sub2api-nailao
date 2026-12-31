package sourcesinflight

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/redis/go-redis/v9/maintnotifications"
	"github.com/stretchr/testify/require"
)

// Observe only the reader's commands. Publisher heartbeats and writes have
// separate clients and cannot affect the measurement.
type listProbe struct {
	reads  atomic.Int32
	evals  atomic.Int32
	sha    atomic.Int32
	result func(context.Context, *redis.Cmd)
}

func (p *listProbe) DialHook(next redis.DialHook) redis.DialHook { return next }
func (p *listProbe) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return next
}
func (p *listProbe) ProcessHook(next redis.ProcessHook) redis.ProcessHook {
	return func(ctx context.Context, cmd redis.Cmder) error {
		switch cmd.Name() {
		case "eval", "evalsha", "mget", "get":
			p.reads.Add(1)
			if cmd.Name() == "eval" {
				p.evals.Add(1)
			} else if cmd.Name() == "evalsha" {
				p.sha.Add(1)
			}
			if p.result != nil {
				request, ok := cmd.(*redis.Cmd)
				if !ok {
					return errors.New("unexpected list probe command type")
				}
				p.result(ctx, request)
				return cmd.Err()
			}
		}
		return next(ctx, cmd)
	}
}

func instrumentReader(t *testing.T, m *miniredis.Miniredis, p *listProbe) *Store {
	t.Helper()
	base := redis.NewClient(&redis.Options{Addr: m.Addr()})
	t.Cleanup(func() { require.NoError(t, base.Close()) })
	s := NewReader(base)
	t.Cleanup(func() { require.NoError(t, s.Close()) })
	s.client.AddHook(p)
	return s
}

func TestInflightListOneReadAndNoCompletedReuse(t *testing.T) {
	m := miniredis.RunT(t)
	writer := fixture(t, m.Addr())
	in := sample()
	l := writer.Begin(in)
	l.Attempt(31, "fixture-slot")
	l.FirstToken(17)
	q := query(t, "", true)
	expected := waitList(t, writer, q, 1, "streaming")
	probe := new(listProbe)
	reader := instrumentReader(t, m, probe)
	before := time.Now()
	first := reader.List(t.Context(), q)
	require.True(t, first.Available)
	require.False(t, first.Truncated)
	require.Equal(t, expected, first.Items)
	require.False(t, first.AsOf.Before(before))
	require.EqualValues(t, 1, probe.reads.Load())

	l.End()
	waitList(t, writer, q, 0, "")
	next := reader.List(t.Context(), q)
	require.True(t, next.Available)
	require.NotNil(t, next.Items)
	require.Empty(t, next.Items)
	require.True(t, next.AsOf.After(first.AsOf))
	require.EqualValues(t, 2, probe.reads.Load())

	m.SetError("ERR fixture offline")
	require.False(t, reader.List(t.Context(), q).Available)
	m.SetError("")
	require.True(t, reader.List(t.Context(), q).Available)
	require.EqualValues(t, 4, probe.reads.Load())
}

func TestInflightListScriptReload(t *testing.T) {
	m := miniredis.RunT(t)
	writer := fixture(t, m.Addr())
	l := writer.Begin(sample())
	defer l.End()
	q := query(t, "request_id=same-identifier", true)
	expected := waitList(t, writer, q, 1, "waiting")
	probe := new(listProbe)
	reader := instrumentReader(t, m, probe)
	for _, s := range []*Store{reader, writer} {
		opt := s.client.Options()
		require.Equal(t, 8, opt.PoolSize)
		require.Equal(t, 8, opt.MaxActiveConns)
		require.Zero(t, opt.MinIdleConns)
	}
	read := func(sha, eval int) {
		t.Helper()
		got := reader.List(t.Context(), q)
		require.True(t, got.Available)
		require.False(t, got.Truncated)
		require.Equal(t, expected, got.Items)
		require.EqualValues(t, sha, probe.sha.Load())
		require.EqualValues(t, eval, probe.evals.Load())
	}
	read(1, 0)
	require.NoError(t, reader.client.ScriptFlush(t.Context()).Err())
	read(2, 1)
	read(3, 1)
	m.SetError("ERR fixture offline")
	require.False(t, reader.List(t.Context(), q).Available)
	require.EqualValues(t, 1, probe.evals.Load())
	m.SetError("")
	read(5, 1)
}

// A synthetic Redis reply lets the test hold a command in flight without
// depending on socket scheduling or sleeping through the cache deadline.
func blockedReader(t *testing.T, probe *listProbe) *Store {
	t.Helper()
	client := redis.NewClient(&redis.Options{
		MaintNotificationsConfig: &maintnotifications.Config{Mode: maintnotifications.ModeDisabled, EndpointType: maintnotifications.EndpointTypeNone},
		Dialer: func(context.Context, string, string) (net.Conn, error) {
			return nil, errors.New("unexpected connection")
		},
	})
	client.AddHook(probe)
	s := &Store{client: client, ttl: leaseTTL}
	t.Cleanup(func() { require.NoError(t, s.Close()) })
	return s
}

func listFixtureRow(i int) Record {
	in := sample()
	now := time.Now().UTC()
	return Record{
		Item: Item{LiveID: fmt.Sprintf("00000000-0000-4000-8000-%012d", i),
			RequestID: in.RequestID, APIKeyID: in.APIKeyID, Model: in.Model, GroupID: in.GroupID,
			Stage: "streaming", Stream: true, StartedAt: now, UpdatedAt: now, FirstTokenMS: new(17)},
		UserID: in.UserID, AdminDetails: AdminDetails{AccountID: 31, AccountName: "fixture-slot", AttemptCount: 1},
	}
}

func listPayload(t *testing.T, row Record) (string, string) {
	t.Helper()
	data, err := json.Marshal(storedItem{Item: row.Item, Owner: row.UserID})
	require.NoError(t, err)
	details, err := json.Marshal(storedDetails{row.AdminDetails, row.UserID, row.LiveID, row.APIKeyID})
	require.NoError(t, err)
	return string(data), string(details)
}

func asyncList(ctx context.Context, s *Store, f Filter) <-chan Snapshot {
	result := make(chan Snapshot, 1)
	go func() { result <- s.List(ctx, f) }()
	return result
}

func TestInflightListConcurrentReaders(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		row := listFixtureRow(1)
		data, details := listPayload(t, row)
		release := make(chan struct{})
		probe := &listProbe{result: func(ctx context.Context, cmd *redis.Cmd) {
			select {
			case <-ctx.Done():
				cmd.SetErr(ctx.Err())
			case <-release:
				cmd.SetVal([]any{"ok", []any{member(row)}, []any{data, details}})
			}
		}}
		reader := blockedReader(t, probe)
		var results []<-chan Snapshot
		var cancellations []context.CancelFunc
		for i := range 8 {
			ctx, cancel := context.WithCancel(t.Context())
			cancellations = append(cancellations, cancel)
			raw := "model=model-a&user_id=7"
			if i%2 == 0 {
				raw = "user_id=7&model=model-a&timezone=UTC"
			}
			results = append(results, asyncList(ctx, reader, query(t, raw, true)))
			synctest.Wait()
		}
		require.EqualValues(t, 1, probe.reads.Load())
		// Neither a departed initiator nor a follower owns the group.
		cancellations[0]()
		cancellations[3]()
		synctest.Wait()
		for _, i := range []int{0, 3} {
			got := <-results[i]
			require.False(t, got.Available)
			require.Equal(t, []Record{}, got.Items)
		}
		close(release)
		synctest.Wait()
		for i, ch := range results {
			cancellations[i]()
			if i == 0 || i == 3 {
				continue
			}
			got := <-ch
			require.True(t, got.Available)
			require.Equal(t, []Record{row}, got.Items)
			got.Items[0].AccountName = "modified"
			*got.Items[0].FirstTokenMS = 99
		}
		require.Empty(t, reader.reads.pending)
		require.True(t, reader.List(t.Context(), query(t, "user_id=7&model=model-a", true)).Available)
		require.EqualValues(t, 2, probe.reads.Load())
	})
}

func TestInflightListAllCanceledRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		commands := make(chan context.Context, 3)
		release := make(chan struct{})
		probe := &listProbe{result: func(ctx context.Context, cmd *redis.Cmd) {
			commands <- ctx
			<-release
			cmd.SetVal([]any{"ok", []any{}, []any{}})
		}}
		reader := blockedReader(t, probe)
		f := query(t, "", false)
		first, cancelFirst := context.WithCancel(t.Context())
		second, cancelSecond := context.WithCancel(t.Context())
		a := asyncList(first, reader, f)
		command := <-commands
		b := asyncList(second, reader, f)
		synctest.Wait()
		cancelFirst()
		require.False(t, (<-a).Available)
		require.NoError(t, command.Err())
		cancelSecond()
		require.False(t, (<-b).Available)
		require.ErrorIs(t, command.Err(), context.Canceled)
		// A slow canceled command must not absorb a later caller.
		next := asyncList(t.Context(), reader, f)
		synctest.Wait()
		require.EqualValues(t, 2, probe.reads.Load())
		close(release)
		require.True(t, (<-next).Available)
		synctest.Wait()
		require.Empty(t, reader.reads.pending)
	})
}

func TestInflightListScopeSeparation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		probe := &listProbe{result: func(_ context.Context, cmd *redis.Cmd) {
			<-release
			cmd.SetVal([]any{"ok", []any{}, []any{}})
		}}
		reader, other := blockedReader(t, probe), blockedReader(t, probe)
		var results []<-chan Snapshot
		start := func(s *Store, caller int64, admin bool, raw, auth string) {
			f, ok := Parse(raw, caller, admin)
			require.True(t, ok)
			ctx := t.Context()
			if auth != "" {
				ctx = adminaccess.WithPrincipal(ctx, &adminaccess.Principal{KeyID: auth, CreatorID: caller, Policy: adminaccess.Policy{FullAccess: true}})
			}
			results = append(results, asyncList(ctx, s, f))
		}
		for _, raw := range []string{"", "account_id=31", "user_id=7", "group_id=21", "api_key_id=11", "model=model-a",
			"request_id=same-identifier", "request_id=client:same-identifier", "request_prefix=same-ide", "request_prefix=same-iden"} {
			start(reader, 7, true, raw, "")
		}
		start(other, 7, true, "", "")
		start(reader, 8, true, "", "")
		start(reader, 7, false, "", "")
		start(reader, 8, false, "", "")
		start(reader, 7, true, "", "fixture-a")
		start(reader, 7, true, "", "fixture-b")
		synctest.Wait()
		require.EqualValues(t, len(results), probe.reads.Load())
		close(release)
		for _, result := range results {
			require.True(t, (<-result).Available)
		}
	})
}

func TestInflightListExpiredReplyCannotSucceed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		defer close(release)
		probe := new(listProbe)
		probe.result = func(_ context.Context, cmd *redis.Cmd) {
			// The old connection reports success after its deadline.
			if probe.reads.Load() == 1 {
				<-release
			}
			cmd.SetVal([]any{"ok", []any{}, []any{}})
		}
		reader := blockedReader(t, probe)
		f := query(t, "", false)
		previous := asyncList(t.Context(), reader, f)
		synctest.Wait()
		time.Sleep(cacheTimeout + time.Millisecond)
		synctest.Wait()
		select {
		case out := <-previous:
			require.False(t, out.Available)
		default:
			t.Fatal("a stalled read exceeded its budget")
		}
		require.True(t, reader.List(t.Context(), f).Available)
		require.EqualValues(t, 2, probe.reads.Load())
	})
}

func requireUnavailableNow(t *testing.T, ch <-chan Snapshot) {
	t.Helper()
	select {
	case out := <-ch:
		require.False(t, out.Available)
		require.Equal(t, []Record{}, out.Items)
		require.False(t, out.AsOf.IsZero())
	default:
		t.Fatal("caller is still waiting on blocked Redis")
	}
}

func TestInflightListSaturatedAndUnshareable(t *testing.T) {
	for _, mode := range []string{"saturated", "models", "unshareable"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				release := make(chan struct{})
				unblock := sync.OnceFunc(func() { close(release) })
				defer unblock()
				probe := &listProbe{result: func(_ context.Context, cmd *redis.Cmd) {
					<-release // Ignore cancellation like a stuck transport.
					cmd.SetVal([]any{"ok", []any{}, []any{}})
				}}
				s := blockedReader(t, probe)
				ctx := t.Context()
				if mode == "unshareable" {
					// A principal with no stable key ID must never join another read.
					ctx = adminaccess.WithPrincipal(ctx, &adminaccess.Principal{Policy: adminaccess.Policy{FullAccess: true}})
				}
				// Distinct model-only filters can share one command. They
				// still consume the same bounded set of execution slots.
				commands := maxPendingLists
				suffix := "&api_key_id=11"
				if mode == "models" {
					commands, suffix = 1, ""
				}
				var waiting []<-chan Snapshot
				for i := range maxPendingLists {
					raw := fmt.Sprintf("model=fixture-%d", i) + suffix
					if mode == "unshareable" {
						raw = ""
					}
					waiting = append(waiting, asyncList(ctx, s, query(t, raw, true)))
				}
				synctest.Wait()
				require.EqualValues(t, commands, probe.reads.Load())
				if mode != "unshareable" {
					require.Len(t, s.reads.pending, maxPendingLists)
					// A follower can still join a running scope at capacity.
					follower := asyncList(ctx, s, query(t, "model=fixture-0"+suffix, true))
					synctest.Wait()
					require.Empty(t, follower)
					waiting = append(waiting, follower)
				} else {
					require.Empty(t, s.reads.pending)
				}
				excess := asyncList(ctx, s, query(t, "model=overflow", true))
				synctest.Wait()
				requireUnavailableNow(t, excess)
				require.Equal(t, maxPendingLists, s.reads.running)
				time.Sleep(cacheTimeout)
				synctest.Wait()
				for _, ch := range waiting {
					requireUnavailableNow(t, ch)
				}
				require.Empty(t, s.reads.pending)
				// Deadlines must not free execution slots until the blocked work exits.
				again := asyncList(ctx, s, query(t, "model=again", true))
				synctest.Wait()
				requireUnavailableNow(t, again)
				require.EqualValues(t, commands, probe.reads.Load())
				unblock()
				synctest.Wait()
				require.Zero(t, s.reads.running)
				require.True(t, s.List(ctx, query(t, "", true)).Available)
			})
		})
	}
}

func TestInflightListCanceledWorkersStayBounded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		unblock := sync.OnceFunc(func() { close(release) })
		defer unblock()
		probe := &listProbe{result: func(_ context.Context, cmd *redis.Cmd) {
			<-release
			cmd.SetVal([]any{"ok", []any{}, []any{}})
		}}
		s := blockedReader(t, probe)
		f := query(t, "", true)
		for i := range maxPendingLists + 2 {
			parent := t.Context()
			if i%2 == 0 {
				parent = adminaccess.WithPrincipal(parent, &adminaccess.Principal{Policy: adminaccess.Policy{FullAccess: true}})
			}
			ctx, cancel := context.WithCancel(parent)
			ch := asyncList(ctx, s, f)
			synctest.Wait()
			cancel()
			synctest.Wait()
			requireUnavailableNow(t, ch)
			require.Empty(t, s.reads.pending)
		}
		require.EqualValues(t, maxPendingLists, probe.reads.Load())
		require.Equal(t, maxPendingLists, s.reads.running)
		unblock()
		synctest.Wait()
		require.Zero(t, s.reads.running)
		require.True(t, s.List(t.Context(), f).Available)
	})
}

func TestInflightListUnshareableCancellationLeavesSharedReadIntact(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		unblock := sync.OnceFunc(func() { close(release) })
		defer unblock()
		probe := &listProbe{result: func(_ context.Context, cmd *redis.Cmd) {
			<-release
			cmd.SetVal([]any{"partial", []any{}, []any{}})
		}}
		s := blockedReader(t, probe)
		f := query(t, "", true)
		key := adminaccess.Principal{KeyID: "fixture", Policy: adminaccess.Policy{FullAccess: true}}
		full := adminaccess.WithPrincipal(t.Context(), &key)
		a := asyncList(full, s, f)
		synctest.Wait()
		// Exercise the internal non-sharing path with the same key identity.
		// The HTTP permission check remains outside this package.
		restricted := adminaccess.Principal{KeyID: key.KeyID}
		ctx, cancel := context.WithCancel(adminaccess.WithPrincipal(t.Context(), &restricted))
		b := asyncList(ctx, s, f)
		synctest.Wait()
		require.EqualValues(t, 2, probe.reads.Load())
		cancel()
		synctest.Wait()
		requireUnavailableNow(t, b)
		c := asyncList(full, s, f)
		synctest.Wait()
		require.EqualValues(t, 2, probe.reads.Load())
		unblock()
		for _, result := range []<-chan Snapshot{a, c} {
			got := <-result
			require.True(t, got.Available)
			require.True(t, got.Truncated)
			require.Equal(t, []Record{}, got.Items)
		}
	})
}

func TestInflightListRechecksLocalCoverage(t *testing.T) {
	for _, state := range []string{"partial", "unavailable", "closed"} {
		t.Run(state, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				release := make(chan struct{})
				probe := &listProbe{result: func(_ context.Context, cmd *redis.Cmd) {
					<-release
					cmd.SetVal([]any{"ok", []any{}, []any{}})
				}}
				reader := blockedReader(t, probe)
				f := query(t, "", true)
				pending := asyncList(t.Context(), reader, f)
				synctest.Wait()
				switch state {
				case "closed":
					require.NoError(t, reader.Close())
				case "partial":
					reader.mu.Lock()
					reader.partialUntil = time.Now().Add(heartbeatLease)
					reader.mu.Unlock()
				case "unavailable":
					reader.mu.Lock()
					reader.unavailableUntil = time.Now().Add(leaseTTL)
					reader.mu.Unlock()
				}
				close(release)
				got := <-pending
				require.Equal(t, state == "partial", got.Available)
				require.Equal(t, state == "partial", got.Truncated)
				require.Equal(t, []Record{}, got.Items)
			})
		})
	}
}

func TestInflightListFullWindow(t *testing.T) {
	m := miniredis.RunT(t)
	reader := instrumentReader(t, m, new(listProbe))
	now := time.Now().UTC()
	m.SetTime(now)
	_, err := m.ZAdd(writersKey, float64(now.UnixMilli()), "fixture-generation")
	require.NoError(t, err)
	// Renewal order is deliberately opposite to start time. The first
	// result is the last candidate and the extra lookahead is unreadable.
	for i := 0; i <= maxCandidates; i++ {
		r := listFixtureRow(i)
		r.StartedAt = now.Add(-time.Duration(i/2) * time.Millisecond)
		r.UpdatedAt = now
		if i == 1 {
			r.Model = "fixture-target"
		}
		if i%2 == 0 {
			r.FirstTokenMS = nil
			r.AdminDetails = AdminDetails{}
		}
		data, private := listPayload(t, r)
		if i == 0 {
			data = "invalid"
		}
		id := member(r)
		require.NoError(t, m.Set(rowPrefix+id, data))
		require.NoError(t, m.Set(adminPrefix+id, private))
		for _, index := range []string{allIndex, userIndex(r.UserID)} {
			_, err = m.ZAdd(index, float64(now.UnixMilli()-int64(maxCandidates-i)), id)
			require.NoError(t, err)
		}
	}
	for _, admin := range []bool{true, false} {
		out := reader.List(t.Context(), query(t, "", admin))
		require.True(t, out.Available)
		require.True(t, out.Truncated)
		require.Len(t, out.Items, maxRows)
		for i, item := range out.Items {
			require.Equal(t, listFixtureRow(i+1).LiveID, item.LiveID)
			require.Equal(t, i%2 == 0, item.FirstTokenMS != nil)
			if admin && i%2 == 0 {
				require.Equal(t, "fixture-slot", item.AccountName)
			} else if admin {
				require.Equal(t, AdminDetails{}, item.AdminDetails)
			} else {
				require.Equal(t, Record{Item: item.Item}, item)
			}
		}
		found := reader.List(t.Context(), query(t, "model=fixture-target", admin))
		require.True(t, found.Available)
		require.True(t, found.Truncated)
		require.Len(t, found.Items, 1)
		require.Equal(t, out.Items[0].LiveID, found.Items[0].LiveID)
	}
}

func TestInflightListMemberValidation(t *testing.T) {
	f := query(t, "", true)
	r := listFixtureRow(1)
	data, private := listPayload(t, r)
	for _, id := range []string{"", "07:" + r.LiveID, "+7:" + r.LiveID, "8:" + r.LiveID, member(listFixtureRow(2))} {
		out := decodeList(t.Context(), f, []any{"ok", []any{id}, []any{data, private}})
		require.False(t, out.Available)
	}
	r.RequestID = "client:password-fixture"
	data, private = listPayload(t, r)
	require.False(t, decodeList(t.Context(), f, []any{"ok", []any{member(r)}, []any{data, private}}).Available)
}

func TestInflightListMissingOrMismatchedPayload(t *testing.T) {
	m := miniredis.RunT(t)
	reader := instrumentReader(t, m, new(listProbe))
	now := time.Now().UTC()
	m.SetTime(now)
	_, err := m.ZAdd(writersKey, float64(now.UnixMilli()), "fixture-generation")
	require.NoError(t, err)
	r := listFixtureRow(1)
	for _, id := range []string{member(r), member(listFixtureRow(2))} {
		_, err = m.ZAdd(userIndex(r.UserID), float64(now.UnixMilli()), id)
		require.NoError(t, err)
	}
	data, private := listPayload(t, r)
	require.NoError(t, m.Set(rowPrefix+member(r), data))
	admin := query(t, "user_id=7", true)
	require.False(t, reader.List(t.Context(), admin).Available)
	wrong := r
	wrong.APIKeyID++
	_, otherDetail := listPayload(t, wrong)
	require.NoError(t, m.Set(adminPrefix+member(r), otherDetail))
	require.False(t, reader.List(t.Context(), admin).Available)
	// A missing row earlier in the MGET must not shift the remaining pair.
	personal := reader.List(t.Context(), query(t, "", false))
	require.Equal(t, []Record{{Item: r.Item}}, personal.Items)
	require.NoError(t, m.Set(adminPrefix+member(r), private))
	require.Equal(t, []Record{r}, reader.List(t.Context(), admin).Items)
	_, err = m.ZAdd(userIndex(r.UserID), float64(now.UnixMilli()), "8:"+r.LiveID)
	require.NoError(t, err)
	require.False(t, reader.List(t.Context(), query(t, "", false)).Available)
}

// The child publishes only into the parent's disposable in-memory fixture.
func TestInflightListProcessHandoff(t *testing.T) {
	const marker = "fixture-publisher"
	if os.Args[len(os.Args)-1] == marker {
		input := bufio.NewScanner(os.Stdin)
		require.True(t, input.Scan())
		addr := input.Text()
		host, _, err := net.SplitHostPort(addr)
		require.NoError(t, err)
		require.True(t, net.ParseIP(host).IsLoopback())
		writer := fixture(t, addr)
		l := writer.Begin(sample())
		l.FirstToken(0)
		require.True(t, input.Scan())
		l.End()
		waitList(t, writer, query(t, "", false), 0, "")
		return
	}

	m := miniredis.RunT(t)
	reader := instrumentReader(t, m, new(listProbe))
	q := query(t, "", false)
	require.False(t, reader.List(t.Context(), q).Available)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	binary, err := os.Executable()
	require.NoError(t, err)
	child := exec.CommandContext(ctx, binary, "-test.run=^TestInflightListProcessHandoff$", "--", marker)
	input, err := child.StdinPipe()
	require.NoError(t, err)
	require.NoError(t, child.Start())
	defer func() {
		_ = input.Close()
		if child.ProcessState == nil {
			_ = child.Wait()
		}
	}()
	_, err = fmt.Fprintln(input, m.Addr())
	require.NoError(t, err)
	waitList(t, reader, q, 1, "streaming")
	successor := fixture(t, m.Addr())
	in := sample()
	in.UserID++
	l := successor.Begin(in)
	defer l.End()
	admin := query(t, "", true)
	waitList(t, reader, admin, 2, "")
	_, err = fmt.Fprintln(input, "finish")
	require.NoError(t, err)
	require.NoError(t, child.Wait())
	out := reader.List(t.Context(), q)
	require.True(t, out.Available)
	require.False(t, out.Truncated)
	require.Empty(t, out.Items)
	require.Equal(t, in.UserID, waitList(t, reader, admin, 1, "waiting")[0].UserID)
}
