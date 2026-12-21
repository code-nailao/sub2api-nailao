//go:build integration

package sourcesinvoices

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type reworkFile struct {
	ID        int64
	Format    string
	Size      int
	CreatedAt time.Time `json:"created_at"`
}

type reworkRecord struct {
	Status, Stage, Number, Reason string
	Round                         reworkID `json:"rework_id"`
	Reworking                     bool
	ReviewedAt                    *time.Time `json:"reviewed_at"`
	SentAt                        *time.Time `json:"finance_sent_at"`
	SentBy                        *int64     `json:"finance_sent_by"`
	Attachments                   []reworkFile
	Pictures                      []reworkFile
	Reworks                       []struct {
		ID          reworkID
		Reason      string
		CreatedBy   int64     `json:"created_by"`
		CreatedAt   time.Time `json:"created_at"`
		Number      string    `json:"previous_number"`
		ReviewedAt  time.Time `json:"previous_reviewed_at"`
		Attachments []reworkFile
		Pictures    []reworkFile
	}
}

// The revision is computed from the visible response, not by querying the DB.
func (r reworkRecord) revision() string { return fileRevision(r.Attachments) }

func fileRevision(files []reworkFile) string {
	ids := make([]int64, len(files))
	for i, f := range files {
		ids[i] = f.ID
	}
	slices.Sort(ids)
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.FormatInt(id, 10)
	}
	return strings.Join(parts, ",")
}

func (r reworkRecord) reopenBody(reason string) gin.H {
	body := gin.H{"reason": reason, "revision": r.revision()}
	if r.Round != 0 {
		body["rework_id"] = r.Round
	}
	if len(r.Pictures) > 0 {
		body["picture_revision"] = fileRevision(r.Pictures)
	}
	return body
}

func readReworkRecord(t *testing.T, r http.Handler, path string) reworkRecord {
	t.Helper()
	var raw json.RawMessage
	call(t, r, "GET", path, nil, 200, &raw)
	var page struct {
		Total int
		Items []reworkRecord
	}
	require.NoError(t, json.Unmarshal(raw, &page))
	require.Equal(t, 1, page.Total, path)
	require.Len(t, page.Items, 1)
	for _, key := range []string{"storage_prefix", "object_id", "sha256", "uploaded_by", "archived_rework_id"} {
		require.NotContains(t, string(raw), `"`+key+`"`)
	}
	if !strings.HasPrefix(path, "/admin/") {
		for _, key := range []string{"requester", "user_id", "seller", "rework_id", "reworks", "created_by",
			"previous_number", "reviewed_by", "finance_sent_by", "internal-marker"} {
			require.NotContains(t, string(raw), key)
		}
	}
	return page.Items[0]
}

func sendDelivery(t *testing.T, r http.Handler, req *http.Request, code int) {
	t.Helper()
	res := httptest.NewRecorder()
	r.ServeHTTP(res, req)
	require.Equal(t, code, res.Code)
	if code == 200 {
		var reply struct{ Data reworkRecord }
		require.NoError(t, json.Unmarshal(res.Body.Bytes(), &reply))
		require.Equal(t, "issued", reply.Data.Status)
		require.Equal(t, "delivered", reply.Data.Stage)
		require.False(t, reply.Data.Reworking)
	}
}

