//go:build integration

package sourcesinvoices

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/stretchr/testify/require"
)

func requireBelowMinimum(t *testing.T, res *httptest.ResponseRecorder) {
	t.Helper()
	require.Equal(t, http.StatusBadRequest, res.Code)
	require.Contains(t, res.Body.String(), `"reason":"INVOICE_BELOW_MINIMUM"`)
	require.NotContains(t, res.Body.String(), "private_ref")
	require.NotContains(t, res.Body.String(), "seller")
}

func requireNoInvoiceClaims(t *testing.T, db *sql.DB) {
	t.Helper()
	var empty bool
	require.NoError(t, db.QueryRow(`SELECT NOT EXISTS (SELECT FROM sources_invoices)
		AND NOT EXISTS (SELECT FROM sources_invoice_orders)
		AND NOT EXISTS (SELECT FROM sources_invoice_order_parts)
		AND NOT EXISTS (SELECT FROM sources_invoice_split_reviews)`).Scan(&empty))
	require.True(t, empty)
}

func TestInvoiceMinimumUnconfiguredAndMerged(t *testing.T) {
	db, user, admin := partialInvoiceFixture(t)
	execSQL(t, db, `UPDATE payment_orders SET pay_amount=99.99,created_at='epoch' WHERE id=1;
		UPDATE payment_orders SET pay_amount=0.02 WHERE id=14`)
	ids := []int64{1, 1}
	var q invoiceQuote
	call(t, user, "POST", "/invoices/preview", map[string]any{"order_ids": ids}, 200, &q)
	require.EqualValues(t, 10_000, q.MinimumAmountCents)
	require.True(t, q.BelowMinimum)
	require.EqualValues(t, 9_999, q.AmountCents)
	require.Equal(t, q.AmountCents, q.MaxAmountCents)
	require.Len(t, q.Lines, 1)
	require.Empty(t, q.Options)
	require.Len(t, q.Headers, 1)
	a := application{HeaderID: q.Headers[0].ID, OrderIDs: ids}
	requireBelowMinimum(t, request(user, "POST", "/invoices", a))
	a.RequestID, a.PreviewRevision = q.RequestID, q.Headers[0].PreviewRevision
	requireBelowMinimum(t, request(user, "POST", "/invoices", a))

	// Neither the larger available amount nor a second copy of an order
	// should make a smaller requested amount qualify.
	partial, below := previewPartialInvoice(t, user, 9_999, 14, 1, 1)
	require.EqualValues(t, 10_001, partial.Max)
	require.Equal(t, new(true), partial.BelowMinimum)
	requireBelowMinimum(t, request(user, "POST", "/invoices", below))
	requireNoInvoiceClaims(t, db)
	above, _ := previewPartialInvoice(t, user, 10_001, 14, 1)
	require.Equal(t, new(false), above.BelowMinimum)
	partial, exact := previewPartialInvoice(t, user, 10_000, 14, 1)
	require.Equal(t, new(int64(10_000)), partial.Minimum)
	require.Equal(t, new(false), partial.BelowMinimum)
	submitPartialInvoice(t, db, user, exact)
	checkPartialOrders(t, user, admin,
		partialOrderState{1, "PAY-1", 9_999, 0, 9_999, 0},
		partialOrderState{14, "PAY-14", 2, 0, 1, 1})
}

func TestInvoiceMinimumLegacyPolicyAndDisabled(t *testing.T) {
	db, user, admin := partialInvoiceFixture(t)
	_, err := db.Exec(`INSERT INTO settings(key,value) VALUES ($1,$2)`,
		invoicePolicyKey, `{"revision":"legacy","processing_days":1,"rules":[]}`)
	require.NoError(t, err)
	q, a := previewPartialInvoice(t, user, 1, 1)
	require.Equal(t, new(int64(10_000)), q.Minimum)
	require.Equal(t, new(true), q.BelowMinimum)
	requireBelowMinimum(t, request(user, "POST", "/invoices", a))
	a = application{HeaderID: a.HeaderID, OrderIDs: a.OrderIDs}
	requireBelowMinimum(t, request(user, "POST", "/invoices", a))
	requireNoInvoiceClaims(t, db)
	p := invoicePolicy{Revision: "legacy", MinimumAmountCents: 0, Rules: []invoiceRule{}}
	call(t, admin, "PUT", policyPath, p, 200, nil)
	call(t, user, "POST", "/invoices", a, 200, nil)
	q, small := previewPartialInvoice(t, user, 1, 14)
	require.Equal(t, new(int64(0)), q.Minimum)
	require.Equal(t, new(false), q.BelowMinimum)
	submitPartialInvoice(t, db, user, small)
}

