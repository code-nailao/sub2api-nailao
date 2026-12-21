//go:build integration

package sourcesinvoices

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

const (
	pictureInvoice = "/admin/invoices/1"
	pictureDetail  = "/invoices?invoice_id=1"
)

type invoicePart struct {
	field, name string
	data        []byte
}

func pictureRequest(t *testing.T, row reworkRecord, parts ...invoicePart) *http.Request {
	t.Helper()
	return pictureForm(t, row, []string{fileRevision(row.Pictures)}, parts...)
}

func pictureForm(t *testing.T, row reworkRecord, revisions []string, parts ...invoicePart) *http.Request {
	t.Helper()
	var body bytes.Buffer
	m := multipart.NewWriter(&body)
	require.NoError(t, m.WriteField("number", row.Number))
	require.NoError(t, m.WriteField("revision", row.revision()))
	require.NoError(t, m.WriteField("confirmed_terms", "true"))
	if row.Round != 0 {
		require.NoError(t, m.WriteField("rework_id", fmt.Sprint(row.Round)))
	}
	for _, part := range parts {
		w, err := m.CreateFormFile(part.field, part.name)
		require.NoError(t, err)
		_, err = w.Write(part.data)
		require.NoError(t, err)
	}
	for _, revision := range revisions {
		require.NoError(t, m.WriteField("picture_revision", revision))
	}
	require.NoError(t, m.Close())
	req := httptest.NewRequest("POST", pictureInvoice+"/attachments", &body)
	req.Header.Set("Content-Type", m.FormDataContentType())
	return req
}

func pictureFixture(t *testing.T) (*sql.DB, http.Handler, http.Handler, *attachmentBucket) {
	t.Helper()
	db, user, _, cache, _ := feeFixture(t)
	_, app := paidApplication(t, user, 1)
	call(t, user, "POST", "/invoices", app, 200, nil)
	store := &attachmentBucket{objects: map[string][]byte{}}
	h := NewWithStorage(db, store).WithBalanceCaches(cache, cache)
	t.Cleanup(func() {
		assertBalanceHistory(t, db, "0.78000001", 1, 0)
		require.EqualValues(t, 1, cache.auth.Load())
		require.EqualValues(t, 1, cache.balance.Load())
		var held bool
		require.NoError(t, db.QueryRow(`SELECT o.released_at IS NULL AND i.fee_debit_id IS NOT NULL
			AND i.fee_refund_id IS NULL AND i.request_id=$1
			FROM sources_invoices i JOIN sources_invoice_orders o ON i.id=o.invoice_id WHERE i.id=1`, app.RequestID).Scan(&held))
		require.True(t, held)
	})
	return db, routes(h, 1, domain.RoleUser), routes(h, 3, domain.RoleAdmin), store
}

func pictureURL(id int64) string { return "/invoices/1/pictures/" + strconv.FormatInt(id, 10) }

func checkPictureBytes(t *testing.T, r http.Handler, path string, want []byte) {
	t.Helper()
	res := request(r, "GET", path, nil)
	require.Equal(t, 200, res.Code)
	require.Equal(t, "application/octet-stream", res.Header().Get("Content-Type"))
	require.Equal(t, "private, no-store", res.Header().Get("Cache-Control"))
	require.Equal(t, "nosniff", res.Header().Get("X-Content-Type-Options"))
	require.Contains(t, res.Header().Get("Content-Disposition"), "attachment;")
	require.NotContains(t, res.Header().Get("Content-Disposition"), "private")
	require.Equal(t, want, res.Body.Bytes())
}

// Preserve every input to the existing notification query, including both
// the original file IDs and their publication timestamps.
func originalSnapshot(t *testing.T, db *sql.DB) string {
	t.Helper()
	var snapshot string
	require.NoError(t, db.QueryRow(`SELECT jsonb_build_array(to_jsonb(i),
		(SELECT jsonb_agg(to_jsonb(f) ORDER BY f.id) FROM sources_invoice_attachments f WHERE f.invoice_id=i.id))::text
		FROM sources_invoices i WHERE i.id=1`).Scan(&snapshot))
	return snapshot
}