func TestInvoiceReworkLifecycle(t *testing.T) {
	db, user, admin, cache, _ := feeFixture(t)
	q, a := previewPartialInvoice(t, user, 200, 1)
	a.RuleID, a.ConfirmedFee = q.Options[1].RuleID, true
	submitPartialInvoice(t, db, user, a)
	q, sibling := previewPartialInvoice(t, user, 100, 1)
	sibling.RuleID = q.Options[0].RuleID
	submitPartialInvoice(t, db, user, sibling)
	store := &attachmentBucket{objects: map[string][]byte{}}
	h := NewWithStorage(db, store).WithBalanceCaches(cache, cache)
	user = routes(h, 1, domain.RoleUser)
	other := routes(h, 2, domain.RoleUser)
	reviewer := routes(h, 4, domain.RoleAdmin)
	const path = "/admin/invoices/1"
	const detail = "/invoices?invoice_id=1"
	const original = "FIXTURE-ORIGINAL"
	const reason = "internal-marker"
	invalid := gin.H{"reason": reason, "revision": "1"}
	call(t, admin, "POST", "/admin/invoices/999/reopen", invalid, 404, nil)
	call(t, admin, "POST", path+"/reopen", invalid, 409, nil)
	call(t, admin, "POST", path+"/finance", gin.H{"confirmed": true}, 200, nil)
	call(t, admin, "POST", path+"/reopen", invalid, 409, nil)
	issue := decision{Status: "issued", Number: original, ConfirmedTerms: true}
	call(t, reviewer, "PATCH", path, issue, 200, nil)
	call(t, admin, "POST", path+"/reopen", invalid, 409, nil)

	// Replace one file normally before withdrawing the complete delivery.
	// Only the three files that were current at reopen belong to history.
	sendDelivery(t, reviewer, deliveryRequest(t, original, "", map[string][]byte{"a.xml": []byte("<Invoice/>")}), 200)
	old := readReworkRecord(t, admin, "/admin"+detail)
	files := map[string][]byte{
		"test.xml": []byte("<Invoice>original</Invoice>"),
		"test.pdf": invoiceTestPDF(false, false),
		"test.ofd": invoiceTestOFD(t,
			ofdTestEntry{name: "OFD.xml", body: "<OFD><DocBody><DocRoot>Document.xml</DocRoot></DocBody></OFD>"},
			ofdTestEntry{name: "Document.xml", body: "<Document/>"}),
	}
	sendDelivery(t, reviewer, deliveryRequest(t, original, old.revision(), files), 200)
	first := readReworkRecord(t, admin, "/admin"+detail)
	require.Equal(t, "delivered", first.Stage)
	require.Len(t, first.Attachments, 3)
	require.NotNil(t, first.ReviewedAt)
	require.NotNil(t, first.SentAt)
	require.Empty(t, first.Reworks)
	require.Zero(t, first.Round)
	require.False(t, first.Reworking)
	require.Equal(t, first.Attachments, readReworkRecord(t, user, detail).Attachments)
	for _, f := range first.Attachments {
		res := request(user, "GET", fmt.Sprintf("/invoices/1/attachments/%d", f.ID), nil)
		require.Equal(t, 200, res.Code)
		require.Equal(t, files["test."+f.Format], res.Body.Bytes())
	}

	// This is a paid, shared reservation. Neither the balance receipt, the
	// sibling's pending claim nor the payment refund guard may move.
	checkAccounting := func() {
		t.Helper()
		assertBalanceHistory(t, db, "0.94000001", 1, 0)
		require.EqualValues(t, 1, cache.balance.Load())
		require.EqualValues(t, 1, cache.auth.Load())
		want := partialOrderState{1, "PAY-1", 719, 200, 100, 419}
		checkPartialOrders(t, user, admin, want)
		checkPartialHistory(t, user, admin, 1, "issued", want.line(200))
		var held bool
		require.NoError(t, db.QueryRow(`SELECT i.fee_debit_id IS NOT NULL AND i.fee_refund_id IS NULL
			AND i.fee_cents=6 AND o.released_at IS NULL AND i.request_id=$1
			FROM sources_invoices i JOIN sources_invoice_orders o ON i.id=o.invoice_id WHERE i.id=1`, a.RequestID).Scan(&held))
		require.True(t, held)
	}
	checkAccounting()
	call(t, admin, "POST", path+"/reopen", old.reopenBody(reason), 409, nil)
	body := first.reopenBody("  " + reason + "  ")
	for _, r := range []http.Handler{user, other} {
		call(t, r, "POST", path+"/reopen", body, 403, nil)
	}
	var opened reworkRecord
	call(t, admin, "POST", path+"/reopen", body, 200, &opened)
	require.Equal(t, "issued", opened.Status)
	require.Equal(t, "unprocessed", opened.Stage)
	require.True(t, opened.Reworking)
	require.Positive(t, opened.Round)
	round := strconv.FormatInt(int64(opened.Round), 10)
	call(t, admin, "POST", path+"/reopen", body, 409, nil)
	call(t, admin, "POST", path+"/reopen", gin.H{"reason": reason, "revision": first.revision(), "rework_id": opened.Round}, 409, nil)
	call(t, user, "POST", "/invoices", a, 409, nil)
	var empty invoiceResult
	for _, query := range []string{"&status=pending", "&stage=delivered", "&q=" + original, "&q=" + reason} {
		call(t, user, "GET", detail+query, nil, 200, &empty)
		require.Zero(t, empty.Total)
	}
	call(t, other, "GET", detail, nil, 200, &empty)
	require.Zero(t, empty.Total)
	listed := readReworkRecord(t, admin, "/admin"+detail+"&stage=unprocessed&q=buyer-a")
	require.Equal(t, opened.Round, listed.Round)
	// Lists without a detail ID must never contain internal reasons or old files.
	var list json.RawMessage
	call(t, admin, "GET", "/admin/invoices?status=issued", nil, 200, &list)
	for _, hidden := range []string{"reworks", reason, original} {
		require.NotContains(t, string(list), hidden)
	}
	for _, item := range []reworkRecord{
		readReworkRecord(t, user, detail+"&stage=open"), readReworkRecord(t, user, detail+"&status=issued"), listed,
	} {
		require.Equal(t, "issued", item.Status)
		require.Equal(t, "unprocessed", item.Stage)
		require.True(t, item.Reworking)
		require.Empty(t, item.Number)
		require.Empty(t, item.Reason)
		require.Nil(t, item.SentAt)
		require.Nil(t, item.SentBy)
		require.Nil(t, item.ReviewedAt)
		require.NotNil(t, item.Attachments)
		require.Empty(t, item.Attachments)
	}
	require.Len(t, listed.Reworks, 1)
	history := listed.Reworks[0]
	require.Equal(t, opened.Round, history.ID)
	require.Equal(t, reason, history.Reason)
	require.EqualValues(t, 3, history.CreatedBy)
	require.Equal(t, original, history.Number)
	require.Equal(t, *first.ReviewedAt, history.ReviewedAt)
	require.Equal(t, first.Attachments, history.Attachments)
	var retained bool
	require.NoError(t, db.QueryRow(`SELECT r.previous_reviewed_by=4 AND r.previous_finance_sent_by=3
		AND r.previous_finance_sent_at=$1 AND i.number=r.previous_number AND i.rework_needs_number
		AND i.finance_sent_by IS NULL AND i.finance_sent_at IS NULL
		FROM sources_invoice_reworks r JOIN sources_invoices i ON i.rework_id=r.id WHERE i.id=1`, *first.SentAt).Scan(&retained))
	require.True(t, retained)
	require.Equal(t, 404, request(reviewer, "GET", path+"/attachments/"+old.revision(), nil).Code)
	store.corruptOriginal = true
	for _, f := range history.Attachments {
		p := fmt.Sprintf("/invoices/1/attachments/%d", f.ID)
		require.Equal(t, 404, request(user, "GET", p, nil).Code)
		require.Equal(t, 404, request(other, "GET", p, nil).Code)
		require.Equal(t, 404, request(reviewer, "GET", p, nil).Code)
		require.Equal(t, 403, request(user, "GET", "/admin"+p, nil).Code)
		require.Equal(t, 404, request(reviewer, "GET", "/admin"+strings.Replace(p, "/1/", "/2/", 1), nil).Code)
		res := request(reviewer, "GET", "/admin"+p, nil)
		require.Equal(t, 200, res.Code)
		require.Equal(t, "private, no-store", res.Header().Get("Cache-Control"))
		require.Equal(t, files["test."+f.Format], res.Body.Bytes())
	}
	store.corruptOriginal = false
	checkAccounting()

	next := map[string][]byte{"next.xml": []byte("<Invoice>redelivery</Invoice>")}
	// A stale first delivery can have exactly the same empty revision and number.
	call(t, admin, "POST", path+"/finance", gin.H{"confirmed": true}, 409, nil)
	call(t, admin, "PATCH", path, issue, 409, nil)
	sendDelivery(t, reviewer, deliveryRequest(t, original, "", next, true), 409)
	sendDelivery(t, reviewer, roundDeliveryRequest(t, 1, original, "", next, false, round), 400)
	issue.ReworkID = opened.Round
	reject := decision{Status: "rejected", Reason: "fixture", ConfirmedNotIssued: true, ReworkID: opened.Round}
	call(t, admin, "PATCH", path, reject, 409, nil)
	handoff := gin.H{"confirmed": true, "rework_id": opened.Round}
	var sent reworkRecord
	call(t, reviewer, "POST", path+"/finance", handoff, 200, &sent)
	require.Equal(t, "issued", sent.Status)
	require.Equal(t, "processing", sent.Stage)
	require.Equal(t, opened.Round, sent.Round)
	require.True(t, sent.Reworking)
	require.NotNil(t, sent.SentAt)
	require.False(t, sent.SentAt.Before(history.CreatedAt))
	call(t, admin, "POST", path+"/finance", handoff, 409, nil)
	call(t, admin, "PATCH", path, reject, 409, nil)
	processing := readReworkRecord(t, user, detail+"&stage=processing")
	require.NotNil(t, processing.SentAt)
	// PostgreSQL JSON may use +00:00 while the handler emits Z for the same instant.
	require.Equal(t, sent.SentAt.UTC(), processing.SentAt.UTC())
	require.Empty(t, processing.Number)
	issue.ConfirmedTerms = false
	call(t, admin, "PATCH", path, issue, 400, nil)
	issue.ConfirmedTerms = true
	call(t, admin, "PATCH", path, issue, 200, nil)
	call(t, admin, "PATCH", path, issue, 409, nil)
	call(t, admin, "POST", path+"/finance", handoff, 409, nil)
	registered := readReworkRecord(t, user, detail+"&stage=awaiting_delivery")
	require.Equal(t, original, registered.Number)
	require.NotNil(t, registered.ReviewedAt)
	require.True(t, registered.Reworking)
	require.Empty(t, registered.Attachments)
	sendDelivery(t, reviewer, deliveryRequest(t, original, "", next), 409)
	sendDelivery(t, reviewer, roundDeliveryRequest(t, 1, original, "", next, false, round), 200)
	second := readReworkRecord(t, admin, "/admin"+detail+"&stage=delivered")
	require.Equal(t, opened.Round, second.Round)
	require.False(t, second.Reworking)
	require.Len(t, second.Attachments, 1)
	require.Len(t, second.Reworks, 1)
	require.Equal(t, first.Attachments, second.Reworks[0].Attachments)
	require.Equal(t, 404, request(user, "GET", fmt.Sprintf("/invoices/1/attachments/%d", first.Attachments[0].ID), nil).Code)
	sendDelivery(t, reviewer, deliveryRequest(t, original, second.revision(), files), 409)
	checkAccounting()

	// Even a matching new file revision cannot substitute for the round.
	call(t, admin, "POST", path+"/reopen", gin.H{"reason": reason, "revision": second.revision()}, 409, nil)
	var reopened reworkRecord
	call(t, reviewer, "POST", path+"/reopen", second.reopenBody(reason+"-again"), 200, &reopened)
	require.Greater(t, reopened.Round, opened.Round)
	call(t, admin, "POST", path+"/finance", handoff, 409, nil)
	call(t, admin, "PATCH", path, issue, 409, nil)
	sendDelivery(t, reviewer, roundDeliveryRequest(t, 1, original, "", files, true, round), 409)
	latest := strconv.FormatInt(int64(reopened.Round), 10)
	const corrected = "FIXTURE-CORRECTED"
	sendDelivery(t, reviewer, roundDeliveryRequest(t, 1, corrected, "", next, true, latest), 200)
	last := readReworkRecord(t, admin, "/admin"+detail)
	require.Equal(t, reopened.Round, last.Round)
	require.Len(t, last.Reworks, 2)
	require.Equal(t, reopened.Round, last.Reworks[0].ID)
	require.Equal(t, reason+"-again", last.Reworks[0].Reason)
	require.Equal(t, second.Attachments, last.Reworks[0].Attachments)
	require.Equal(t, history, last.Reworks[1])
	current := readReworkRecord(t, user, detail+"&stage=delivered&q="+corrected)
	require.False(t, current.Reworking)
	require.Equal(t, corrected, current.Number)
	require.Len(t, current.Attachments, 1)
	require.NotEqual(t, second.revision(), current.revision())
	call(t, user, "GET", detail+"&q="+original, nil, 200, &empty)
	require.Zero(t, empty.Total)
	require.Equal(t, 404, request(user, "GET", "/invoices/1/attachments/"+second.revision(), nil).Code)
	require.Equal(t, next["next.xml"], request(user, "GET", "/invoices/1/attachments/"+current.revision(), nil).Body.Bytes())
	require.Equal(t, 404, request(other, "GET", "/invoices/1/attachments/"+current.revision(), nil).Code)
	call(t, admin, "POST", path+"/reopen", second.reopenBody(reason), 409, nil)
	checkAccounting()
}

