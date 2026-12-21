//go:build integration

package sourcesinvoices

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

type attachmentBucket struct {
	service.BackupObjectStore
	mu                                    sync.Mutex
	objects                               map[string][]byte
	unavailable, badCopy, corruptOriginal bool
	badPictureCopy, failDelete            bool
}

func (s *attachmentBucket) InvoiceObjectStore(context.Context) (service.BackupObjectStore, string, error) {
	if s.unavailable {
		return nil, "", errStorage
	}
	return s, "invoice-files/test", nil
}
func (s *attachmentBucket) Upload(_ context.Context, key string, body io.Reader, _ string) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if (s.badCopy && strings.Contains(key, "/archive/")) || (s.badPictureCopy && strings.Contains(key, "/pictures/archive/")) {
		return 0, errors.New("test failure")
	}
	data, err := io.ReadAll(body)
	if err == nil {
		s.objects[key] = data
	}
	return int64(len(data)), err
}
func (s *attachmentBucket) Download(_ context.Context, key string) (io.ReadCloser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, ok := s.objects[key]
	if !ok {
		return nil, errors.New("not found")
	}
	if s.corruptOriginal && strings.Contains(key, "/originals/") {
		data = bytes.Repeat([]byte("x"), len(data))
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}
func (s *attachmentBucket) Delete(_ context.Context, key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failDelete {
		return errors.New("test cleanup failure")
	}
	delete(s.objects, key)
	return nil
}

func deliveryRequest(t *testing.T, number, revision string, files map[string][]byte, confirmed ...bool) *http.Request {
	t.Helper()
	return roundDeliveryRequest(t, 1, number, revision, files, len(confirmed) > 0 && confirmed[0])
}

func roundDeliveryRequest(t *testing.T, id int64, number, revision string, files map[string][]byte, confirmed bool, rounds ...string) *http.Request {
	t.Helper()
	var body bytes.Buffer
	m := multipart.NewWriter(&body)
	require.NoError(t, m.WriteField("number", number))
	if confirmed {
		require.NoError(t, m.WriteField("confirmed_terms", "true"))
	}
	for _, round := range rounds {
		require.NoError(t, m.WriteField("rework_id", round))
	}
	require.NoError(t, m.WriteField("revision", revision))
	for name, data := range files {
		part, err := m.CreateFormFile("files", name)
		require.NoError(t, err)
		_, err = part.Write(data)
		require.NoError(t, err)
	}
	require.NoError(t, m.Close())
	req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/admin/invoices/%d/attachments", id), &body)
	req.Header.Set("Content-Type", m.FormDataContentType())
	return req
}

func TestInvoiceDeliveryRejectsInvalidReworkID(t *testing.T) {
	admin := routes(New(nil), 3, domain.RoleAdmin)
	files := map[string][]byte{"a.xml": []byte("<Invoice/>")}
	for _, ids := range [][]string{
		{""}, {"null"}, {"-1"}, {"01"}, {"+1"}, {" 1"}, {"1.0"}, {"1e0"},
		{"9223372036854775808"}, {"0", "1"}, {"1", "1"},
	} {
		req := roundDeliveryRequest(t, 1, "TEST", "", files, true, ids...)
		res := httptest.NewRecorder()
		admin.ServeHTTP(res, req)
		require.Equal(t, http.StatusBadRequest, res.Code, ids)
	}
}

func TestAttachmentDelivery(t *testing.T) {
	db := postgres(t)
	seed(t, db)
	store := &attachmentBucket{objects: map[string][]byte{}}
	h := NewWithStorage(db, store)
	admin := routes(h, 3, domain.RoleAdmin)
	setInitialInvoiceMinimum(t, admin, 0)
	user, other := routes(h, 1, domain.RoleUser), routes(h, 2, domain.RoleUser)
	var saved header
	call(t, user, "POST", "/invoices/headers", header{Kind: "person", Name: "测试", Email: "test@example.invalid"}, 200, &saved)
	call(t, user, "POST", "/invoices", application{HeaderID: saved.ID, OrderIDs: []int64{1}, Email: saved.Email}, 200, nil)
	xml := []byte("<Invoice/>")
	files := map[string][]byte{"company.xml": xml}
	put := func(r http.Handler, rev string, docs map[string][]byte, expected int) {
		res := httptest.NewRecorder()
		r.ServeHTTP(res, deliveryRequest(t, "TEST", rev, docs))
		require.Equal(t, expected, res.Code, res.Body.String())
	}
	put(other, "", files, 403)
	put(admin, "", map[string][]byte{"fake.pdf": xml}, 400)
	put(admin, "", map[string][]byte{"a.xml": xml, "b.xml": xml}, 400)
	store.unavailable = true
	put(admin, "", files, 503)
	store.unavailable = false
	store.badCopy = true
	put(admin, "", files, 503)
	require.Empty(t, store.objects)
	var status string
	require.NoError(t, db.QueryRow("SELECT status FROM sources_invoices WHERE id=1").Scan(&status))
	require.Equal(t, "pending", status)
	store.badCopy = false
	files["original.pdf"] = invoiceTestPDF(false, false)
	files["original.ofd"] = invoiceTestOFD(t, ofdTestEntry{name: "OFD.xml", body: "<OFD><DocBody><DocRoot>Document.xml</DocRoot></DocBody></OFD>"}, ofdTestEntry{name: "Document.xml", body: "<Document/>"})
	put(admin, "", files, 200)
	require.Len(t, store.objects, 6)
	put(admin, "", files, 409)
	require.Len(t, store.objects, 6)
	var list struct {
		Items []struct {
			Status      string
			Attachments []struct {
				ID     int64
				Format string
				Size   int
			}
		}
	}
	call(t, user, "GET", "/invoices", nil, 200, &list)
	require.Equal(t, "issued", list.Items[0].Status)
	require.Len(t, list.Items[0].Attachments, 3)
	require.Contains(t, request(user, "GET", "/invoices?invoice_id=1", nil).Body.String(), "TEST")
	require.NotContains(t, request(other, "GET", "/invoices?invoice_id=1", nil).Body.String(), "TEST")
	require.Equal(t, 400, request(other, "GET", "/invoices?invoice_id=-1", nil).Code)
	body := request(user, "GET", "/invoices", nil).Body.String()
	for _, s := range []string{"object_id", "storage_prefix", "company.xml", "sha256", "invoice-files"} {
		require.NotContains(t, body, s)
	}
	var id int64
	for _, item := range list.Items[0].Attachments {
		if item.Format == "xml" {
			id = item.ID
			require.Equal(t, len(xml), item.Size)
		}
	}
	require.Positive(t, id)
	path := fmt.Sprintf("/invoices/1/attachments/%d", id)
	require.Equal(t, 404, request(other, "GET", path, nil).Code)
	require.Equal(t, 404, request(user, "GET", strings.Replace(path, "/1/", "/2/", 1), nil).Code)
	store.corruptOriginal = true
	res := request(user, "GET", path, nil)
	require.Equal(t, 200, res.Code)
	require.Equal(t, xml, res.Body.Bytes())
	require.Contains(t, res.Header().Get("Content-Disposition"), "attachment")
	require.Equal(t, xml, request(admin, "GET", "/admin"+path, nil).Body.Bytes())
	store.corruptOriginal = false
	var revision string
	require.NoError(t, db.QueryRow("SELECT string_agg(id::text,',' ORDER BY id) FROM sources_invoice_attachments WHERE replaced_at IS NULL AND published_at IS NOT NULL").Scan(&revision))
	first := deliveryRequest(t, "TEST", revision, map[string][]byte{"a.xml": []byte("<Invoice>first</Invoice>")})
	second := deliveryRequest(t, "TEST", revision, map[string][]byte{"b.xml": []byte("<Invoice>second</Invoice>")})
	results := make(chan int, 2)
	for _, r := range []*http.Request{first, second} {
		go func() { w := httptest.NewRecorder(); admin.ServeHTTP(w, r); results <- w.Code }()
	}
	require.ElementsMatch(t, []int{200, 409}, []int{<-results, <-results})
	require.Equal(t, 404, request(user, "GET", path, nil).Code)
	require.Len(t, store.objects, 8)
	var active, retained, drafts int
	require.NoError(t, db.QueryRow(`SELECT count(*) FILTER (WHERE published_at IS NOT NULL AND replaced_at IS NULL),
 count(*) FILTER(WHERE replaced_at IS NOT NULL), count(*) FILTER (WHERE published_at IS NULL) FROM sources_invoice_attachments`).Scan(&active, &retained, &drafts))
	require.Equal(t, 3, active)
	require.Equal(t, 1, retained)
	require.Zero(t, drafts)
}
