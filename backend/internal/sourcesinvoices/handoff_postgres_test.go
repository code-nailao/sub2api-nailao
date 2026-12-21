//go:build integration

package sourcesinvoices

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func waitForInvoiceWriters(t *testing.T, db *sql.DB, count int) {
	t.Helper()
	require.Eventually(t, func() bool {
		var waiting int
		err := db.QueryRow("SELECT count(DISTINCT pid) FROM pg_locks WHERE NOT granted").Scan(&waiting)
		return err == nil && waiting == count
	}, 2*time.Second, 10*time.Millisecond)
}

func TestConcurrentInvoiceHandoffAndRefund(t *testing.T) {
	db, user, admin, cache, _ := feeFixture(t)
	const path = "/admin/invoices/1"
	confirm := gin.H{"confirmed": true}
	call(t, admin, "POST", path+"/finance", confirm, 404, nil)
	_, body := paidApplication(t, user, 1)
	call(t, user, "POST", "/invoices", body, 200, nil)
	assertBalanceHistory(t, db, "0.78000001", 1, 0)
	var before string
	const snapshot = `SELECT (to_jsonb(i)-'finance_sent_at'-'finance_sent_by')::text
		FROM sources_invoices i WHERE id=1`
	require.NoError(t, db.QueryRow(snapshot).Scan(&before))

	// Force both requests to wait on the very same pre-handoff row.
	type result struct {
		actor int64
		reply *httptest.ResponseRecorder
	}
	race := func(method, url string, payload any) result {
		t.Helper()
		lock, err := db.Begin()
		require.NoError(t, err)
		defer func() { _ = lock.Rollback() }()
		_, err = lock.Exec("SELECT id FROM sources_invoices WHERE id=1 FOR UPDATE")
		require.NoError(t, err)
		done := make(chan result, 2)
		for _, actor := range []int64{3, 4} {
			router := routes(New(db).WithBalanceCaches(cache, cache), actor, domain.RoleAdmin)
			go func() { done <- result{actor, request(router, method, url, payload)} }()
		}
		waitForInvoiceWriters(t, db, 2)
		require.NoError(t, lock.Commit())
		first, second := <-done, <-done
		if first.reply.Code != http.StatusOK {
			first, second = second, first
		}
		require.Equal(t, http.StatusOK, first.reply.Code)
		require.Equal(t, http.StatusConflict, second.reply.Code)
		return first
	}
	winner := race("POST", path+"/finance", confirm)
	var response struct {
		Data struct {
			Status, Stage string
			SentAt        time.Time `json:"finance_sent_at"`
			SentBy        int64     `json:"finance_sent_by"`
		}
	}
	require.NoError(t, json.Unmarshal(winner.reply.Body.Bytes(), &response))
	require.Equal(t, "pending", response.Data.Status)
	require.Equal(t, "processing", response.Data.Stage)
	require.Equal(t, winner.actor, response.Data.SentBy)
	require.False(t, response.Data.SentAt.IsZero())
	call(t, admin, "POST", path+"/finance", confirm, 409, nil)
	for _, reject := range []gin.H{
		{"status": "rejected", "reason": "fixture"},
		{"status": "rejected", "reason": "fixture", "confirmed_not_issued": false},
		{"status": "rejected", "reason": "fixture", "confirmed_not_issued": nil, "confirmed_terms": true},
	} {
		res := request(admin, "PATCH", path, reject)
		require.Equal(t, http.StatusBadRequest, res.Code)
		require.Contains(t, res.Body.String(), "INVOICE_NOT_ISSUED_CONFIRMATION_REQUIRED")
		require.NotContains(t, res.Body.String(), "fixture")
	}
	var after string
	require.NoError(t, db.QueryRow(snapshot).Scan(&after))
	require.True(t, before == after, "handoff changed other invoice fields")
	call(t, user, "POST", "/invoices", body, 409, nil)
	checkPartialOrders(t, user, admin, partialOrderState{1, "PAY-1", 719, 0, 719, 0})
	assertBalanceHistory(t, db, "0.78000001", 1, 0)
	require.EqualValues(t, 1, cache.balance.Load())
	require.EqualValues(t, 1, cache.auth.Load())

	reject := decision{Status: "rejected", Reason: "fixture", ConfirmedNotIssued: true}
	reviewer := race("PATCH", path, reject)
	call(t, admin, "POST", path+"/finance", confirm, 409, nil)
	call(t, admin, "PATCH", path, reject, 409, nil)
	var intact bool
	require.NoError(t, db.QueryRow(`SELECT finance_sent_at=$1 AND finance_sent_by=$2
		AND reviewed_by=$3 AND reviewed_at>=finance_sent_at AND status='rejected'
		AND fee_debit_id IS NOT NULL AND fee_refund_id IS NOT NULL FROM sources_invoices WHERE id=1`,
		response.Data.SentAt, winner.actor, reviewer.actor).Scan(&intact))
	require.True(t, intact)
	checkPartialOrders(t, user, admin, partialOrderState{1, "PAY-1", 719, 0, 0, 719})
	assertBalanceHistory(t, db, "1.00000001", 1, 1)
	require.EqualValues(t, 2, cache.balance.Load())
	require.EqualValues(t, 2, cache.auth.Load())
}