func TestInvoiceReworkRollbackAndNumberOwnership(t *testing.T) {
	db, user, admin := partialInvoiceFixture(t)
	setInitialInvoiceMinimum(t, admin, 0)
	for range 2 {
		_, app := previewPartialInvoice(t, user, 100, 1)
		submitPartialInvoice(t, db, user, app)
	}
	store := &attachmentBucket{objects: map[string][]byte{}}
	admin = routes(NewWithStorage(db, store), 3, domain.RoleAdmin)
	const path = "/admin/invoices/1"
	const detail = "/admin/invoices?invoice_id=1"
	const sibling = "/admin/invoices/2"
	const other = "/admin/invoices?invoice_id=2"
	const original, corrected = "OLD-NUMBER", "NEW-NUMBER"
	files := map[string][]byte{"test.xml": []byte("<Invoice/>")}
	sendDelivery(t, admin, deliveryRequest(t, original, "", files), 200)
	first := readReworkRecord(t, admin, detail)
	body := first.reopenBody("internal-marker")

	// Fault the last write, after inserting history and retiring every file.
	execSQL(t, db, `CREATE FUNCTION fail_round() RETURNS trigger LANGUAGE plpgsql AS
		$$BEGIN RAISE EXCEPTION 'fixture'; END;$$;
		CREATE TRIGGER fail_reopen BEFORE UPDATE OF rework_id ON sources_invoices
		FOR EACH ROW EXECUTE FUNCTION fail_round()`)
	call(t, admin, "POST", path+"/reopen", body, 500, nil)
	require.Equal(t, first, readReworkRecord(t, admin, detail))
	execSQL(t, db, "DROP TRIGGER fail_reopen ON sources_invoices")
	call(t, admin, "POST", path+"/reopen", body, 200, nil)
	opened := readReworkRecord(t, admin, detail)
	require.Len(t, opened.Reworks, 1)
	round := strconv.FormatInt(int64(opened.Round), 10)
	oldNumber := decision{Status: "issued", Number: original}
	call(t, admin, "PATCH", sibling, oldNumber, 409, nil)

	// A failed publication must roll back the new number and both object copies.
	execSQL(t, db, `CREATE TRIGGER fail_publish BEFORE UPDATE OF published_at ON sources_invoice_attachments
		FOR EACH ROW EXECUTE FUNCTION fail_round()`)
	sendDelivery(t, admin, roundDeliveryRequest(t, 1, corrected, "", files, false, round), 500)
	execSQL(t, db, "DROP TRIGGER fail_publish ON sources_invoice_attachments")
	require.Equal(t, opened, readReworkRecord(t, admin, detail))
	require.Len(t, store.objects, 2)
	var unchanged bool
	require.NoError(t, db.QueryRow(`SELECT number=$1 AND rework_needs_number
		AND NOT EXISTS(SELECT 1 FROM sources_invoice_attachments WHERE published_at IS NULL)
		FROM sources_invoices WHERE id=1`, original).Scan(&unchanged))
	require.True(t, unchanged)

	// Pause the real PATCH after it has updated the unique index. The other
	// invoice waits on that index, then must still lose to historical ownership.
	execSQL(t, db, `CREATE FUNCTION pause_registration() RETURNS trigger LANGUAGE plpgsql AS
		$$BEGIN PERFORM pg_advisory_xact_lock(1); RETURN NEW; END;$$;
		CREATE TRIGGER pause_registration AFTER UPDATE OF number ON sources_invoices
		FOR EACH ROW WHEN (NEW.id=1) EXECUTE FUNCTION pause_registration()`)
	lock, err := db.Begin()
	require.NoError(t, err)
	defer func() { _ = lock.Rollback() }()
	_, err = lock.Exec("SELECT pg_advisory_xact_lock(1)")
	require.NoError(t, err)
	registered, competing := make(chan int, 1), make(chan int, 1)
	change := decision{Status: "issued", Number: corrected, ReworkID: opened.Round}
	go func() { registered <- request(admin, "PATCH", path, change).Code }()
	waitForInvoiceWriters(t, db, 1)
	go func() { competing <- request(admin, "PATCH", sibling, oldNumber).Code }()
	waitForInvoiceWriters(t, db, 2)
	require.NoError(t, lock.Commit())
	require.Equal(t, 200, <-registered)
	require.Equal(t, 409, <-competing)
	require.Equal(t, corrected, readReworkRecord(t, admin, detail).Number)
	for _, number := range []string{original, corrected} {
		call(t, admin, "PATCH", sibling, decision{Status: "issued", Number: number}, 409, nil)
		sendDelivery(t, admin, roundDeliveryRequest(t, 2, number, "", files, false), 409)
	}
	require.Len(t, store.objects, 2)
	require.Equal(t, "pending", readReworkRecord(t, admin, other).Status)
	var guarded bool
	require.NoError(t, db.QueryRow("SELECT EXISTS(SELECT 1 FROM sources_invoice_split_reviews WHERE invoice_id=2)").Scan(&guarded))
	require.True(t, guarded)

	// An already-issued sibling cannot claim the historical number either.
	sendDelivery(t, admin, roundDeliveryRequest(t, 2, "SIBLING", "", files, false), 200)
	second := readReworkRecord(t, admin, other)
	call(t, admin, "POST", sibling+"/reopen", second.reopenBody("other"), 200, nil)
	second = readReworkRecord(t, admin, other)
	call(t, admin, "PATCH", sibling, decision{Status: "issued", Number: "OTHER", ReworkID: opened.Round}, 409, nil)
	call(t, admin, "POST", sibling+"/finance", gin.H{"confirmed": true, "rework_id": opened.Round}, 409, nil)
	sendDelivery(t, admin, roundDeliveryRequest(t, 2, "OTHER", "", files, false, round), 409)
	oldNumber.ReworkID = second.Round
	call(t, admin, "PATCH", sibling, oldNumber, 409, nil)
	sendDelivery(t, admin, roundDeliveryRequest(t, 2, original, "", files, false, strconv.FormatInt(int64(second.Round), 10)), 409)
	require.Equal(t, second, readReworkRecord(t, admin, other))
	require.Len(t, store.objects, 4)

	// Historical numbers are bound to an invoice, not globally retired.
	sendDelivery(t, admin, roundDeliveryRequest(t, 1, corrected, "", files, false, round), 200)
	current := readReworkRecord(t, admin, detail)
	call(t, admin, "POST", path+"/reopen", current.reopenBody("restore"), 200, &opened)
	sendDelivery(t, admin, roundDeliveryRequest(t, 1, original, "", files, false, strconv.FormatInt(int64(opened.Round), 10)), 200)
	restored := readReworkRecord(t, admin, detail)
	require.Equal(t, original, restored.Number)
	require.Len(t, restored.Reworks, 2)
	require.Equal(t, corrected, restored.Reworks[0].Number)
	require.Equal(t, original, restored.Reworks[1].Number)
	checkPartialOrders(t, user, admin, partialOrderState{1, "PAY-1", 719, 200, 0, 519})
}

