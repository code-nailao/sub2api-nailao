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
		defer client.Close()
		s := sourcesinflight.New(client)
		defer s.Close()
		l := s.Begin(sourcesinflight.Start{UserID: 7, APIKeyID: 11, Model: "model-a", Stream: true})
		l.Attempt(21)
		l.Streaming()
		input.Scan() // EOF simulates exit without the final request callback.
		return
	}

	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	base := startAuthRouteRedis(t, ctx)
	reader := sourcesinflight.New(base)
	defer reader.Close()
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
	require.NoError(t, in.Close())
	require.NoError(t, child.Wait())
	require.Len(t, reader.List(ctx, f).Items, 1)
	require.Eventually(t, func() bool {
		out := reader.List(ctx, f)
		return out.Available && len(out.Items) == 0
	}, 35*time.Second, 200*time.Millisecond)
}
