//go:build integration

package sourcesinvoices

import (
	"context"
	"database/sql"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/stretchr/testify/require"
)

type cacheCalls struct{ auth, balance atomic.Int32 }

func (c *cacheCalls) InvalidateAuthCacheByUserID(context.Context, int64) { c.auth.Add(1) }
func (c *cacheCalls) InvalidateUserBalance(context.Context, int64) error {
	c.balance.Add(1)
	return nil
}

func feeFixture(t *testing.T) (*sql.DB, http.Handler, http.Handler, *cacheCalls, invoicePolicy) {
	t.Helper()
	db := postgres(t)
	seed(t, db)
	execSQL(t, db, `UPDATE users SET balance=1.00000001,total_recharged=3,frozen_balance=2 WHERE id=1;
 INSERT INTO api_keys(user_id,key,name) VALUES(1,gen_random_uuid()::text,'fixture')`)
	cache := &cacheCalls{}
	h := New(db).WithBalanceCaches(cache, cache)
	mine, admin := routes(h, 1, domain.RoleUser), routes(h, 3, domain.RoleAdmin)
	var buyer header
	call(t, mine, "POST", "/invoices/headers", header{Kind: "company", Name: "示例抬头", Tax: "123456789012345", Email: "buyer@example.invalid"}, 200, &buyer)
	policy := invoicePolicy{Revision: "initial", MinimumAmountCents: 100, Rules: []invoiceRule{
		{ID: "plain", Category: "normal", Seller: "default", Item: "服务", Enabled: true},
		{ID: "private_ref", Category: "special", Seller: "tech", Item: "服务", TaxBPS: new(600), FeeBPS: 300, Enabled: true}}}
	call(t, admin, "PUT", policyPath, policy, 200, &policy)
	return db, mine, admin, cache, policy
}

func paidApplication(t *testing.T, r http.Handler, ids ...int64) (invoiceQuote, application) {
	t.Helper()
	var q invoiceQuote
	call(t, r, "POST", "/invoices/preview", map[string]any{"order_ids": ids}, 200, &q)
	require.Len(t, q.Headers, 1)
	require.Len(t, q.Options, 2)
	return q, application{HeaderID: q.Headers[0].ID, OrderIDs: ids, RequestID: q.RequestID, PreviewRevision: q.Headers[0].PreviewRevision, RuleID: q.Options[1].RuleID, ConfirmedFee: true}
}