// Stall exactly one storage operation, after the initial DB checks. Other
// handlers can use the same in-memory bucket without waiting on its mutex.
type pausedInvoiceStore struct {
	*attachmentBucket
	ready, resume chan struct{}
	once          sync.Once
}

func (s *pausedInvoiceStore) InvoiceObjectStore(ctx context.Context) (service.BackupObjectStore, string, error) {
	_, prefix, err := s.attachmentBucket.InvoiceObjectStore(ctx)
	return s, prefix, err
}

func (s *pausedInvoiceStore) pause() {
	s.once.Do(func() { close(s.ready); <-s.resume })
}

func (s *pausedInvoiceStore) Upload(ctx context.Context, key string, body io.Reader, mime string) (int64, error) {
	s.pause()
	return s.attachmentBucket.Upload(ctx, key, body, mime)
}

func (s *pausedInvoiceStore) Download(ctx context.Context, key string) (io.ReadCloser, error) {
	s.pause()
	return s.attachmentBucket.Download(ctx, key)
}

func pauseInvoiceTransfer(t *testing.T, db *sql.DB, store *attachmentBucket, id int64, role string, req *http.Request) func() *httptest.ResponseRecorder {
	t.Helper()
	gate := &pausedInvoiceStore{attachmentBucket: store, ready: make(chan struct{}), resume: make(chan struct{})}
	router := routes(NewWithStorage(db, gate), id, role)
	res := httptest.NewRecorder()
	done := make(chan struct{})
	go func() { defer close(done); router.ServeHTTP(res, req) }()
	finish := sync.OnceValue(func() *httptest.ResponseRecorder {
		close(gate.resume)
		<-done
		return res
	})
	t.Cleanup(func() { finish() })
	select {
	case <-gate.ready:
	case <-done:
		t.Fatalf("request stopped before storage: %d", res.Code)
	case <-time.After(3 * time.Second):
		t.Fatal("request did not reach storage")
	}
	return finish
}

