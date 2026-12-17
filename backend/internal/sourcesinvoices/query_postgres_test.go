//go:build integration

package sourcesinvoices

import (
	"net/http"
	"strconv"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestInvoiceOrderQueryPages(t *testing.T) {
	db, other, admin := partialInvoiceFixture(t)
	buyer := routes(New(db), 2, domain.RoleUser)
	call(t, buyer, "POST", "/invoices/headers", header{Kind: "person", Name: "示例抬头"}, 200, nil)
	// Equal timestamps sort by descending signed ID. Exhaust the first
	// source across two invoices so filtering must precede pagination.
	execSQL(t, db, `UPDATE payment_orders SET created_at='epoch' WHERE user_id=2;
		UPDATE sources_invoice_credits SET created_at='epoch' WHERE user_id=2;
		UPDATE sources_admin_deposits SET created_at='epoch' WHERE user_id=2`)
	q, first := previewPartialInvoice(t, buyer, 100, 2)
	firstID := submitPartialInvoice(t, db, buyer, first)
	_, rest := previewPartialInvoice(t, buyer, q.Max-100, 2)
	lastID := submitPartialInvoice(t, db, buyer, rest)

	check := func(router http.Handler, path string, total int, ids ...int64) {
		t.Helper()
		var page partialOrderPage
		call(t, router, "GET", path, nil, 200, &page)
		require.Equal(t, total, page.Total, path)
		require.Len(t, page.Items, len(ids), path)
		for i, id := range ids {
			require.Equal(t, id, page.Items[i].ID, path)
		}
	}
	const byEmail = "/admin/invoices/orders?q=BuYeR-B&page_size=1"
	check(admin, byEmail, 3, 2)
	check(admin, byEmail+"&page=2", 3, -2)
	check(admin, byEmail+"&page=4", 3)
	check(admin, byEmail+"&eligible=true", 2, -2)
	check(admin, byEmail+"&eligible=true&page=2", 2, -7)
	check(admin, byEmail+"&eligible=true&page=3", 2)
	check(admin, byEmail+"&eligible=false", 1, 2)
	check(buyer, "/invoices/orders?eligible=true", 2, -2, -7)
	check(buyer, "/invoices/orders?q=buyer-b", 0)
	check(buyer, "/invoices/orders?q=buyer-b&eligible=false", 0)
	check(other, "/invoices/orders?q=pay-2", 0)

	// The second invoice has its own part but no parent row of its own.
	var page invoiceResult
	call(t, admin, "GET", "/admin/invoices?q=pay-2&status=pending&page_size=1", nil, 200, &page)
	require.Equal(t, 2, page.Total)
	require.Len(t, page.Items, 1)
	require.Equal(t, lastID, page.Items[0].ID)
	require.Equal(t, []int64{2}, page.Items[0].IDs)
	call(t, other, "GET", "/invoices?invoice_id="+strconv.FormatInt(lastID, 10), nil, 200, &page)
	require.Zero(t, page.Total)
	require.Empty(t, page.Items)

	// The site-wide aggregation and the targeted lookup must agree when
	// the same reservation has both an issued part and a pending part.
	call(t, admin, "PATCH", "/admin/invoices/"+strconv.FormatInt(firstID, 10),
		decision{Status: "issued", Number: "TEST-QUERY"}, 200, nil)
	var all, filtered partialOrderPage
	call(t, admin, "GET", "/admin/invoices/orders?eligible=false&page_size=50", nil, 200, &all)
	call(t, admin, "GET", byEmail+"&eligible=false", nil, 200, &filtered)
	require.Len(t, filtered.Items, 1)
	require.Equal(t, partialOrderState{2, "PAY-2", q.Max, 100, q.Max - 100, 0}, filtered.Items[0].partialOrderState)
	require.Contains(t, all.Items, filtered.Items[0])
	check(admin, "/admin/invoices/orders?eligible=false&page_size=1&page=100", all.Total)
}
