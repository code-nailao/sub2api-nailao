//go:build integration

package sourcesinvoices

import (
	"encoding/json"
	"net/http"
	"strconv"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestInvoiceOrderListMinimumPostgres(t *testing.T) {
	db, user, admin, _, policy := feeFixture(t)
	check := func(query string, minimum int64, total, count int) {
		t.Helper()
		var page map[string]json.RawMessage
		call(t, user, "GET", "/invoices/orders"+query, nil, http.StatusOK, &page)
		require.Len(t, page, 3)
		require.Equal(t, strconv.FormatInt(minimum, 10), string(page["minimum_amount_cents"]))
		require.Equal(t, strconv.Itoa(total), string(page["total"]))
		var items []map[string]json.RawMessage
		require.NoError(t, json.Unmarshal(page["items"], &items))
		require.NotNil(t, items)
		require.Len(t, items, count)
		for _, item := range items {
			require.Contains(t, item, "remaining_cents")
			for _, key := range []string{"minimum_amount_cents", "seller", "fee_bps", "tax_bps", "rules", "headers", "available_cents"} {
				require.NotContains(t, item, key)
			}
		}
	}
	check("?q=pay-14", 100, 1, 1)
	check("?eligible=true&q=pay-14&page_size=1&page=2", 100, 1, 0)
	check("?eligible=false&q=pay-14", 100, 0, 0)
	var adminPage map[string]json.RawMessage
	call(t, admin, "GET", "/admin/invoices/orders?eligible=true", nil, http.StatusOK, &adminPage)
	require.Len(t, adminPage, 2)
	require.NotContains(t, adminPage, "minimum_amount_cents")

	policy.MinimumAmountCents = 0
	call(t, admin, "PUT", policyPath, policy, 200, nil)
	check("?eligible=true&q=pay-14", 0, 1, 1)
	_, a := paidApplication(t, user, 14)
	_, err := db.Exec(`UPDATE settings SET value='{"revision":"broken","minimum_amount_cents":null}' WHERE key=$1`, invoicePolicyKey)
	require.NoError(t, err)
	check("?q=pay-14", 10_000, 1, 1)
	check("?eligible=true&q=missing", 10_000, 0, 0)
	call(t, user, "POST", "/invoices/preview", map[string]any{"order_ids": a.OrderIDs}, 500, nil)
	call(t, user, "POST", "/invoices", a, 500, nil)
	requireNoInvoiceClaims(t, db)
	assertBalanceHistory(t, db, "1.00000001", 0, 0)
}

func TestInvoiceOrderQueryPages(t *testing.T) {
	db, other, admin := partialInvoiceFixture(t)
	setInitialInvoiceMinimum(t, admin, 100)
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

func TestInvoiceRequesterSearchAndPrivacy(t *testing.T) {
	db, user, admin := partialInvoiceFixture(t)
	setInitialInvoiceMinimum(t, admin, 0)
	other := routes(New(db), 2, domain.RoleUser)
	execSQL(t, db, `UPDATE users SET username='样本Ab%_',email='Account@Example.invalid' WHERE id=1`)
	call(t, other, "POST", "/invoices/headers", header{Kind: "person", Name: "示例抬头"}, 200, nil)
	// Invoice #1 belongs to someone other than user #1. Keep the delivery
	// address and the registered address distinct, even on the same invoice.
	_, first := previewPartialInvoice(t, other, 100, 2)
	submitPartialInvoice(t, db, other, first)
	for range 2 {
		_, a := previewPartialInvoice(t, user, 100, -3)
		a.Email = "delivery@example.invalid"
		submitPartialInvoice(t, db, user, a)
	}
	call(t, admin, "POST", "/admin/invoices/2/finance", map[string]bool{"confirmed": true}, 200, nil)
	list := func(r http.Handler, query string, total int, ids ...int) []map[string]json.RawMessage {
		t.Helper()
		path := "/invoices?"
		if r == admin {
			path = "/admin" + path
		}
		var page struct {
			Total int
			Items []map[string]json.RawMessage
		}
		call(t, r, "GET", path+query, nil, 200, &page)
		require.Equal(t, total, page.Total, query)
		require.Len(t, page.Items, len(ids), query)
		for n, id := range ids {
			item := page.Items[n]
			require.Equal(t, strconv.Itoa(id), string(item["id"]), query)
			if r != admin {
				for _, key := range []string{"requester", "user_id", "finance_sent_by", "reworks", "rework_id"} {
					require.NotContains(t, item, key)
				}
			}
		}
		return page.Items
	}
	for _, q := range []string{"样本aB", "COUNT%40Ex", "%25", "_", "uId:001"} {
		rows := list(admin, "q="+q, 2, 3, 2)
		for _, row := range rows {
			require.Equal(t, "1", string(row["user_id"]))
			require.JSONEq(t, `{"username":"样本Ab%_","email":"Account@Example.invalid"}`, string(row["requester"]))
			require.Equal(t, `"delivery@example.invalid"`, string(row["email"]))
		}
		list(user, "q="+q, 0)
		list(other, "q="+q, 0)
	}
	list(admin, "q=1", 3, 3, 2, 1)
	list(user, "q=1", 0)
	list(admin, "q=uid:2", 1, 1)
	list(admin, "q=account&stage=processing", 1, 2)
	list(admin, "q=account&page_size=1&page=2", 2, 2)
	list(admin, "q=account&page_size=1&page=3", 2)
	list(admin, "q=UID:999999999999999999999", 0)
	list(user, "q=delivery", 2, 3, 2)
	list(user, "invoice_id=2", 1, 2)
	list(other, "invoice_id=2", 0)
	list(other, "q=delivery", 0)
	execSQL(t, db, "UPDATE users SET deleted_at=now() WHERE id=1")
	list(admin, "q=account", 0)
	list(admin, "q=样本", 0)
	for _, row := range list(admin, "q=uid:1", 2, 3, 2) {
		require.Equal(t, "1", string(row["user_id"]))
		require.NotContains(t, row, "requester")
	}
}