func TestInvoiceMinimumFeeAndReplay(t *testing.T) {
	db, user, admin, cache, policy := feeFixture(t)
	q, below := previewPartialInvoice(t, user, 99, 1)
	require.Equal(t, new(int64(100)), q.Minimum)
	require.Equal(t, new(true), q.BelowMinimum)
	require.Len(t, q.Options, 2)
	require.EqualValues(t, 3, q.Options[1].FeeCents)
	require.EqualValues(t, 99, q.Options[1].NetCents+q.Options[1].TaxCents)
	require.Empty(t, q.Options[1].Seller)
	require.NotContains(t, q.Options[1].RuleID, "private_ref")
	below.RuleID, below.ConfirmedFee = q.Options[1].RuleID, true
	requireBelowMinimum(t, request(user, "POST", "/invoices", below))
	requireNoInvoiceClaims(t, db)
	assertBalanceHistory(t, db, "1.00000001", 0, 0)
	require.Zero(t, cache.auth.Load())
	require.Zero(t, cache.balance.Load())

	q, exact := previewPartialInvoice(t, user, 100, 1)
	require.Equal(t, new(false), q.BelowMinimum)
	exact.RuleID, exact.ConfirmedFee = q.Options[1].RuleID, true
	id := submitPartialInvoice(t, db, user, exact)
	policy.MinimumAmountCents = 720
	call(t, admin, "PUT", policyPath, policy, 200, nil)
	direct := application{HeaderID: exact.HeaderID, OrderIDs: []int64{14}}
	requireBelowMinimum(t, request(user, "POST", "/invoices", direct))
	replay := func() {
		t.Helper()
		res := request(user, "POST", "/invoices", exact)
		require.Equal(t, http.StatusConflict, res.Code)
		require.Contains(t, res.Body.String(), "INVOICE_ALREADY_SUBMITTED")
	}
	replay()
	assertBalanceHistory(t, db, "0.97000001", 1, 0)
	path := "/admin/invoices/" + strconv.FormatInt(id, 10)
	reject := decision{Status: "rejected", Reason: "重新申请"}
	call(t, admin, "PATCH", path, reject, 200, nil)
	call(t, admin, "PATCH", path, reject, 409, nil)
	replay()
	q, fresh := previewPartialInvoice(t, user, 100, 1)
	fresh.RuleID, fresh.ConfirmedFee = q.Options[1].RuleID, true
	requireBelowMinimum(t, request(user, "POST", "/invoices", fresh))
	assertBalanceHistory(t, db, "1.00000001", 1, 1)
	checkPartialOrders(t, user, admin, partialOrderState{1, "PAY-1", 719, 0, 0, 719})

	// A request ID from another account must not reveal a submission.
	other := routes(New(db), 2, domain.RoleUser)
	call(t, other, "POST", "/invoices/headers", header{Kind: "person", Name: "示例抬头"}, 200, nil)
	_, foreign := previewPartialInvoice(t, other, 100, 2)
	foreign.RequestID = exact.RequestID
	requireBelowMinimum(t, request(other, "POST", "/invoices", foreign))
}

func TestInvoiceMinimumConcurrentChange(t *testing.T) {
	db, user, admin, _, policy := feeFixture(t)
	q, a := previewPartialInvoice(t, user, 150, 1)
	a.RuleID, a.ConfirmedFee = q.Options[1].RuleID, true
	_, stillFits := previewPartialInvoice(t, user, 151, 1)
	stillFits.RuleID, stillFits.ConfirmedFee = a.RuleID, true
	// Queue a policy change before submission, then let both proceed.
	lock, err := db.Begin()
	require.NoError(t, err)
	defer func() { _ = lock.Rollback() }()
	_, err = readInvoicePolicy(t.Context(), lock, true)
	require.NoError(t, err)
	policy.MinimumAmountCents = 151
	saved, submitted := make(chan *httptest.ResponseRecorder, 1), make(chan *httptest.ResponseRecorder, 1)
	go func() { saved <- request(admin, "PUT", policyPath, policy) }()
	waitForInvoicePolicyLocks(t, db, 1)
	go func() { submitted <- request(user, "POST", "/invoices", a) }()
	waitForInvoicePolicyLocks(t, db, 2)
	require.NoError(t, lock.Commit())
	require.Equal(t, http.StatusOK, (<-saved).Code)
	requireBelowMinimum(t, <-submitted)
	stale := request(user, "POST", "/invoices", stillFits)
	require.Equal(t, http.StatusConflict, stale.Code)
	require.Contains(t, stale.Body.String(), "INVOICE_PREVIEW_CHANGED")
	requireNoInvoiceClaims(t, db)
	assertBalanceHistory(t, db, "1.00000001", 0, 0)
}