func TestInvoicePictureMultipartValidation(t *testing.T) {
	admin := routes(New(nil), 3, domain.RoleAdmin)
	row := reworkRecord{Number: "TEST"}
	p := invoicePart{"pictures", "private.png", invoiceTestPicture(t, "png")}
	xml := invoicePart{"files", "invoice.xml", []byte("<Invoice/>")}
	for _, parts := range [][]invoicePart{
		{xml, p, p, p, p}, {p, xml, xml}, {p, {"files", "wrong.pdf", p.data}},
		{xml, {"files", p.name, p.data}}, {xml, {"pictures", "wrong.jpg", p.data}},
		{xml, {"pictures", "../private.png", p.data}}, {xml, {"pictures", p.name, xml.data}},
		{xml, {"pictures", p.name, make([]byte, invoicePictureLimit+1)}},
	} {
		sendDelivery(t, admin, pictureRequest(t, row, parts...), 400)
	}
	for _, revisions := range [][]string{nil, {"", ""}, {"1", "2"}, {"1\x00"}, {strings.Repeat("1", 65)}} {
		sendDelivery(t, admin, pictureForm(t, row, revisions, xml, p), 400)
	}
	req := pictureRequest(t, row, p, xml)
	req.ContentLength = deliveryLimit + 1
	sendDelivery(t, admin, req, 400)
}

