//go:build integration

package routes

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/sourcesinflight"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

// A second copy of this test binary uses only the disposable Redis endpoint
// passed over its private pipe. No supervisor, gateway or background job runs.
func TestInflightServingProcesses(t *testing.T) {
	const writer = "inflight-fixture-writer"
	if os.Args[len(os.Args)-1] == writer {
		input := bufio.NewScanner(os.Stdin)
		require.True(t, input.Scan())
		client := redis.NewClient(&redis.Options{Addr: input.Text()})
		t.Cleanup(func() { require.NoError(t, client.Close()) })
		s := sourcesinflight.New(client)
		t.Cleanup(func() { require.NoError(t, s.Close()) })
		l := s.Begin(sourcesinflight.Start{UserID: 7, APIKeyID: 11, Model: "model-a", RequestID: "client:target-query", Stream: true})
		l.Attempt(21, "fixture-slot")
		l.Streaming()
		input.Scan() // EOF simulates exit without the final request callback.
		return
	}

	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	base := startAuthRouteRedis(t, ctx)
	reader := sourcesinflight.NewReader(base)
	t.Cleanup(func() { require.NoError(t, reader.Close()) })
	admin, ok := sourcesinflight.Parse("request_id=target-query", 1, true)
	require.True(t, ok)
	require.False(t, reader.List(ctx, admin).Available)
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestInflightServingProcesses$", "--", writer)
	child.Env = []string{"GOMAXPROCS=2"}
	in, err := child.StdinPipe()
	require.NoError(t, err)
	require.NoError(t, child.Start())
	defer func() {
		_ = in.Close()
		if child.ProcessState == nil {
			_ = child.Wait()
		}
	}()
	_, err = fmt.Fprintln(in, base.Options().Addr)
	require.NoError(t, err)
	f, ok := sourcesinflight.Parse("api_key_id=11", 7, false)
	require.True(t, ok)
	var first sourcesinflight.Record
	require.Eventually(t, func() bool {
		out := reader.List(ctx, f)
		if out.Available && len(out.Items) == 1 && out.Items[0].Stage == "streaming" {
			first = out.Items[0]
			return true
		}
		return false
	}, 10*time.Second, 50*time.Millisecond)
	require.Zero(t, first.AccountID)
	require.Empty(t, first.AccountName)
	other, ok := sourcesinflight.Parse("", 8, false)
	require.True(t, ok)
	out := reader.List(ctx, other)
	require.True(t, out.Available)
	require.Empty(t, out.Items)
	require.Eventually(t, func() bool {
		out := reader.List(ctx, f)
		return out.Available && len(out.Items) == 1 && out.Items[0].LiveID == first.LiveID &&
			out.Items[0].UpdatedAt.After(first.UpdatedAt)
	}, 20*time.Second, 200*time.Millisecond)
	// Fill both general indexes *after* the target's first renewal. The
	// target is now exactly rank 513. Neither lookup may start with the
	// initial 512 general-list candidates, even on a different reader.
	otherWriter := sourcesinflight.New(base)
	t.Cleanup(func() { require.NoError(t, otherWriter.Close()) })
	var recent []*sourcesinflight.Lease
	for i := range 512 {
		recent = append(recent, otherWriter.Begin(sourcesinflight.Start{UserID: 7, APIKeyID: 12, Model: "model-b",
			RequestID: fmt.Sprintf("client:recent-%08d", i)}))
	}
	require.Eventually(t, func() bool {
		for _, suffix := range []string{"all", "user:7"} {
			rank, err := base.ZRevRank(ctx, "sources:usage:live:v2:"+suffix, "7:"+first.LiveID).Result()
			if err != nil || rank != 512 {
				return false
			}
		}
		return true
	}, 5*time.Second, 20*time.Millisecond)
	for _, isAdmin := range []bool{false, true} {
		for _, raw := range []string{"request_id=target-query", "request_id=client:target-query", "request_prefix=target-q"} {
			f, valid := sourcesinflight.Parse(raw, 7, isAdmin)
			require.True(t, valid)
			found := reader.List(ctx, f)
			require.True(t, found.Available)
			require.False(t, found.Truncated)
			require.Len(t, found.Items, 1)
			require.Equal(t, first.LiveID, found.Items[0].LiveID)
			if isAdmin {
				require.Equal(t, "fixture-slot", found.Items[0].AccountName)
			} else {
				require.Empty(t, found.Items[0].AccountName)
			}
		}
	}
	for _, l := range recent {
		l.End()
	}
	require.NoError(t, in.Close())
	require.NoError(t, child.Wait())
	// The surviving publisher cannot attest for its missing peer.
	require.Eventually(t, func() bool {
		out := reader.List(ctx, admin)
		return out.Available && out.Truncated && len(out.Items) == 1
	}, 8*time.Second, 200*time.Millisecond)
	require.Len(t, reader.List(ctx, f).Items, 1)
	require.Eventually(t, func() bool {
		out := reader.List(ctx, f)
		return out.Available && out.Truncated && len(out.Items) == 0
	}, 35*time.Second, 200*time.Millisecond)
}