func TestConcurrentInvoiceRework(t *testing.T) {
	db, user, admin := partialInvoiceFixture(t)
	setInitialInvoiceMinimum(t, admin, 0)
	call(t, user, "POST", "/invoices", application{HeaderID: 1, OrderIDs: []int64{1}}, 200, nil)
	const path = "/admin/invoices/1"
	const detail = "/admin/invoices?invoice_id=1"
	const number = "SAME-NUMBER"
	issue := decision{Status: "issued", Number: number}
	call(t, admin, "PATCH", path, issue, 200, nil)
	store := &attachmentBucket{objects: map[string][]byte{}}
	admin = routes(NewWithStorage(db, store), 3, domain.RoleAdmin)
	files := map[string][]byte{"a.xml": []byte("<Invoice>old</Invoice>")}
	lateUpload := pauseInvoiceTransfer(t, db, store, 3, domain.RoleAdmin, deliveryRequest(t, number, "", files))
	var draft int64
	require.NoError(t, db.QueryRow("SELECT id FROM sources_invoice_attachments WHERE published_at IS NULL").Scan(&draft))
	sendDelivery(t, admin, deliveryRequest(t, number, "", files), 200)
	initial := readReworkRecord(t, admin, detail)
	filePath := "/invoices/1/attachments/" + initial.revision()
	lateDownload := pauseInvoiceTransfer(t, db, store, 1, domain.RoleUser, httptest.NewRequest("GET", filePath, nil))

	// Both admins read the same delivery. A draft in progress must not be
	// archived or made downloadable, and only one reopen may consume the batch.
	lock, err := db.Begin()
	require.NoError(t, err)
	defer func() { _ = lock.Rollback() }()
	_, err = lock.Exec("SELECT id FROM sources_invoices WHERE id=1 FOR UPDATE")
	require.NoError(t, err)
	codes := make(chan int, 2)
	for _, id := range []int64{3, 4} {
		router := routes(New(db), id, domain.RoleAdmin)
		go func() { codes <- request(router, "POST", path+"/reopen", initial.reopenBody("internal-marker")).Code }()
	}
	waitForInvoiceWriters(t, db, 2)
	require.NoError(t, lock.Commit())
	require.ElementsMatch(t, []int{200, 409}, []int{<-codes, <-codes})
	opened := readReworkRecord(t, admin, detail)
	require.Len(t, opened.Reworks, 1)
	require.Equal(t, initial.Attachments, opened.Reworks[0].Attachments)
	require.Equal(t, 404, request(admin, "GET", fmt.Sprintf("%s/attachments/%d", path, draft), nil).Code)

	// ABA: issued, the same number, and no active files on both reads.
	// The new round ID alone stops the old upload from becoming current.
	issue.ReworkID = opened.Round
	call(t, admin, "PATCH", path, issue, 200, nil)
	require.Equal(t, 409, lateUpload().Code)
	require.Len(t, store.objects, 2)
	round := strconv.FormatInt(int64(opened.Round), 10)
	deliver := func(revision string, data string) {
		req := roundDeliveryRequest(t, 1, number, revision, map[string][]byte{"a.xml": []byte("<Invoice>" + data + "</Invoice>")}, false, round)
		go func() { w := httptest.NewRecorder(); admin.ServeHTTP(w, req); codes <- w.Code }()
	}
	deliver("", "new-a")
	deliver("", "new-b")
	require.ElementsMatch(t, []int{200, 409}, []int{<-codes, <-codes})
	res := lateDownload()
	require.Equal(t, 404, res.Code)
	require.NotContains(t, res.Body.String(), "old")
	require.Equal(t, files["a.xml"], request(admin, "GET", "/admin"+filePath, nil).Body.Bytes())
	require.Len(t, store.objects, 4)
	var drafts int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM sources_invoice_attachments WHERE published_at IS NULL").Scan(&drafts))
	require.Zero(t, drafts)

	// A replacement already holds the invoice lock but has not yet retired
	// its file. Reopen must check the revision *after* the lock is acquired.
	current := readReworkRecord(t, admin, detail)
	require.Len(t, current.Attachments, 1)
	blockFile, err := db.Begin()
	require.NoError(t, err)
	defer func() { _ = blockFile.Rollback() }()
	_, err = blockFile.Exec("SELECT id FROM sources_invoice_attachments WHERE id=$1 FOR UPDATE", current.Attachments[0].ID)
	require.NoError(t, err)
	deliver(current.revision(), "replacement")
	waitForInvoiceWriters(t, db, 1)
	reopen := make(chan int, 1)
	go func() { reopen <- request(admin, "POST", path+"/reopen", current.reopenBody("stale")).Code }()
	waitForInvoiceWriters(t, db, 2)
	require.NoError(t, blockFile.Commit())
	require.Equal(t, 200, <-codes)
	require.Equal(t, 409, <-reopen)
	newest := readReworkRecord(t, admin, detail)
	require.Equal(t, current.Round, newest.Round)
	require.Equal(t, current.Reworks, newest.Reworks)
	require.Equal(t, "delivered", newest.Stage)
	require.NotEqual(t, current.revision(), newest.revision())
}