func TestInvoicePicturesSupplementAndRework(t *testing.T) {
	db, user, admin, store := pictureFixture(t)
	other := routes(NewWithStorage(db, store), 2, domain.RoleUser)
	jpg := invoicePart{"pictures", "private.JPEG", invoiceTestPicture(t, "jpg")}
	png := invoicePart{"pictures", "private.PNG", invoiceTestPicture(t, "png")}
	row := reworkRecord{Number: "TEST-PICTURE"}
	current := func() reworkRecord { return readReworkRecord(t, admin, "/admin"+pictureDetail) }
	rejectPictureOnly := func(row reworkRecord) {
		t.Helper()
		before := current()
		sendDelivery(t, admin, pictureRequest(t, row, jpg), 400)
		require.Equal(t, before, current())
		require.Empty(t, store.objects)
	}
	rejectPictureOnly(row)
	call(t, admin, "POST", pictureInvoice+"/finance", gin.H{"confirmed": true}, 200, nil)
	rejectPictureOnly(row)
	call(t, admin, "PATCH", pictureInvoice, decision{Status: "issued", Number: row.Number, ConfirmedTerms: true}, 200, nil)
	rejectPictureOnly(row)
	require.Equal(t, "awaiting_delivery", current().Stage)
	fake := row
	fake.Attachments = []reworkFile{{ID: 99}}
	sendDelivery(t, admin, pictureRequest(t, fake, png), 409)
	require.Empty(t, store.objects)

	xml := map[string][]byte{"a.xml": []byte("<Invoice/>")}
	sendDelivery(t, admin, deliveryRequest(t, row.Number, "", xml), 200)
	first := current()
	require.Empty(t, first.Pictures)
	before := originalSnapshot(t, db)
	sendDelivery(t, user, pictureRequest(t, first, jpg), 403)
	wrongNumber := first
	wrongNumber.Number = "DIFFERENT"
	sendDelivery(t, admin, pictureRequest(t, wrongNumber, jpg), 409)
	sendDelivery(t, admin, pictureRequest(t, first, jpg), 200)
	added := current()
	require.Equal(t, "delivered", added.Stage)
	require.Equal(t, before, originalSnapshot(t, db))
	require.Len(t, added.Pictures, 1)
	require.Equal(t, "jpg", added.Pictures[0].Format)
	require.Equal(t, len(jpg.data), added.Pictures[0].Size)
	require.False(t, added.Pictures[0].CreatedAt.IsZero())
	require.Equal(t, added.Pictures, readReworkRecord(t, user, "/invoices").Pictures)
	require.Equal(t, added.Pictures, readReworkRecord(t, admin, "/admin/invoices").Pictures)
	var wire struct {
		Items []struct{ Pictures []map[string]json.RawMessage }
	}
	call(t, user, "GET", pictureDetail, nil, 200, &wire)
	require.Len(t, wire.Items, 1)
	require.Len(t, wire.Items[0].Pictures, 1)
	require.Len(t, wire.Items[0].Pictures[0], 4)
	oldPath := pictureURL(added.Pictures[0].ID)
	checkPictureBytes(t, user, oldPath, jpg.data)
	checkPictureBytes(t, admin, "/admin"+oldPath, jpg.data)
	require.Equal(t, 404, request(other, "GET", oldPath, nil).Code)
	require.Equal(t, 403, request(user, "GET", "/admin"+oldPath, nil).Code)
	require.Equal(t, 404, request(admin, "GET", "/admin"+strings.Replace(oldPath, "/1/", "/2/", 1), nil).Code)
	require.Equal(t, 400, request(user, "GET", "/invoices/1/pictures/0", nil).Code)
	execSQL(t, db, "INSERT INTO settings(key,value) VALUES ('invoice_mode','disabled')")
	require.Equal(t, 403, request(user, "GET", oldPath, nil).Code)
	execSQL(t, db, "UPDATE settings SET value='paused' WHERE key='invoice_mode'")
	checkPictureBytes(t, user, oldPath, jpg.data)

	// A failed primary copy falls back only to a digest-matching backup.
	require.Len(t, store.objects, 4)
	store.corruptOriginal = true
	checkPictureBytes(t, user, oldPath, jpg.data)
	for key := range store.objects {
		if strings.Contains(key, "/pictures/archive/") {
			backup := store.objects[key]
			store.objects[key] = make([]byte, len(backup))
			require.Equal(t, 503, request(user, "GET", oldPath, nil).Code)
			store.objects[key] = backup
		}
	}
	store.corruptOriginal = false
	sendDelivery(t, admin, pictureRequest(t, first, png), 409)
	sendDelivery(t, admin, pictureRequest(t, added, png, jpg, png), 200)
	group := current()
	require.Len(t, group.Pictures, 3)
	require.Equal(t, before, originalSnapshot(t, db))
	require.Equal(t, 404, request(user, "GET", oldPath, nil).Code)
	require.Equal(t, 404, request(admin, "GET", "/admin"+oldPath, nil).Code)
	want := []invoicePart{png, jpg, png}
	for i, pic := range group.Pictures {
		checkPictureBytes(t, user, pictureURL(pic.ID), want[i].data)
	}

	// A legacy client can still supplement/replace originals without knowing
	// that pictures exist. Omitting pictures never clears the current group.
	previous := group.Pictures
	sendDelivery(t, admin, deliveryRequest(t, row.Number, first.revision(), map[string][]byte{"b.pdf": invoiceTestPDF(false, false)}), 200)
	group = current()
	require.Len(t, group.Attachments, 2)
	require.Equal(t, previous, group.Pictures)
	sendDelivery(t, admin, deliveryRequest(t, row.Number, group.revision(), xml), 200)
	group = current()
	require.Equal(t, previous, group.Pictures)
	require.Len(t, group.Pictures, 3)
	sendDelivery(t, admin, pictureRequest(t, added, png), 409)
	body := group.reopenBody("internal-marker")
	delete(body, "picture_revision")
	call(t, admin, "POST", pictureInvoice+"/reopen", body, 409, nil)
	body["picture_revision"] = fileRevision(added.Pictures)
	call(t, admin, "POST", pictureInvoice+"/reopen", body, 409, nil)
	require.Equal(t, group, current())
	call(t, admin, "POST", pictureInvoice+"/reopen", group.reopenBody("internal-marker"), 200, nil)
	opened := current()
	require.Equal(t, "unprocessed", opened.Stage)
	require.Empty(t, opened.Attachments)
	require.Empty(t, opened.Pictures)
	require.Len(t, opened.Reworks, 1)
	require.Equal(t, group.Attachments, opened.Reworks[0].Attachments)
	require.Equal(t, group.Pictures, opened.Reworks[0].Pictures)
	require.Empty(t, readReworkRecord(t, user, pictureDetail).Pictures)
	require.Equal(t, 404, request(admin, "GET", "/admin"+oldPath, nil).Code)
	for i, pic := range group.Pictures {
		url := pictureURL(pic.ID)
		require.Equal(t, 404, request(user, "GET", url, nil).Code)
		require.Equal(t, 404, request(other, "GET", url, nil).Code)
		require.Equal(t, 403, request(user, "GET", "/admin"+url, nil).Code)
		checkPictureBytes(t, admin, "/admin"+url, want[i].data)
	}
	opened.Number = "CORRECTED"
	sendDelivery(t, admin, pictureRequest(t, opened, jpg), 400)
	sendDelivery(t, admin, pictureRequest(t, group, png), 409)
	sendDelivery(t, admin, pictureRequest(t, opened, png, invoicePart{"files", "new.xml", xml["a.xml"]}), 200)
	last := current()
	require.Equal(t, "delivered", last.Stage)
	require.Equal(t, opened.Reworks, last.Reworks)
	require.Len(t, last.Pictures, 1)
	require.Equal(t, last.Pictures, readReworkRecord(t, user, pictureDetail).Pictures)
	checkPictureBytes(t, user, pictureURL(last.Pictures[0].ID), png.data)
	require.Equal(t, 404, request(user, "GET", pictureURL(group.Pictures[0].ID), nil).Code)
	checkPartialOrders(t, user, admin, partialOrderState{1, "PAY-1", 719, 719, 0, 0})
}

