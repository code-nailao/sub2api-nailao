//go:build unit

// Package inflighttest provides a process-local live usage fixture.
package inflighttest

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/sourcesinflight"
	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
)

// New owns the simulated server and both clients for the duration of t.
func New(t *testing.T) (*sourcesinflight.Store, *miniredis.Miniredis) {
	t.Helper()
	m := miniredis.RunT(t)
	base := redis.NewClient(&redis.Options{Addr: m.Addr()})
	t.Cleanup(func() { require.NoError(t, base.Close()) })
	store := sourcesinflight.New(base)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	return store, m
}