func TestInvoiceReworkMigrationWithLegacyDeliveries(t *testing.T) {
	db := postgresBeforeHandoff(t)
	seed(t, db)
	execSQL(t, db, `INSERT INTO sources_invoices(user_id,header,amount_cents,email,status,number,reason,reviewed_at,reviewed_by) VALUES
		(1,'{}',719,'','issued','LEGACY','',now(),3),
		(1,'{}',719,'','issued','NO-FILE','',now(),3),
		(1,'{}',719,'','pending','','',NULL,NULL),
		(1,'{}',719,'','rejected','','returned',now(),3);
		INSERT INTO sources_invoice_orders(invoice_id,order_id,order_no,paid_cents)
		VALUES (1,1,'PAY-1',719),(2,14,'PAY-14',719),(3,13,'PAY-13',719);
		INSERT INTO sources_invoice_attachments(invoice_id,format,size_bytes,sha256,storage_prefix,object_id,uploaded_by,published_at)
		VALUES (1,'xml',1,decode(repeat('00',32),'hex'),'fixture',gen_random_uuid(),3,now())`)
	migrateInvoiceWorkflow(t, db)
	admin := routes(New(db), 3, domain.RoleAdmin)
	for idx, stage := range []string{"delivered", "awaiting_delivery", "unprocessed", "rejected"} {
		row := readReworkRecord(t, admin, fmt.Sprintf("/admin/invoices?invoice_id=%d", idx+1))
		require.Equal(t, stage, row.Stage)
		require.False(t, row.Reworking)
		require.Zero(t, row.Round)
		require.Empty(t, row.Reworks)
		require.Nil(t, row.SentAt)
		require.Nil(t, row.SentBy)
	}
	const detail = "/admin/invoices?invoice_id=1"
	const path = "/admin/invoices/1"
	first := readReworkRecord(t, admin, detail)
	body := first.reopenBody("internal-marker")
	call(t, admin, "POST", "/admin/invoices/4/reopen", body, 409, nil)
	var opened reworkRecord
	call(t, admin, "POST", path+"/reopen", body, 200, &opened)
	call(t, admin, "POST", path+"/finance", gin.H{"confirmed": true, "rework_id": opened.Round}, 200, nil)
	before := readReworkRecord(t, admin, detail)
	require.Equal(t, "processing", before.Stage)
	require.Len(t, before.Reworks, 1)
	require.Equal(t, "LEGACY", before.Reworks[0].Number)
	require.Equal(t, first.Attachments, before.Reworks[0].Attachments)
	migrateInvoiceWorkflow(t, db)
	require.Equal(t, before, readReworkRecord(t, admin, detail))
	checkPartialOrders(t, routes(New(db), 1, domain.RoleUser), admin,
		partialOrderState{1, "PAY-1", 719, 719, 0, 0})
}

