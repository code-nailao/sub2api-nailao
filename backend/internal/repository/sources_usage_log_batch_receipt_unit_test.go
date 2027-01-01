//go:build unit

package repository

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

func TestUsageLogRepositoryFlushCreateBatchReceiptRead(t *testing.T) {
	var lookupErr = errors.New("fixture lookup failure")
	for _, tc := range []struct {
		name       string
		recheck    bool
		recheckErr error
	}{
		{name: "complete receipts need no followup query"},
		{name: "read back both keys once and report the unresolved key", recheck: true},
		{name: "read failure reaches both waiters without another write", recheck: true, recheckErr: lookupErr},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			require.NoError(t, err)
			defer func() { _ = db.Close() }()
			repo := &usageLogRepository{sql: db}
			at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
			newRequest := func(requestID string, keyID int64) usageLogCreateRequest {
				log := &service.UsageLog{RequestID: requestID, APIKeyID: keyID}
				return usageLogCreateRequest{
					log:      log,
					prepared: prepareUsageLogInsert(log),
					resultCh: make(chan usageLogCreateResult, 1),
				}
			}
			batch := []usageLogCreateRequest{
				newRequest("fixture-fresh", 7),
				newRequest("fixture-conflict", 7),
				newRequest("fixture-conflict", 8),
				newRequest("fixture-conflict", 7),
			}
			receiptTime := fmt.Sprintf("%q", at.Format(time.RFC3339))
			conflictOne := fmt.Sprintf(`"id":2,"created_at":%s`, receiptTime)
			conflictTwo := fmt.Sprintf(`"id":3,"created_at":%s`, receiptTime)
			if tc.recheck {
				conflictOne, conflictTwo = `"id":null,"created_at":null`, `"id":null,"created_at":null`
			}
			mock.ExpectQuery("WITH input").
				WillReturnRows(sqlmock.NewRows([]string{"receipt"}).AddRow(fmt.Sprintf(`[
					{"request_id":"fixture-fresh","api_key_id":7,"id":1,"created_at":%s,"inserted":true},
					{"request_id":"fixture-conflict","api_key_id":7,%s,"inserted":false},
					{"request_id":"fixture-conflict","api_key_id":8,%s,"inserted":false}
				]`, receiptTime, conflictOne, conflictTwo)))
			if tc.recheck {
				followup := mock.ExpectQuery("SELECT existing.request_id, existing.api_key_id, existing.id, existing.created_at").
					WithArgs(pq.Array([]string{"fixture-conflict", "fixture-conflict"}), pq.Array([]int64{7, 8}))
				if tc.recheckErr != nil {
					followup.WillReturnError(tc.recheckErr)
				} else {
					followup.WillReturnRows(sqlmock.NewRows([]string{"request_id", "api_key_id", "id", "created_at"}).
						AddRow("fixture-conflict", 8, 3, at))
				}
			}

			repo.flushCreateBatch(db, batch)
			expected := []int64{1, 2, 3, 2}
			if tc.recheck {
				expected[1], expected[3] = 0, 0
			}
			if tc.recheckErr != nil {
				expected[2] = 0
			}
			for i, req := range batch {
				res := <-req.resultCh
				require.Equal(t, i == 0, res.inserted)
				require.Equal(t, expected[i], req.log.ID)
				if expected[i] != 0 {
					require.NoError(t, res.err)
					require.Equal(t, at, req.log.CreatedAt)
					continue
				}
				require.ErrorIs(t, res.err, errUsageLogBatchReceiptUnavailable)
				require.True(t, service.IsUsageLogCreateNotPersisted(res.err))
				require.True(t, req.log.CreatedAt.IsZero())
				if tc.recheckErr != nil {
					require.ErrorIs(t, res.err, tc.recheckErr)
				}
			}
			require.NoError(t, mock.ExpectationsWereMet())
		})
	}
}
