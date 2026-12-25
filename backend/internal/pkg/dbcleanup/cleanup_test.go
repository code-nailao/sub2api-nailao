package dbcleanup

import (
	"database/sql"
	"errors"
	"github.com/stretchr/testify/require"
	"testing"
)

type failedCleanup struct{ err error }

func (f failedCleanup) Close() error    { return f.err }
func (f failedCleanup) Rollback() error { return f.err }
func TestCleanupErrors(t *testing.T) {
	original := errors.New("write failed")
	secondary := errors.New("cleanup failed")
	result := original
	Rollback(failedCleanup{sql.ErrTxDone}, &result)
	require.Equal(t, original, result)
	Rollback(failedCleanup{secondary}, &result)
	require.ErrorIs(t, result, original)
	require.ErrorIs(t, result, secondary)
	result = nil
	Close(failedCleanup{secondary}, &result)
	require.ErrorIs(t, result, secondary)
	Close(failedCleanup{original}, &result)
	require.ErrorIs(t, result, original)
	require.ErrorIs(t, result, secondary)
}
