//go:build integration

package sourcesinvoices

import (
	"database/sql"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type partialOrderState struct {
	ID        int64
	Number    string `json:"order_no"`
	Paid      int64  `json:"paid_cents"`
	Issued    int64  `json:"issued_cents"`
	Pending   int64  `json:"pending_cents"`
	Remaining int64  `json:"remaining_cents"`
}

type partialLineResult struct {
	partialOrderState
	// A selected but unused order must explicitly carry zero in a quote.
	Allocated *int64 `json:"allocated_cents"`
}

func (o partialOrderState) line(cents int64) partialLineResult {
	return partialLineResult{partialOrderState: o, Allocated: &cents}
}

type partialQuoteResult struct {
	RequestID    string `json:"request_id"`
	Amount       int64  `json:"amount_cents"`
	Max          int64  `json:"max_amount_cents"`
	Minimum      *int64 `json:"minimum_amount_cents"`
	BelowMinimum *bool  `json:"below_minimum"`
	Headers      []quoteHeader
	Options      []invoiceTerms
	Lines        []partialLineResult
}

type partialOrderPage struct {
	Total int
	Items []struct {
		partialOrderState
		Eligible  bool
		UserID    int64  `json:"user_id"`
		UserEmail string `json:"user_email"`
	}
}

func previewPartialInvoice(t *testing.T, user http.Handler, amount int64, ids ...int64) (partialQuoteResult, application) {
	t.Helper()
	body := gin.H{"order_ids": ids, "amount_cents": amount}
	var q partialQuoteResult
	call(t, user, "POST", "/invoices/preview", body, 200, &q)
	require.Equal(t, amount, q.Amount)
	require.Len(t, q.Headers, 1)
	require.NotEmpty(t, q.RequestID)
	require.NotEmpty(t, q.Headers[0].PreviewRevision)
	return q, application{
		HeaderID: q.Headers[0].ID, OrderIDs: ids, AmountCents: invoiceAmount(amount),
		RequestID: q.RequestID, PreviewRevision: q.Headers[0].PreviewRevision,
	}
}

func submitPartialInvoice(t *testing.T, db *sql.DB, user http.Handler, body application) int64 {
	t.Helper()
	call(t, user, "POST", "/invoices", body, 200, nil)
	var id int64
	require.NoError(t, db.QueryRow(`SELECT id FROM sources_invoices WHERE request_id=$1 AND amount_cents=$2`,
		body.RequestID, body.AmountCents).Scan(&id))
	return id
}

func checkPartialOrders(t *testing.T, user, admin http.Handler, want ...partialOrderState) {
	t.Helper()
	for path, router := range map[string]http.Handler{
		"/invoices/orders?page_size=50":                 user,
		"/admin/invoices/orders?page_size=50&q=buyer-a": admin,
	} {
		var page partialOrderPage
		call(t, router, "GET", path, nil, 200, &page)
		require.Len(t, page.Items, page.Total)
		byID := make(map[int64]partialOrderState)
		for _, item := range page.Items {
			if router == admin {
				require.EqualValues(t, 1, item.UserID)
				require.Equal(t, "buyer-a", item.UserEmail)
			} else {
				require.Zero(t, item.UserID)
				require.Empty(t, item.UserEmail)
			}
			require.Equal(t, item.Remaining > 0, item.Eligible, "order %d", item.ID)
			require.NotContains(t, byID, item.ID)
			byID[item.ID] = item.partialOrderState
		}
		for _, order := range want {
			require.Equal(t, order, byID[order.ID], path)
		}
	}
}

func checkPartialHistory(t *testing.T, user, admin http.Handler, id int64, status string, lines ...partialLineResult) {
	t.Helper()
	var amount int64
	var ids []int64
	for _, line := range lines {
		ids = append(ids, line.ID)
		amount += *line.Allocated
	}
	for path, router := range map[string]http.Handler{"/invoices": user, "/admin/invoices": admin} {
		var page struct {
			Total int
			Items []struct {
				ID     int64
				Status string
				Amount int64   `json:"amount_cents"`
				IDs    []int64 `json:"order_ids"`
				Lines  []partialLineResult
			}
		}
		call(t, router, "GET", path+"?invoice_id="+strconv.FormatInt(id, 10), nil, 200, &page)
		require.Equal(t, 1, page.Total)
		require.Len(t, page.Items, 1)
		item := page.Items[0]
		require.Equal(t, id, item.ID)
		require.Equal(t, status, item.Status)
		require.Equal(t, amount, item.Amount)
		require.ElementsMatch(t, ids, item.IDs)
		require.Equal(t, lines, item.Lines, path)
	}
}

func partialInvoiceFixture(t *testing.T) (*sql.DB, http.Handler, http.Handler) {
	t.Helper()
	db := postgres(t)
	seed(t, db)
	h := New(db)
	user := routes(h, 1, domain.RoleUser)
	call(t, user, "POST", "/invoices/headers", header{Kind: "person", Name: "示例抬头"}, 200, nil)
	return db, user, routes(h, 3, domain.RoleAdmin)
}

func TestPartialInvoiceMixedOrders(t *testing.T) {
	db, user, admin := partialInvoiceFixture(t)
	setInitialInvoiceMinimum(t, admin, 0)
	// AD-8 predates the whole selection. PAY-14 comes first among selected
	// orders, then equal timestamps must use signed IDs, not request order.
	execSQL(t, db, `UPDATE sources_admin_deposits SET created_at='epoch' WHERE id=8;
		UPDATE payment_orders SET created_at='2000-01-01' WHERE id=14;
		UPDATE sources_admin_deposits SET created_at='2000-01-02' WHERE id=5;
		UPDATE sources_invoice_credits SET created_at='2000-01-02' WHERE id=1;
		UPDATE payment_orders SET created_at='2000-01-02' WHERE id=1`)
	payment := partialOrderState{14, "PAY-14", 719, 0, 0, 719}
	deposit := partialOrderState{-5, "AD-5", 301, 0, 0, 301}
	transfer := partialOrderState{-1, "TR-1", 345, 0, 0, 345}
	unused := partialOrderState{1, "PAY-1", 719, 0, 0, 719}
	unselected := partialOrderState{-8, "AD-8", 450, 0, 0, 450}
	q, first := previewPartialInvoice(t, user, 719+301+100, 1, -1, 14, -5, 1)
	require.EqualValues(t, 719+301+345+719, q.Max)
	require.Equal(t, []partialLineResult{payment.line(719), deposit.line(301), transfer.line(100), unused.line(0)}, q.Lines)
	// Even dropping only the zero allocation changes the reviewed selection.
	changed := first
	changed.OrderIDs = []int64{-1, 14, -5}
	call(t, user, "POST", "/invoices", changed, 409, nil)
	firstID := submitPartialInvoice(t, db, user, first)
	var untouched bool
	require.NoError(t, db.QueryRow(`SELECT NOT EXISTS (SELECT FROM sources_invoice_orders WHERE order_id IN (1,-8))
		AND NOT EXISTS (SELECT FROM sources_invoice_order_parts WHERE order_id IN (1,-8))`).Scan(&untouched))
	require.True(t, untouched)
	payment.Pending, payment.Remaining = 719, 0
	deposit.Pending, deposit.Remaining = 301, 0
	transfer.Pending, transfer.Remaining = 100, 245
	checkPartialOrders(t, user, admin, payment, deposit, transfer, unused, unselected)
	checkPartialHistory(t, user, admin, firstID, "pending", payment.line(719), deposit.line(301), transfer.line(100))

	review := func(id int64, d decision) {
		t.Helper()
		call(t, admin, "PATCH", "/admin/invoices/"+strconv.FormatInt(id, 10), d, 200, nil)
	}
	review(firstID, decision{Status: "issued", Number: "TEST-A"})
	payment.Issued, payment.Pending = 719, 0
	deposit.Issued, deposit.Pending = 301, 0
	transfer.Issued, transfer.Pending = 100, 0
	q, second := previewPartialInvoice(t, user, 75, -1)
	require.EqualValues(t, 245, q.Max)
	require.Equal(t, []partialLineResult{transfer.line(75)}, q.Lines)
	secondID := submitPartialInvoice(t, db, user, second)
	transfer.Pending, transfer.Remaining = 75, 170
	carry, _ := previewPartialInvoice(t, user, 171, 1, -1)
	require.EqualValues(t, 170+719, carry.Max)
	require.Equal(t, []partialLineResult{transfer.line(170), unused.line(1)}, carry.Lines)
	q, third := previewPartialInvoice(t, user, 45, -1)
	require.EqualValues(t, 170, q.Max)
	thirdID := submitPartialInvoice(t, db, user, third)
	transfer.Pending, transfer.Remaining = 120, 125
	checkPartialOrders(t, user, admin, transfer)
	review(secondID, decision{Status: "rejected", Reason: "更正后重提"})
	transfer.Pending, transfer.Remaining = 45, 200
	checkPartialOrders(t, user, admin, payment, deposit, transfer, unused, unselected)
	// Each invoice keeps its own allocation, but all read the same live totals.
	checkPartialHistory(t, user, admin, firstID, "issued", payment.line(719), deposit.line(301), transfer.line(100))
	checkPartialHistory(t, user, admin, secondID, "rejected", transfer.line(75))
	checkPartialHistory(t, user, admin, thirdID, "pending", transfer.line(45))

	// Omitted amounts consume the quoted remainder. A legacy form without
	// a preview must not silently switch from the original paid amount.
	var full partialQuoteResult
	call(t, user, "POST", "/invoices/preview", gin.H{"order_ids": []int64{-1}}, 200, &full)
	require.EqualValues(t, 200, full.Max)
	require.Equal(t, full.Max, full.Amount)
	require.Equal(t, []partialLineResult{transfer.line(200)}, full.Lines)
	require.Len(t, full.Headers, 1)
	rest := application{HeaderID: full.Headers[0].ID, OrderIDs: []int64{-1}}
	call(t, user, "POST", "/invoices", rest, 409, nil)
	rest.PreviewRevision, rest.RequestID = full.Headers[0].PreviewRevision, full.RequestID
	call(t, user, "POST", "/invoices", rest, 200, nil)
	transfer.Pending, transfer.Remaining = 245, 0
	checkPartialOrders(t, user, admin, transfer)
	review(thirdID, decision{Status: "issued", Number: "TEST-B"})
	var pending invoiceResult
	call(t, admin, "GET", "/admin/invoices?q=tr-1&status=pending", nil, 200, &pending)
	require.Len(t, pending.Items, 1)
	require.EqualValues(t, 200, pending.Items[0].Amount)
	review(pending.Items[0].ID, decision{Status: "issued", Number: "TEST-C"})
	transfer.Issued, transfer.Pending = 345, 0
	checkPartialOrders(t, user, admin, transfer, unused, unselected)
	checkPartialHistory(t, user, admin, thirdID, "issued", transfer.line(45))
	call(t, user, "POST", "/invoices/preview", gin.H{"order_ids": []int64{-1}}, 409, nil)
}

func TestPartialInvoiceConfirmationAndOwnership(t *testing.T) {
	db, user, admin := partialInvoiceFixture(t)
	setInitialInvoiceMinimum(t, admin, 100)
	other := routes(New(db), 2, domain.RoleUser)
	call(t, other, "POST", "/invoices/headers", header{Kind: "person", Name: "示例抬头"}, 200, nil)
	const preview = "/invoices/preview"
	_, valid := previewPartialInvoice(t, user, 100, 1)
	for _, amount := range []any{nil, 0, -1, 1.5, "100", int64(maxSafeInteger) + 1} {
		call(t, user, "POST", preview, gin.H{"order_ids": []int64{1}, "amount_cents": amount}, 400, nil)
		bad := gin.H{"header_id": valid.HeaderID, "order_ids": valid.OrderIDs, "amount_cents": amount,
			"request_id": valid.RequestID, "preview_revision": valid.PreviewRevision}
		call(t, user, "POST", "/invoices", bad, 400, nil)
	}
	missingRequest, missingRevision := valid, valid
	missingRequest.RequestID, missingRevision.PreviewRevision = "", ""
	call(t, user, "POST", "/invoices", missingRequest, 400, nil)
	call(t, user, "POST", "/invoices", missingRevision, 400, nil)
	changed := valid
	changed.AmountCents = 101
	call(t, user, "POST", "/invoices", changed, 409, nil)
	call(t, user, "POST", preview, gin.H{"order_ids": []int64{1}, "amount_cents": 720}, 400, nil)

	// Use the second buyer's own header so the check reaches order ownership.
	_, foreign := previewPartialInvoice(t, other, 100, 2)
	for _, ids := range [][]int64{{1}, {2, -1}, {2, -5}} {
		call(t, other, "POST", preview, gin.H{"order_ids": ids, "amount_cents": 100}, 409, nil)
		foreign.OrderIDs = ids
		call(t, other, "POST", "/invoices", foreign, 409, nil)
	}
	call(t, other, "POST", "/invoices", valid, 404, nil)

	_, stale := previewPartialInvoice(t, user, 100, 1)
	_, tooLarge := previewPartialInvoice(t, user, 620, 1)
	var count int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM sources_invoices").Scan(&count))
	require.Zero(t, count)
	id := submitPartialInvoice(t, db, user, valid)
	// The first stale quote still fits and has the same allocation. Only the
	// order's available amount has changed since this buyer confirmed it.
	call(t, user, "POST", "/invoices", stale, 409, nil)
	call(t, user, "POST", "/invoices", tooLarge, 409, nil)
	call(t, user, "POST", preview, gin.H{"order_ids": []int64{1}, "amount_cents": 620}, 400, nil)
	var history invoiceResult
	call(t, other, "GET", "/invoices?invoice_id="+strconv.FormatInt(id, 10), nil, 200, &history)
	require.Zero(t, history.Total)
	require.Empty(t, history.Items)
	checkPartialOrders(t, user, admin, partialOrderState{1, "PAY-1", 719, 0, 100, 619})
	require.NoError(t, db.QueryRow("SELECT count(*) FROM sources_invoices").Scan(&count))
	require.Equal(t, 1, count)
}

func TestPartialInvoiceFeeAndReservation(t *testing.T) {
	db, user, admin, _, _ := feeFixture(t)
	q, first := previewPartialInvoice(t, user, 150, 1)
	require.EqualValues(t, 719, q.Max)
	require.Len(t, q.Options, 2)
	terms := q.Options[1]
	require.EqualValues(t, 5, terms.FeeCents)
	require.EqualValues(t, 142, terms.NetCents)
	require.EqualValues(t, 8, terms.TaxCents)
	first.RuleID = terms.RuleID
	unconfirmed := request(user, "POST", "/invoices", first)
	require.Equal(t, 400, unconfirmed.Code)
	require.Contains(t, unconfirmed.Body.String(), "INVOICE_FEE_CONFIRMATION_REQUIRED")
	assertBalanceHistory(t, db, "1.00000001", 0, 0)
	first.ConfirmedFee = true
	firstID := submitPartialInvoice(t, db, user, first)
	assertBalanceHistory(t, db, "0.95000001", 1, 0)

	q, second := previewPartialInvoice(t, user, 100, 1)
	require.EqualValues(t, 569, q.Max)
	require.Len(t, q.Options, 2)
	require.EqualValues(t, 3, q.Options[1].FeeCents)
	second.RuleID, second.ConfirmedFee = q.Options[1].RuleID, true
	secondID := submitPartialInvoice(t, db, user, second)
	assertBalanceHistory(t, db, "0.92000001", 2, 0)

	// Refund protection belongs to the shared reservation, even when the
	// invoice that created it is rejected before its sibling.
	checkActiveReservations := func(want int) {
		t.Helper()
		var n int
		require.NoError(t, db.QueryRow(`SELECT count(*) FROM sources_invoice_orders
			WHERE order_id=1 AND released_at IS NULL`).Scan(&n))
		require.Equal(t, want, n)
	}
	checkActiveReservations(1)
	reject := decision{Status: "rejected", Reason: "重新申请"}
	path := "/admin/invoices/" + strconv.FormatInt(firstID, 10)
	call(t, admin, "PATCH", path, reject, 200, nil)
	call(t, admin, "PATCH", path, reject, 409, nil)
	checkActiveReservations(1)
	assertBalanceHistory(t, db, "0.97000001", 2, 1)
	payment := partialOrderState{1, "PAY-1", 719, 0, 100, 619}
	checkPartialHistory(t, user, admin, secondID, "pending", payment.line(100))
	call(t, admin, "PATCH", "/admin/invoices/"+strconv.FormatInt(secondID, 10), reject, 200, nil)
	checkActiveReservations(0)
	call(t, user, "POST", "/invoices", first, 409, nil)
	assertBalanceHistory(t, db, "1.00000001", 2, 2)
	checkPartialOrders(t, user, admin, partialOrderState{1, "PAY-1", 719, 0, 0, 719})

	// A new reservation must not count either rejected part. Their history
	// still reports today's order balance alongside the original allocations.
	q, fresh := previewPartialInvoice(t, user, 100, 1)
	require.Len(t, q.Options, 2)
	fresh.RuleID, fresh.ConfirmedFee = q.Options[1].RuleID, true
	freshID := submitPartialInvoice(t, db, user, fresh)
	issue := decision{Status: "issued", Number: "TEST-NEW", ConfirmedTerms: true}
	call(t, admin, "PATCH", "/admin/invoices/"+strconv.FormatInt(freshID, 10), issue, 200, nil)
	checkActiveReservations(1)
	assertBalanceHistory(t, db, "0.97000001", 3, 2)
	payment.Issued, payment.Pending = 100, 0
	checkPartialOrders(t, user, admin, payment)
	checkPartialHistory(t, user, admin, firstID, "rejected", payment.line(150))
	checkPartialHistory(t, user, admin, freshID, "issued", payment.line(100))
}

func TestPartialInvoiceConcurrentClaims(t *testing.T) {
	db, user, admin, _, _ := feeFixture(t)
	confirmed := func(amount int64) application {
		t.Helper()
		q, body := previewPartialInvoice(t, user, amount, 1)
		require.Len(t, q.Options, 2)
		body.RuleID, body.ConfirmedFee = q.Options[1].RuleID, true
		return body
	}
	// Both competitors must share an existing reservation. Uniqueness of
	// the parent row alone cannot stop a double allocation.
	submitPartialInvoice(t, db, user, confirmed(119))
	a, b := confirmed(400), confirmed(400)
	require.NotEqual(t, a.RequestID, b.RequestID)
	lock, err := db.Begin()
	require.NoError(t, err)
	defer func() { _ = lock.Rollback() }()
	_, err = lock.Exec("SELECT id FROM payment_orders WHERE id=1 FOR UPDATE")
	require.NoError(t, err)
	codes := make(chan int, 2)
	for _, body := range []application{a, b} {
		go func() { codes <- request(user, "POST", "/invoices", body).Code }()
	}
	require.Eventually(t, func() bool {
		var waiting int
		err := db.QueryRow("SELECT count(DISTINCT pid) FROM pg_locks WHERE NOT granted").Scan(&waiting)
		return err == nil && waiting == 2
	}, 2*time.Second, 10*time.Millisecond)
	require.NoError(t, lock.Commit())
	require.ElementsMatch(t, []int{200, 409}, []int{<-codes, <-codes})

	var parts, allocated int
	require.NoError(t, db.QueryRow(`SELECT count(*),sum(allocated_cents)
		FROM sources_invoice_order_parts WHERE order_id=1`).Scan(&parts, &allocated))
	require.Equal(t, 2, parts)
	require.Equal(t, 519, allocated)
	assertBalanceHistory(t, db, "0.84000001", 2, 0)
	checkPartialOrders(t, user, admin, partialOrderState{1, "PAY-1", 719, 0, 519, 200})
}

func TestPartialInvoiceAdminOrders(t *testing.T) {
	_, user, admin := partialInvoiceFixture(t)
	const path = "/admin/invoices/orders"
	call(t, user, "GET", path, nil, 403, nil)
	call(t, admin, "GET", path+"?eligible=invalid", nil, 400, nil)
	var ids []int64
	for page := 1; page <= 3; page++ {
		var orders partialOrderPage
		call(t, admin, "GET", path+"?q=buyer-b&eligible=true&page_size=1&page="+strconv.Itoa(page), nil, 200, &orders)
		require.Equal(t, 3, orders.Total)
		require.Len(t, orders.Items, 1)
		item := orders.Items[0]
		require.EqualValues(t, 2, item.UserID)
		require.Equal(t, "buyer-b", item.UserEmail)
		require.True(t, item.Eligible)
		require.Equal(t, item.Paid, item.Remaining)
		ids = append(ids, item.ID)
	}
	require.ElementsMatch(t, []int64{2, -2, -7}, ids)
	var blocked partialOrderPage
	call(t, admin, "GET", path+"?q=pay-3&eligible=false", nil, 200, &blocked)
	require.Equal(t, 1, blocked.Total)
	require.Len(t, blocked.Items, 1)
	require.False(t, blocked.Items[0].Eligible)
	require.Equal(t, partialOrderState{3, "PAY-3", 719, 0, 0, 0}, blocked.Items[0].partialOrderState)
	for _, filter := range []string{"?q=pay-3&eligible=true", "?q=buyer-b&eligible=false"} {
		var empty partialOrderPage
		call(t, admin, "GET", path+filter, nil, 200, &empty)
		require.Zero(t, empty.Total)
		require.Empty(t, empty.Items)
	}
}