func TestInvoiceReviewRechecksHandoffAfterLock(t *testing.T) {
	db, user, admin := partialInvoiceFixture(t)
	setInitialInvoiceMinimum(t, admin, 0)
	_, first := previewPartialInvoice(t, user, 100, 1)
	submitPartialInvoice(t, db, user, first)
	_, second := previewPartialInvoice(t, user, 200, 1)
	submitPartialInvoice(t, db, user, second)
	call(t, admin, "PATCH", "/admin/invoices/2", decision{Status: "issued", Number: "TEST-SIBLING"}, 200, nil)
	tx, err := db.Begin()
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	_, err = tx.Exec("UPDATE sources_invoices SET finance_sent_at=now(),finance_sent_by=3 WHERE id=1")
	require.NoError(t, err)
	const path = "/admin/invoices/1"
	reject := decision{Status: "rejected", Reason: "fixture"}
	done := make(chan int, 1)
	go func() { done <- request(admin, "PATCH", path, reject).Code }()
	waitForInvoiceWriters(t, db, 1)
	require.NoError(t, tx.Commit())
	require.Equal(t, 400, <-done)
	checkPartialOrders(t, user, admin, partialOrderState{1, "PAY-1", 719, 200, 100, 419})
	var guarded bool
	require.NoError(t, db.QueryRow("SELECT EXISTS(SELECT 1 FROM sources_invoice_split_reviews WHERE invoice_id=1)").Scan(&guarded))
	require.True(t, guarded)
	reject.ConfirmedNotIssued = true
	call(t, admin, "PATCH", path, reject, 200, nil)
	checkPartialOrders(t, user, admin, partialOrderState{1, "PAY-1", 719, 200, 0, 519})
}

func TestInvoiceRegistrationWaitingForHandoff(t *testing.T) {
	db, user, admin := partialInvoiceFixture(t)
	setInitialInvoiceMinimum(t, admin, 0)
	call(t, user, "POST", "/invoices", application{HeaderID: 1, OrderIDs: []int64{1}}, 200, nil)
	tx, err := db.Begin()
	require.NoError(t, err)
	defer func() { _ = tx.Rollback() }()
	_, err = tx.Exec("SELECT id FROM sources_invoices WHERE id=1 FOR UPDATE")
	require.NoError(t, err)
	// The review transaction starts before the handoff but can only
	// register the number once the handoff has committed.
	done := make(chan int, 1)
	issue := decision{Status: "issued", Number: "TEST-REGISTER"}
	go func() { done <- request(admin, "PATCH", "/admin/invoices/1", issue).Code }()
	waitForInvoiceWriters(t, db, 1)
	_, err = tx.Exec("UPDATE sources_invoices SET finance_sent_at=clock_timestamp(),finance_sent_by=4 WHERE id=1")
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
	require.Equal(t, 200, <-done)
	var ordered bool
	require.NoError(t, db.QueryRow(`SELECT status='issued' AND finance_sent_by=4 AND reviewed_by=3
		AND reviewed_at>=finance_sent_at FROM sources_invoices WHERE id=1`).Scan(&ordered))
	require.True(t, ordered)
	var page invoiceResult
	call(t, user, "GET", "/invoices?stage=awaiting_delivery", nil, 200, &page)
	require.Equal(t, 1, page.Total)
	store := &attachmentBucket{objects: map[string][]byte{}}
	uploader := routes(NewWithStorage(db, store), 3, domain.RoleAdmin)
	res := httptest.NewRecorder()
	uploader.ServeHTTP(res, deliveryRequest(t, issue.Number, "", map[string][]byte{"fixture.xml": []byte("<Invoice/>")}))
	require.Equal(t, http.StatusOK, res.Code)
	call(t, user, "GET", "/invoices?stage=delivered", nil, 200, &page)
	require.Equal(t, 1, page.Total)
}

