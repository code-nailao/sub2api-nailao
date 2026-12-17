//go:build integration

package sourcesinvoices

import (
	"strconv"
	"testing"

	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

// Mimic the old reviewer's exact release/status pair. Its transaction must
// fail before it can expose an issued sibling to refund or another invoice.
func TestSplitInvoicePreventsLegacyRelease(t *testing.T) {
	db, user, admin := partialInvoiceFixture(t)
	setInitialInvoiceMinimum(t, admin, 100)
	_, first := previewPartialInvoice(t, user, 100, 1)
	id := submitPartialInvoice(t, db, user, first)
	_, second := previewPartialInvoice(t, user, 200, 1)
	sibling := submitPartialInvoice(t, db, user, second)
	review := func(id int64, d decision) {
		call(t, admin, "PATCH", "/admin/invoices/"+strconv.FormatInt(id, 10), d, 200, nil)
	}
	review(sibling, decision{Status: "issued", Number: "DEMO-ISSUED"})
	checkGuards := func(want int) {
		var count int
		require.NoError(t, db.QueryRow("SELECT count(*) FROM sources_invoice_split_reviews").Scan(&count))
		require.Equal(t, want, count)
	}
	checkGuards(1)
	// Check idempotence when upgrading a database with pending splits.
	execSQL(t, db, "DELETE FROM sources_invoice_split_reviews")
	migration, err := migrations.FS.ReadFile("291_sources_invoice_split_reviews.sql")
	require.NoError(t, err)
	execSQL(t, db, string(migration))
	execSQL(t, db, string(migration))
	checkGuards(1)
	tx, err := db.Begin()
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	result, err := tx.Exec("UPDATE sources_invoice_orders SET released_at=now() WHERE invoice_id=$1 AND released_at IS NULL", id)
	require.NoError(t, err)
	n, err := result.RowsAffected()
	require.NoError(t, err)
	require.EqualValues(t, 1, n)
	_, err = tx.Exec("UPDATE sources_invoices SET status='rejected',reason='review',reviewed_at=now(),reviewed_by=3 WHERE id=$1", id)
	var pg *pq.Error
	require.ErrorAs(t, err, &pg)
	require.Equal(t, pq.ErrorCode("23503"), pg.Code)
	require.NoError(t, tx.Rollback())
	checkPartialOrders(t, user, admin, partialOrderState{1, "PAY-1", 719, 200, 100, 419})
	review(id, decision{Status: "rejected", Reason: "review"})
	checkGuards(0)
	checkPartialOrders(t, user, admin, partialOrderState{1, "PAY-1", 719, 200, 0, 519})
	// The original refund guard must still be active for the issued part.
	var held bool
	require.NoError(t, db.QueryRow("SELECT EXISTS(SELECT 1 FROM sources_invoice_orders WHERE order_id=1 AND released_at IS NULL)").Scan(&held))
	require.True(t, held)
}
