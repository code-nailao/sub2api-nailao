// Package dbcleanup preserves errors encountered while leaving a database scope.
package dbcleanup

import (
	"database/sql"
	"errors"
	"io"
)

// Rollback runs on every exit, including panic. A completed transaction
// already returned its commit or rollback result to the caller.
func Rollback(tx interface{ Rollback() error }, result *error) {
	if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
		*result = errors.Join(*result, err)
	}
}

// Close preserves both the scan error and any error reported on early close.
func Close(rows io.Closer, result *error) {
	if err := rows.Close(); err != nil {
		*result = errors.Join(*result, err)
	}
}