func TestInvoicePictureAtomicityAndDraftCleanup(t *testing.T) {
	db, user, admin, store := pictureFixture(t)
	row := reworkRecord{Number: "MIXED"}
	xml := invoicePart{"files", "a.xml", []byte("<Invoice/>")}
	png := invoicePart{"pictures", "private.png", invoiceTestPicture(t, "png")}
	current := func() reworkRecord { return readReworkRecord(t, admin, "/admin"+pictureDetail) }
	pending := current()
	noDrafts := func() {
		t.Helper()
		var n int
		require.NoError(t, db.QueryRow(`SELECT (SELECT count(*) FROM sources_invoice_pictures WHERE published_at IS NULL)
			+ (SELECT count(*) FROM sources_invoice_attachments WHERE published_at IS NULL)`).Scan(&n))
		require.Zero(t, n)
	}
	// The original and its backup have already reached the bucket when
	// writing the picture backup fails. Neither may become a delivery.
	store.badPictureCopy = true
	sendDelivery(t, admin, pictureRequest(t, row, xml, png), 503)
	require.Empty(t, store.objects)
	noDrafts()
	require.Equal(t, pending, current())

	// Simulate an interrupted cleanup. Private drafts must survive for the
	// reaper, but not grant access even through the administrator endpoint.
	store.failDelete = true
	sendDelivery(t, admin, pictureRequest(t, row, xml, png), 503)
	require.Len(t, store.objects, 3)
	var draft int64
	require.NoError(t, db.QueryRow("SELECT id FROM sources_invoice_pictures WHERE published_at IS NULL").Scan(&draft))
	require.Equal(t, 404, request(admin, "GET", "/admin"+pictureURL(draft), nil).Code)
	require.Equal(t, 404, request(user, "GET", pictureURL(draft), nil).Code)
	require.Equal(t, pending, current())
	store.badPictureCopy, store.failDelete = false, false
	execSQL(t, db, `UPDATE sources_invoice_pictures SET created_at=now()-interval '2 hours';
		UPDATE sources_invoice_attachments SET created_at=now()-interval '2 hours';
		CREATE FUNCTION stop_picture() RETURNS trigger LANGUAGE plpgsql AS
		$$BEGIN RAISE EXCEPTION 'fixture'; END;$$;
		CREATE TRIGGER stop_publish BEFORE UPDATE OF published_at ON sources_invoice_pictures
		FOR EACH ROW EXECUTE FUNCTION stop_picture()`)
	// The final statement fails after number registration and original
	// publication. Both the transaction and all old/new drafts must roll back.
	sendDelivery(t, admin, pictureRequest(t, row, xml, png), 500)
	require.Equal(t, pending, current())
	noDrafts()
	require.Empty(t, store.objects)
	assertBalanceHistory(t, db, "0.78000001", 1, 0)
	checkPartialOrders(t, user, admin, partialOrderState{1, "PAY-1", 719, 0, 719, 0})
	execSQL(t, db, "DROP TRIGGER stop_publish ON sources_invoice_pictures")

	// Three distinct originals and three same-format supplements are valid
	// even if the multipart parts are interleaved.
	pdf := invoicePart{"files", "a.pdf", invoiceTestPDF(false, false)}
	ofd := invoicePart{"files", "a.ofd", invoiceTestOFD(t,
		ofdTestEntry{name: "OFD.xml", body: "<OFD><DocBody><DocRoot>Document.xml</DocRoot></DocBody></OFD>"},
		ofdTestEntry{name: "Document.xml", body: "<Document/>"})}
	sendDelivery(t, admin, pictureRequest(t, row, png, xml, png, pdf, png, ofd), 200)
	delivered := current()
	require.Equal(t, "delivered", delivered.Stage)
	require.Len(t, delivered.Attachments, 3)
	require.Len(t, delivered.Pictures, 3)
	require.Len(t, store.objects, 12)
	var primary, backup int
	for key, data := range store.objects {
		require.NotContains(t, key, "private")
		switch {
		case strings.Contains(key, "/pictures/originals/"):
			primary++
			require.Equal(t, png.data, data)
		case strings.Contains(key, "/pictures/archive/"):
			backup++
			require.Equal(t, png.data, data)
		}
	}
	require.Equal(t, 3, primary)
	require.Equal(t, 3, backup)

	// Failed replacement and failed withdrawal preserve the old group
	// along with the exact prior originals and number.
	snapshot := originalSnapshot(t, db)
	execSQL(t, db, `CREATE TRIGGER stop_publish BEFORE UPDATE OF published_at,archived_rework_id ON sources_invoice_pictures
		FOR EACH ROW EXECUTE FUNCTION stop_picture()`)
	sendDelivery(t, admin, pictureRequest(t, delivered, xml, png), 500)
	call(t, admin, "POST", pictureInvoice+"/reopen", delivered.reopenBody("internal-marker"), 500, nil)
	require.Equal(t, delivered, current())
	require.Equal(t, snapshot, originalSnapshot(t, db))
	noDrafts()
	require.Len(t, store.objects, 12)
	checkPictureBytes(t, user, pictureURL(delivered.Pictures[0].ID), png.data)
	execSQL(t, db, "DROP TRIGGER stop_publish ON sources_invoice_pictures")
	sendDelivery(t, admin, pictureRequest(t, delivered, png), 200)
	latest := current()
	require.Len(t, latest.Pictures, 1)
	require.Equal(t, snapshot, originalSnapshot(t, db))
	for _, p := range delivered.Pictures {
		require.Equal(t, 404, request(user, "GET", pictureURL(p.ID), nil).Code)
		require.Equal(t, 404, request(admin, "GET", "/admin"+pictureURL(p.ID), nil).Code)
	}
	// Even inconsistent legacy data must not present a picture as an original.
	execSQL(t, db, "UPDATE sources_invoice_attachments SET replaced_at=now() WHERE replaced_at IS NULL")
	hidden := readReworkRecord(t, user, pictureDetail)
	require.Equal(t, "awaiting_delivery", hidden.Stage)
	require.Empty(t, hidden.Pictures)
	require.Equal(t, 404, request(user, "GET", pictureURL(latest.Pictures[0].ID), nil).Code)
	require.Equal(t, 404, request(admin, "GET", "/admin"+pictureURL(latest.Pictures[0].ID), nil).Code)
	sendDelivery(t, admin, pictureRequest(t, latest, png), 409)
}