func TestInvoiceStagePagesAndDelivery(t *testing.T) {
	db, user, admin, _, _ := feeFixture(t)
	other := routes(New(db), 2, domain.RoleUser)
	call(t, other, "POST", "/invoices/headers", header{Kind: "person", Name: "示例抬头"}, 200, nil)
	// All five stages share one order and one buyer. A different owner
	// uses the same header name, so a search alone cannot scope the result.
	for range 5 {
		q, a := previewPartialInvoice(t, user, 100, 1)
		a.RuleID, a.ConfirmedFee = q.Options[1].RuleID, true
		submitPartialInvoice(t, db, user, a)
	}
	q, a := previewPartialInvoice(t, other, 100, 2)
	a.RuleID = q.Options[0].RuleID
	submitPartialInvoice(t, db, other, a)
	confirm := gin.H{"confirmed": true}
	for _, id := range []string{"1", "3", "5"} {
		call(t, admin, "POST", "/admin/invoices/"+id+"/finance", confirm, 200, nil)
	}
	reject := decision{Status: "rejected", Reason: "fixture", ConfirmedNotIssued: true}
	call(t, admin, "PATCH", "/admin/invoices/5", reject, 200, nil)
	issue := decision{Status: "issued", Number: "TEST-NUMBER", ConfirmedTerms: true}
	call(t, admin, "PATCH", "/admin/invoices/2", issue, 200, nil)
	// Neither a draft nor the retained version of an old file counts.
	execSQL(t, db, `INSERT INTO sources_invoice_attachments
		(invoice_id,format,size_bytes,sha256,storage_prefix,object_id,uploaded_by,published_at,replaced_at)
		SELECT 2,'xml',1,decode(repeat('00',32),'hex'),'fixture',gen_random_uuid(),3,published,published
		FROM (VALUES (NULL::timestamptz),(now())) AS f(published)`)
	store := &attachmentBucket{objects: map[string][]byte{}}
	uploader := routes(NewWithStorage(db, store), 4, domain.RoleAdmin)
	upload := func(revision string, confirmed bool, code int) {
		t.Helper()
		res := httptest.NewRecorder()
		files := map[string][]byte{"fixture.xml": []byte("<Invoice/>")}
		uploader.ServeHTTP(res, deliveryRequest(t, "TEST-UPLOAD", revision, files, confirmed))
		require.Equal(t, code, res.Code)
	}
	upload("", false, 400)
	upload("", true, 200)
	var ordered bool
	require.NoError(t, db.QueryRow(`SELECT i.finance_sent_at<=i.reviewed_at AND i.reviewed_at<=f.published_at
		FROM sources_invoices i JOIN sources_invoice_attachments f ON f.invoice_id=i.id
		WHERE i.id=1 AND f.published_at IS NOT NULL AND f.replaced_at IS NULL`).Scan(&ordered))
	require.True(t, ordered)
	for _, id := range []string{"1", "2", "5"} {
		path := "/admin/invoices/" + id
		call(t, admin, "POST", path+"/finance", confirm, 409, nil)
		call(t, admin, "PATCH", path, reject, 409, nil)
	}
	assertBalanceHistory(t, db, "0.88000001", 5, 1)

	type record struct {
		ID            int
		Status, Stage string
		SentAt        json.RawMessage `json:"finance_sent_at"`
		SentBy        json.RawMessage `json:"finance_sent_by"`
		ReviewedAt    json.RawMessage `json:"reviewed_at"`
		Terms         json.RawMessage
		Attachments   []struct{ ID int64 }
	}
	want := map[int]struct {
		status, stage string
		handedOff     bool
	}{
		1: {"issued", "delivered", true},
		2: {"issued", "awaiting_delivery", false},
		3: {"pending", "processing", true},
		4: {"pending", "unprocessed", false},
		5: {"rejected", "rejected", true},
		6: {"pending", "unprocessed", false},
	}
	checkTime := func(field json.RawMessage, present bool) {
		t.Helper()
		if !present {
			require.Equal(t, "null", string(field))
			return
		}
		var at time.Time
		require.NoError(t, json.Unmarshal(field, &at))
		require.False(t, at.IsZero())
	}
	check := func(router http.Handler, query string, total int, ids ...int) []record {
		t.Helper()
		path := "/invoices?"
		if router == admin {
			path = "/admin" + path
		}
		var page struct {
			Total int
			Items []record
		}
		var raw json.RawMessage
		call(t, router, "GET", path+query, nil, 200, &raw)
		require.NoError(t, json.Unmarshal(raw, &page))
		require.Equal(t, total, page.Total, query)
		require.NotNil(t, page.Items)
		require.Len(t, page.Items, len(ids), query)
		if router != admin {
			for _, key := range []string{"seller", "finance_sent_by", "reviewed_by", "uploaded_by", "rule_id"} {
				require.NotContains(t, string(raw), `"`+key+`"`)
			}
		}
		for n, id := range ids {
			item := page.Items[n]
			require.Equal(t, id, item.ID, query)
			require.Equal(t, want[id].status, item.Status)
			require.Equal(t, want[id].stage, item.Stage)
			checkTime(item.SentAt, want[id].handedOff)
			checkTime(item.ReviewedAt, item.Status != "pending")
			if router == admin {
				require.Contains(t, string(item.Terms), `"seller"`)
				if want[id].handedOff {
					require.Equal(t, "3", string(item.SentBy))
				} else {
					require.Equal(t, "null", string(item.SentBy))
				}
			}
			require.NotNil(t, item.Attachments)
			if id == 1 {
				require.Len(t, item.Attachments, 1)
			} else {
				require.Empty(t, item.Attachments)
			}
		}
		return page.Items
	}
	check(admin, "q=示例抬头&stage=unprocessed", 2, 6, 4)
	check(user, "q=示例抬头&stage=unprocessed", 1, 4)
	check(other, "stage=open", 1, 6)
	check(other, "invoice_id=3&stage=processing", 0)
	check(user, "invoice_id=6&stage=open", 0)
	for _, router := range []http.Handler{user, admin} {
		check(router, "q=PaY-1", 5, 5, 4, 3, 2, 1)
		check(router, "q=pay-1&stage=open", 3, 4, 3, 2)
		check(router, "q=pay-1&stage=open&page_size=1&page=2", 3, 3)
		check(router, "q=pay-1&stage=open&page_size=1&page=4", 3)
		check(router, "q=pay-1&status=pending&stage=", 2, 4, 3)
		check(router, "status=issued", 2, 2, 1)
		check(router, "status=rejected", 1, 5)
		check(router, "stage=processing&status=", 1, 3)
		check(router, "stage=awaiting_delivery&q=test-number", 1, 2)
		check(router, "stage=delivered", 1, 1)
		check(router, "stage=rejected", 1, 5)
		check(router, "invoice_id=3&stage=open", 1, 3)
		check(router, "invoice_id=1&stage=open", 0)
		check(router, "invoice_id=2&status=pending", 0)
	}
	old := check(user, "invoice_id=1", 1, 1)[0]
	rev := strconv.FormatInt(old.Attachments[0].ID, 10)
	upload(rev, false, 200)
	upload(rev, false, 409)
	current := check(user, "invoice_id=1&stage=delivered", 1, 1)[0]
	require.NotEqual(t, old.Attachments, current.Attachments)
	require.Equal(t, old.SentAt, current.SentAt)
	require.Equal(t, old.ReviewedAt, current.ReviewedAt)
	require.NoError(t, db.QueryRow(`SELECT old.published_at<=old.replaced_at AND old.replaced_at<=cur.published_at
		FROM sources_invoice_attachments old JOIN sources_invoice_attachments cur ON cur.invoice_id=old.invoice_id
		WHERE old.id=$1 AND cur.id=$2`, old.Attachments[0].ID, current.Attachments[0].ID).Scan(&ordered))
	require.True(t, ordered)
	check(admin, "stage=delivered", 1, 1)
	assertBalanceHistory(t, db, "0.88000001", 5, 1)
}