func assertBalanceHistory(t *testing.T, db *sql.DB, balance string, debits, refunds int) {
	t.Helper()
	var current string
	var deductions, returns, cached int
	require.NoError(t, db.QueryRow(`SELECT balance::text FROM users WHERE id=1 AND total_recharged=3 AND frozen_balance=2`).Scan(&current))
	require.Equal(t, balance, current)
	require.NoError(t, db.QueryRow(`SELECT count(*) FILTER (WHERE type='invoice_fee' AND value<0),
 count(*) FILTER (WHERE type='invoice_refund' AND value>0) FROM redeem_codes WHERE status='used' AND used_by=1`).Scan(&deductions, &returns))
	require.Equal(t, debits, deductions)
	require.Equal(t, refunds, returns)
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM auth_cache_invalidation_outbox`).Scan(&cached))
	require.Equal(t, debits+refunds, cached)
}

func TestInvoiceBalanceLifecycle(t *testing.T) {
	db, user, admin, cache, policy := feeFixture(t)
	q, a := paidApplication(t, user, 1, -3, -5, 1)
	require.Equal(t, int64(100), q.AvailableCents)
	require.Equal(t, int64(1520), q.AmountCents)
	require.Equal(t, int64(86), q.Options[1].TaxCents)
	require.Equal(t, int64(46), q.Options[1].FeeCents)
	require.NotContains(t, q.Options[1].RuleID, "private_ref")
	require.Zero(t, q.Options[0].FeeCents)
	a.ConfirmedFee = false
	call(t, user, "POST", "/invoices", a, 400, nil)
	a.ConfirmedFee = true
	a.Email = "bad"
	call(t, user, "POST", "/invoices", a, 400, nil)
	a.Email = ""
	assertBalanceHistory(t, db, "1.00000001", 0, 0)
	call(t, user, "POST", "/invoices", a, 200, nil)
	call(t, user, "POST", "/invoices", a, 409, nil)
	assertBalanceHistory(t, db, "0.54000001", 1, 0)
	var id int64
	require.NoError(t, db.QueryRow(`SELECT id FROM sources_invoices WHERE amount_cents=1520 AND fee_cents=46 AND terms->>'fee_bps'='300'
  AND email='' AND fee_debit_id IS NOT NULL AND fee_refund_id IS NULL`).Scan(&id))
	url := "/admin/invoices/" + strconv.FormatInt(id, 10)
	// Even if the rate changes, reject must refund the full original debit once.
	policy.Rules[1].FeeBPS = 999
	call(t, admin, "PUT", policyPath, policy, 200, nil)
	execSQL(t, db, "UPDATE users SET balance=-2.00000001 WHERE id=1")
	reject := decision{Status: "rejected", Reason: "资料更正"}
	call(t, admin, "PATCH", url, reject, 200, nil)
	call(t, admin, "PATCH", url, reject, 409, nil)
	assertBalanceHistory(t, db, "-1.54000001", 1, 1)
	var history struct {
		Items []struct {
			Terms struct {
				Refunded bool `json:"fee_refunded"`
			}
		}
	}
	call(t, user, "GET", "/invoices", nil, 200, &history)
	require.Len(t, history.Items, 1)
	require.True(t, history.Items[0].Terms.Refunded)
	// A legacy reviewer can reject a request without recording a fee return.
	execSQL(t, db, "UPDATE sources_invoices SET fee_refund_id=NULL WHERE status='rejected'")
	call(t, user, "GET", "/invoices", nil, 200, &history)
	require.False(t, history.Items[0].Terms.Refunded)
	require.Equal(t, int32(2), cache.balance.Load())
	require.Equal(t, int32(2), cache.auth.Load())
	var released int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM sources_invoice_orders WHERE released_at IS NOT NULL").Scan(&released))
	require.Equal(t, 3, released)
	call(t, user, "POST", "/invoices", a, 409, nil)
}

func TestInvoiceFeeRollbackAndReplay(t *testing.T) {
	db, user, admin, _, _ := feeFixture(t)
	_, a := paidApplication(t, user, 1)
	execSQL(t, db, "UPDATE users SET balance=0.21999999 WHERE id=1")
	call(t, user, "POST", "/invoices", a, 409, nil)
	assertBalanceHistory(t, db, "0.21999999", 0, 0)
	var n int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM sources_invoices").Scan(&n))
	require.Zero(t, n)
	execSQL(t, db, `UPDATE users SET balance=2 WHERE id=1;
  CREATE FUNCTION fail_event() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN RAISE EXCEPTION 'test';END;$$;
  CREATE TRIGGER fail_event BEFORE INSERT ON redeem_codes FOR EACH ROW EXECUTE FUNCTION fail_event()`)
	call(t, user, "POST", "/invoices", a, 500, nil)
	assertBalanceHistory(t, db, "2.00000000", 0, 0)
	execSQL(t, db, "DROP TRIGGER fail_event ON redeem_codes")
	call(t, user, "POST", "/invoices", a, 200, nil)
	assertBalanceHistory(t, db, "1.78000000", 1, 0)
	var id int64
	require.NoError(t, db.QueryRow("SELECT id FROM sources_invoices").Scan(&id))
	url := "/admin/invoices/" + strconv.FormatInt(id, 10)
	reject := decision{Status: "rejected", Reason: "更正后重提"}
	execSQL(t, db, "CREATE TRIGGER fail_event BEFORE INSERT ON redeem_codes FOR EACH ROW EXECUTE FUNCTION fail_event()")
	call(t, admin, "PATCH", url, reject, 500, nil)
	require.NoError(t, db.QueryRow("SELECT count(*) FROM sources_invoice_orders WHERE released_at IS NULL").Scan(&n))
	require.Equal(t, 1, n)
	assertBalanceHistory(t, db, "1.78000000", 1, 0)
	execSQL(t, db, "DROP TRIGGER fail_event ON redeem_codes")
	call(t, admin, "PATCH", url, reject, 200, nil)
	// A late duplicate cannot be treated as a fresh application after release.
	call(t, user, "POST", "/invoices", a, 409, nil)
	assertBalanceHistory(t, db, "2.00000000", 1, 1)
	_, fresh := paidApplication(t, user, 1)
	call(t, user, "POST", "/invoices", fresh, 200, nil)
	require.NoError(t, db.QueryRow("SELECT id FROM sources_invoices WHERE status='pending'").Scan(&id))
	issue := decision{Status: "issued", Number: "DEMO", ConfirmedTerms: true}
	call(t, admin, "PATCH", "/admin/invoices/"+strconv.FormatInt(id, 10), issue, 200, nil)
	assertBalanceHistory(t, db, "1.78000000", 2, 1)
}

func TestConcurrentInvoiceFee(t *testing.T) {
	db, user, admin, _, _ := feeFixture(t)
	_, a := paidApplication(t, user, 1)
	_, b := paidApplication(t, user, 14)
	execSQL(t, db, "UPDATE users SET balance=0.22 WHERE id=1")
	concurrent := func(attempt func(int) int) {
		t.Helper()
		var wg sync.WaitGroup
		codes := make(chan int, 8)
		for i := range cap(codes) {
			wg.Add(1)
			go func() { defer wg.Done(); codes <- attempt(i) }()
		}
		wg.Wait()
		close(codes)
		counts := map[int]int{}
		for code := range codes {
			counts[code]++
		}
		require.Equal(t, map[int]int{200: 1, 409: 7}, counts)
	}
	concurrent(func(i int) int {
		if i%2 == 0 {
			return request(user, "POST", "/invoices", a).Code
		}
		return request(user, "POST", "/invoices", b).Code
	})
	assertBalanceHistory(t, db, "0.00000000", 1, 0)
	var id int64
	require.NoError(t, db.QueryRow("SELECT id FROM sources_invoices").Scan(&id))
	concurrent(func(int) int {
		return request(admin, "PATCH", "/admin/invoices/"+strconv.FormatInt(id, 10), decision{Status: "rejected", Reason: "退回"}).Code
	})
	assertBalanceHistory(t, db, "0.22000000", 1, 1)
}