func TestConcurrentInvoicePictures(t *testing.T) {
	db, user, admin, store := pictureFixture(t)
	const number = "CONCURRENT"
	xml := invoicePart{"files", "a.xml", []byte("<Invoice/>")}
	png := invoicePart{"pictures", "a.png", invoiceTestPicture(t, "png")}
	jpg := invoicePart{"pictures", "b.jpg", invoiceTestPicture(t, "jpg")}
	current := func() reworkRecord { return readReworkRecord(t, admin, "/admin"+pictureDetail) }
	sendDelivery(t, admin, deliveryRequest(t, number, "", map[string][]byte{xml.name: xml.data}, true), 200)
	first := current()
	// Original revision stays the same. Losing a picture race must also
	// prevent the mixed request from replacing the original.
	late := pauseInvoiceTransfer(t, db, store, 3, domain.RoleAdmin, pictureRequest(t, first, xml, jpg))
	var draft int64
	require.NoError(t, db.QueryRow("SELECT id FROM sources_invoice_pictures WHERE published_at IS NULL").Scan(&draft))
	require.Equal(t, 404, request(admin, "GET", "/admin"+pictureURL(draft), nil).Code)
	require.Equal(t, first, current())
	sendDelivery(t, admin, pictureRequest(t, first, png), 200)
	require.Equal(t, 409, late().Code)
	winner := current()
	require.Equal(t, first.Attachments, winner.Attachments)
	require.Len(t, winner.Pictures, 1)
	require.Len(t, store.objects, 4)

	// Conversely, a picture upload cannot silently attach itself to
	// originals replaced by a legacy client while it was in flight.
	late = pauseInvoiceTransfer(t, db, store, 3, domain.RoleAdmin, pictureRequest(t, winner, jpg))
	sendDelivery(t, admin, deliveryRequest(t, number, winner.revision(), map[string][]byte{xml.name: xml.data}), 200)
	require.Equal(t, 409, late().Code)
	active := current()
	require.NotEqual(t, winner.Attachments, active.Attachments)
	require.Equal(t, winner.Pictures, active.Pictures)

	// Queue reopen behind a replacement already holding the invoice lock.
	// The original revision alone cannot detect this intervening publication.
	url := pictureURL(active.Pictures[0].ID)
	download := pauseInvoiceTransfer(t, db, store, 1, domain.RoleUser, httptest.NewRequest("GET", url, nil))
	lock, err := db.Begin()
	require.NoError(t, err)
	defer func() { _ = lock.Rollback() }()
	_, err = lock.Exec("SELECT id FROM sources_invoice_pictures WHERE id=$1 FOR UPDATE", active.Pictures[0].ID)
	require.NoError(t, err)
	put, reopen := make(chan int, 1), make(chan int, 1)
	req := pictureRequest(t, active, jpg, jpg)
	go func() { w := httptest.NewRecorder(); admin.ServeHTTP(w, req); put <- w.Code }()
	waitForInvoiceWriters(t, db, 1)
	go func() { reopen <- request(admin, "POST", pictureInvoice+"/reopen", active.reopenBody("stale")).Code }()
	waitForInvoiceWriters(t, db, 2)
	require.NoError(t, lock.Commit())
	require.Equal(t, 200, <-put)
	require.Equal(t, 409, <-reopen)
	require.Equal(t, 404, download().Code)
	replaced := current()
	require.Len(t, replaced.Pictures, 2)
	require.Empty(t, replaced.Reworks)
	require.Equal(t, active.Attachments, replaced.Attachments)

	// The reverse race: a draft is in storage while reopen wins. It must
	// not be archived as history or published into the next round.
	late = pauseInvoiceTransfer(t, db, store, 3, domain.RoleAdmin, pictureRequest(t, replaced, png))
	call(t, admin, "POST", pictureInvoice+"/reopen", replaced.reopenBody("internal-marker"), 200, nil)
	require.Equal(t, 409, late().Code)
	opened := current()
	require.Len(t, opened.Reworks, 1)
	require.Equal(t, replaced.Pictures, opened.Reworks[0].Pictures)
	require.Empty(t, opened.Pictures)
	require.Equal(t, 404, request(user, "GET", pictureURL(replaced.Pictures[0].ID), nil).Code)
	var staged int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM sources_invoice_pictures WHERE published_at IS NULL").Scan(&staged))
	require.Zero(t, staged)
	require.Len(t, store.objects, 10)
}

