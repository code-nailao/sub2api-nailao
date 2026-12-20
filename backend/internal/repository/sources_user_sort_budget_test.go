//go:build unit

package repository

import (
	"context"
	"errors"
	"testing"
	"time"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/stretchr/testify/require"
)

func TestSourcesUserSpendSortBudget(t *testing.T) {
	sentinel := errors.New("list failed")
	parent := context.Background()
	start := time.Now()
	calls := 0
	_, err := loadUserListPage(parent, " TOTAL_SPENT ", func(ctx context.Context) ([]*dbent.User, error) {
		calls++
		deadline, ok := ctx.Deadline()
		require.True(t, ok)
		require.WithinDuration(t, start.Add(5*time.Second), deadline, time.Second)
		// Non-spend orders stay available even if another admin is sorting by spend.
		_, err := loadUserListPage(parent, "total_recharged", func(other context.Context) ([]*dbent.User, error) {
			require.Equal(t, parent, other)
			calls++
			return nil, nil
		})
		require.NoError(t, err)
		blocked, cancel := context.WithTimeout(parent, 30*time.Millisecond)
		defer cancel()
		_, err = loadUserListPage(blocked, "total_spent", func(context.Context) ([]*dbent.User, error) {
			t.Fatal("another global spend sort entered the database")
			return nil, nil
		})
		require.ErrorIs(t, err, context.DeadlineExceeded)
		return nil, sentinel
	})
	require.ErrorIs(t, err, sentinel)
	canceled, cancel := context.WithCancel(parent)
	cancel()
	_, err = loadUserListPage(canceled, "total_spent", func(context.Context) ([]*dbent.User, error) {
		t.Fatal("canceled sort reached the database")
		return nil, nil
	})
	require.ErrorIs(t, err, context.Canceled)
	// A failed query still releases its slot and an earlier caller deadline wins.
	short, stop := context.WithTimeout(parent, time.Second)
	defer stop()
	_, err = loadUserListPage(short, "total_spent", func(ctx context.Context) ([]*dbent.User, error) {
		deadline, _ := ctx.Deadline()
		expected, _ := short.Deadline()
		require.True(t, deadline.Equal(expected))
		calls++
		return nil, nil
	})
	require.NoError(t, err)
	require.Equal(t, 3, calls)
}