func TestInvoiceReworkInconsistentFilesStayPrivate(t *testing.T) {
	db, user, admin := partialInvoiceFixture(t)
	setInitialInvoiceMinimum(t, admin, 0)
	call(t, user, "POST", "/invoices", application{HeaderID: 1, OrderIDs: []int64{1}}, 200, nil)
	h := NewWithStorage(db, &attachmentBucket{objects: map[string][]byte{}})
	user, admin = routes(h, 1, domain.RoleUser), routes(h, 3, domain.RoleAdmin)
	const path = "/admin/invoices/1"
	const detail = "/invoices?invoice_id=1"
	files := map[string][]byte{"a.xml": []byte("<Invoice/>")}
	sendDelivery(t, admin, deliveryRequest(t, "LEGACY", "", files), 200)
	delivered := readReworkRecord(t, admin, "/admin"+detail)
	call(t, admin, "POST", path+"/reopen", delivered.reopenBody("internal-marker"), 200, nil)
	opened := readReworkRecord(t, admin, "/admin"+detail)

	// Simulate a legacy writer publishing a file against the still-issued
	// invoice. Neither listing nor registering a number should expose it.
	var stray string
	require.NoError(t, db.QueryRow(`INSERT INTO sources_invoice_attachments
		(invoice_id,format,size_bytes,sha256,storage_prefix,object_id,uploaded_by,published_at)
		SELECT invoice_id,format,size_bytes,sha256,storage_prefix,gen_random_uuid(),uploaded_by,now()
		FROM sources_invoice_attachments WHERE invoice_id=1 RETURNING id::text`).Scan(&stray))
	checkHidden := func(stage string) {
		t.Helper()
		record := readReworkRecord(t, user, detail)
		require.True(t, record.Reworking)
		require.Equal(t, stage, record.Stage)
		require.Empty(t, record.Attachments)
		require.Equal(t, 404, request(user, "GET", "/invoices/1/attachments/"+stray, nil).Code)
	}
	checkHidden("unprocessed")
	call(t, admin, "PATCH", path, decision{Status: "issued", Number: "LEGACY", ReworkID: opened.Round}, 409, nil)
	checkHidden("unprocessed")

	// A history pointer alone disqualifies a file from the live set, even
	// if its replacement timestamp is missing.
	execSQL(t, db, `UPDATE sources_invoices SET rework_needs_number=false WHERE id=1;
		UPDATE sources_invoice_attachments f SET archived_rework_id=i.rework_id
		FROM sources_invoices i WHERE f.invoice_id=i.id AND f.replaced_at IS NULL`)
	checkHidden("awaiting_delivery")
	call(t, admin, "POST", path+"/reopen", gin.H{
		"reason": "internal-marker", "revision": stray, "rework_id": opened.Round,
	}, 409, nil)
}