func TestInvoicePicturesUpgradeAfterRework(t *testing.T) {
	db := postgresBeforeHandoff(t)
	seed(t, db)
	apply := func(name string) {
		t.Helper()
		raw, err := migrations.FS.ReadFile(name)
		require.NoError(t, err)
		execSQL(t, db, string(raw))
	}
	apply("295_sources_invoice_handoff.sql")
	apply("296_sources_invoice_rework.sql")
	// Create both a retired delivery and a current one before migration 297.
	execSQL(t, db, `INSERT INTO sources_invoices(user_id,header,amount_cents,email,status,number,reviewed_at,reviewed_by)
		VALUES (1,'{}',719,'','issued','CURRENT',now(),3);
		INSERT INTO sources_invoice_orders(invoice_id,order_id,order_no,paid_cents) VALUES (1,1,'PAY-1',719);
		INSERT INTO sources_invoice_reworks(invoice_id,created_by,reason,previous_number,previous_reviewed_at,previous_reviewed_by)
		VALUES (1,3,'internal-marker','OLD',now(),3);
		UPDATE sources_invoices SET rework_id=1 WHERE id=1;
		INSERT INTO sources_invoice_attachments(invoice_id,format,size_bytes,sha256,storage_prefix,object_id,uploaded_by,
			published_at,replaced_at,archived_rework_id)
		SELECT 1,'xml',1,decode(repeat('00',32),'hex'),'fixture',gen_random_uuid(),3,now(),replaced,archived
		FROM (VALUES (now(),1),(NULL,NULL)) AS v(replaced,archived)`)
	before := originalSnapshot(t, db)
	const migration = "297_sources_invoice_pictures.sql"
	apply(migration)
	store := &attachmentBucket{objects: map[string][]byte{}}
	h := NewWithStorage(db, store)
	admin, user := routes(h, 3, domain.RoleAdmin), routes(h, 1, domain.RoleUser)
	first := readReworkRecord(t, admin, "/admin"+pictureDetail)
	require.Equal(t, "delivered", first.Stage)
	require.EqualValues(t, 1, first.Round)
	require.Len(t, first.Reworks, 1)
	require.Len(t, first.Reworks[0].Attachments, 1)
	require.Empty(t, first.Reworks[0].Pictures)
	require.Empty(t, first.Pictures)

	// Cross a decimal boundary so lexical sorting cannot satisfy the contract.
	execSQL(t, db, `SELECT setval(pg_get_serial_sequence('sources_invoice_pictures','id'),9,false)`)
	png := invoicePart{"pictures", "a.png", invoiceTestPicture(t, "png")}
	sendDelivery(t, admin, pictureRequest(t, first, png, png, png), 200)
	apply(migration)
	withPictures := readReworkRecord(t, admin, "/admin"+pictureDetail)
	// A database with prior deliveries and images must upgrade in place.
	const largerScans = "298_sources_invoice_picture_size_contract.sql"
	apply(largerScans)
	apply(largerScans)
	require.Equal(t, withPictures, readReworkRecord(t, admin, "/admin"+pictureDetail))
	for _, size := range []int{0, (25 << 20) + 1} {
		_, err := db.Exec("UPDATE sources_invoice_pictures SET size_bytes=$1 WHERE id=9", size)
		require.ErrorContains(t, err, "sources_invoice_pictures_size_bytes_check")
	}
	require.Equal(t, first.Reworks, withPictures.Reworks)
	require.Equal(t, "9,10,11", fileRevision(withPictures.Pictures))
	require.Equal(t, withPictures.Pictures, readReworkRecord(t, user, pictureDetail).Pictures)
	sendDelivery(t, admin, pictureForm(t, withPictures, []string{"10,11,9"}, png), 409)
	require.Equal(t, before, originalSnapshot(t, db))
	call(t, admin, "POST", pictureInvoice+"/reopen", withPictures.reopenBody("second"), 200, nil)
	history := readReworkRecord(t, admin, "/admin"+pictureDetail).Reworks
	require.Len(t, history, 2)
	require.Equal(t, withPictures.Pictures, history[0].Pictures)
	require.Equal(t, first.Reworks[0], history[1])
}

func TestInvoicePictureLargeSupplementRoundTrip(t *testing.T) {
	db, user, admin, _ := pictureFixture(t)
	doc := invoicePart{"files", "invoice.xml", []byte("<Invoice/>")}
	row := reworkRecord{Number: "LARGE-SUPPLEMENT"}
	sendDelivery(t, admin, pictureRequest(t, row, doc), 200)
	row = readReworkRecord(t, admin, "/admin"+pictureDetail)
	before := originalSnapshot(t, db)
	png := invoiceTestPicture(t, "png")
	png = withPNGChunk(png, "paDd", (6<<20)-len(png)-12)
	part := invoicePart{"pictures", "scan.png", png}
	sendDelivery(t, user, pictureRequest(t, row, part), 403)
	sendDelivery(t, admin, pictureRequest(t, row, part), 200)
	receipt := readReworkRecord(t, user, pictureDetail)
	require.Len(t, receipt.Pictures, 1)
	require.Equal(t, len(png), receipt.Pictures[0].Size)
	checkPictureBytes(t, user, pictureURL(receipt.Pictures[0].ID), png)
	require.Equal(t, before, originalSnapshot(t, db))
}
