//go:build integration

package sourcestickets

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"sync"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

type ticketTestBucket struct {
	service.BackupObjectStore
	mu          sync.Mutex
	objects     map[string][]byte
	uploads     int
	downloads   int
	unavailable bool
	failDelete  bool
	failAt      int
	cancel      context.CancelFunc
}

func (s *ticketTestBucket) TicketObjectStore(context.Context) (service.BackupObjectStore, string, error) {
	if s.unavailable {
		return nil, "", errors.New("private store unavailable")
	}
	return s, "ticket-images/test", nil
}

func (s *ticketTestBucket) Upload(_ context.Context, key string, body io.Reader, _ string) (int64, error) {
	data, err := io.ReadAll(body)
	if err != nil {
		return 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.objects == nil {
		s.objects = make(map[string][]byte)
	}
	s.objects[key] = data
	s.uploads++
	// A PUT may have persisted the bytes before the connection broke.
	if s.uploads == s.failAt {
		if s.cancel != nil {
			s.cancel()
			return 0, context.Canceled
		}
		return 0, io.ErrUnexpectedEOF
	}
	return int64(len(data)), nil
}

func (s *ticketTestBucket) Download(_ context.Context, key string) (io.ReadCloser, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.downloads++
	data, ok := s.objects[key]
	if !ok {
		return nil, errors.New("missing private image")
	}
	return io.NopCloser(bytes.NewReader(data)), nil
}

func (s *ticketTestBucket) Delete(ctx context.Context, key string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failDelete {
		return io.ErrUnexpectedEOF
	}
	delete(s.objects, key)
	return nil
}

type ticketTestImage struct {
	name, mime string
	data       []byte
}

func ticketTestImages(t *testing.T) []ticketTestImage {
	t.Helper()
	img := image.NewGray(image.Rect(0, 0, 2, 2))
	var p, j, g bytes.Buffer
	require.NoError(t, png.Encode(&p, img))
	require.NoError(t, jpeg.Encode(&j, img, nil))
	require.NoError(t, gif.Encode(&g, img, nil))
	// Synthetic 2x2 lossless WebP. The standard library has no WebP encoder.
	w, err := base64.StdEncoding.DecodeString("UklGRhwAAABXRUJQVlA4TA8AAAAvAUAAAAfQ/4j+ByKi/wEA")
	require.NoError(t, err)
	return []ticketTestImage{
		{"private.png", "image/png", p.Bytes()}, {"private.jpg", "image/jpeg", j.Bytes()},
		{"private.gif", "image/gif", g.Bytes()}, {"private.webp", "image/webp", w},
	}
}

func ticketImageRequest(t *testing.T, path, payload string, files ...ticketTestImage) *http.Request {
	t.Helper()
	var body bytes.Buffer
	m := multipart.NewWriter(&body)
	require.NoError(t, m.WriteField("payload", payload))
	for _, f := range files {
		part, err := m.CreatePart(textproto.MIMEHeader{
			"Content-Disposition": {fmt.Sprintf(`form-data; name="files"; filename="%s"`, f.name)},
			"Content-Type":        {f.mime},
		})
		require.NoError(t, err)
		_, err = part.Write(f.data)
		require.NoError(t, err)
	}
	require.NoError(t, m.Close())
	req := httptest.NewRequest(http.MethodPost, path, &body)
	req.Header.Set("Content-Type", m.FormDataContentType())
	return req
}

func postTicketImages(t *testing.T, r http.Handler, path, payload string, files ...ticketTestImage) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, ticketImageRequest(t, path, payload, files...))
	return rec
}

func requireTicketImageError(t *testing.T, rec *httptest.ResponseRecorder, status int, reason string) {
	t.Helper()
	require.Equal(t, status, rec.Code, rec.Body.String())
	var reply struct {
		Code   int
		Reason string
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &reply))
	require.Equal(t, status, reply.Code)
	require.Equal(t, reason, reply.Reason)
}

func requireTicketImageSuccess[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var reply struct {
		Code int
		Data *T
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &reply))
	require.Zero(t, reply.Code)
	require.NotNil(t, reply.Data)
	return *reply.Data
}

// Read the public wire format independently of the handler's attachment type.
type ticketImageDetail struct {
	ticket
	Contact    string `json:"contact"`
	OccurredAt string `json:"occurred_at"`
	Model      string `json:"model"`
	RequestID  string `json:"request_id"`
	ErrorCode  string `json:"error_code"`
	OrderNo    string `json:"order_no"`
	Messages   []struct {
		ID          int64
		Body        string
		IsStaff     bool `json:"is_staff"`
		Internal    bool
		Attachments []json.RawMessage
	}
}

func TestTicketModesPostgres(t *testing.T) {
	db := ticketDatabase(t)
	store := &ticketTestBucket{}
	h := New(db, store)
	owner, other := routes(h, 1, domain.RoleUser), routes(h, 2, domain.RoleUser)
	admin := routes(h, 3, domain.RoleAdmin)
	const payload = `{"title":"合成主题","category":"other","body":"合成内容"}`
	_, err := db.Exec("INSERT INTO settings (key, value) VALUES ('invoice_mode', 'disabled')")
	require.NoError(t, err)
	first := call[ticket](t, owner, "POST", "/tickets", payload)
	path := fmt.Sprintf("/tickets/%d", first.ID)

	_, err = db.Exec("INSERT INTO settings (key, value) VALUES ('ticket_mode', 'paused')")
	require.NoError(t, err)
	image := ticketTestImages(t)[0]
	requireTicketImageError(t, postTicketImages(t, other, "/tickets", payload, image), 403, "TICKET_PAUSED")
	require.Zero(t, store.uploads)
	requireTicketImageSuccess[struct{}](t, postTicketImages(t, owner, path+"/messages", `{"body":"补充"}`, image))
	call[struct{}](t, owner, "POST", path+"/read", "")
	call[struct{}](t, owner, "PATCH", path, `{"status":"closed"}`)
	call[struct{}](t, owner, "PATCH", path, `{"status":"open"}`)
	require.EqualValues(t, 1, call[ticketPage](t, owner, "GET", "/tickets", "").Quota.Used)
	detail := call[ticketDetail](t, owner, "GET", path, "")
	require.Len(t, detail.Messages, 2)
	require.Len(t, detail.Messages[1].Attachments, 1)
	file := fmt.Sprintf("%s/attachments/%d", path, detail.Messages[1].Attachments[0].ID)
	require.Equal(t, image.data, request(owner, "GET", file, "").Body.Bytes())
	require.Equal(t, 404, request(other, "GET", file, "").Code)
	require.Equal(t, 403, request(owner, "POST", path+"/messages", `{"body":"补充","internal":true}`).Code)

	_, err = db.Exec("UPDATE settings SET value='disabled' WHERE key='ticket_mode'")
	require.NoError(t, err)
	before := store.downloads
	requireTicketImageError(t, request(owner, "GET", file, ""), 403, "TICKET_DISABLED")
	require.Equal(t, before, store.downloads)
	require.Equal(t, 403, request(owner, "GET", "/admin"+file, "").Code)
	require.Equal(t, image.data, request(admin, "GET", "/admin"+file, "").Body.Bytes())
	call[struct{}](t, admin, "POST", "/admin"+path+"/messages", `{"body":"公开回复"}`)

	_, err = db.Exec("UPDATE settings SET value='enabled' WHERE key='ticket_mode'")
	require.NoError(t, err)
	require.Len(t, call[ticketDetail](t, owner, "GET", path, "").Messages, 3)
	call[ticket](t, other, "POST", "/tickets", payload)
}

func TestTicketAttachmentsPostgres(t *testing.T) {
	db := ticketDatabase(t)
	store := &ticketTestBucket{}
	h := New(db, store)
	owner, other := routes(h, 1, domain.RoleUser), routes(h, 2, domain.RoleUser)
	admin, guest := routes(h, 3, domain.RoleAdmin), routes(h, 0, "")
	files := ticketTestImages(t)
	const marker = "TailMarker"
	body := strings.Repeat("图", 10000-len(marker)) + marker
	payload := fmt.Sprintf(`{"title":"合成主题","category":"api","body":%q,"client_id":%q,
		"contact":"contactMarker","occurred_at":"2024-02-29T00:01","model":"test-model",
		"request_id":"requestMarker","error_code":"TEST_ERROR"}`, body, uuid.NewString())
	first := requireTicketImageSuccess[ticket](t, postTicketImages(t, owner, "/tickets", payload, files...))
	require.Positive(t, first.ID)
	require.Equal(t, "合成主题", first.Title)
	require.Equal(t, "api", first.Category)
	path := fmt.Sprintf("/tickets/%d", first.ID)

	// Search beyond the old 2,000-character boundary without returning private details.
	for _, view := range []struct {
		router http.Handler
		root   string
	}{{owner, "/tickets"}, {admin, "/admin/tickets"}} {
		page := call[struct{ Items []map[string]json.RawMessage }](t, view.router, "GET", view.root+"?q=tailmarker", "")
		require.Len(t, page.Items, 1)
		require.Equal(t, fmt.Sprint(first.ID), string(page.Items[0]["id"]))
		for _, key := range []string{"contact", "occurred_at", "model", "request_id", "error_code", "order_no", "messages", "attachments", "client_id"} {
			require.NotContains(t, page.Items[0], key)
		}
	}
	require.Zero(t, call[ticketPage](t, other, "GET", "/tickets?q=tailmarker", "").Total)
	require.Equal(t, http.StatusNotFound, request(other, "GET", path, "").Code)

	// client_id is optional even with images. Public replies still require text.
	userReply := strings.Repeat("补", 2000)
	requireTicketImageSuccess[struct{}](t, postTicketImages(t, owner, path+"/messages", `{"body":"`+userReply+`"}`, files[1]))
	staffReply := fmt.Sprintf(`{"body":"公开答复","internal":false,"client_id":%q}`, uuid.NewString())
	for range 2 {
		requireTicketImageSuccess[struct{}](t, postTicketImages(t, admin, "/admin"+path+"/messages", staffReply, files[0]))
	}
	detail := call[ticketImageDetail](t, owner, "GET", path, "")
	inbox := call[ticketImageDetail](t, admin, "GET", "/admin"+path, "")
	require.Equal(t, "waiting", detail.Status)
	require.True(t, detail.Unread)
	require.False(t, inbox.Unread)
	require.Equal(t, detail.Messages, inbox.Messages)
	require.Len(t, detail.Messages, 3)
	for _, d := range []ticketImageDetail{detail, inbox} {
		require.Equal(t, "contactMarker", d.Contact)
		require.Equal(t, "2024-02-29T00:01", d.OccurredAt)
		require.Equal(t, "test-model", d.Model)
		require.Equal(t, "requestMarker", d.RequestID)
		require.Equal(t, "TEST_ERROR", d.ErrorCode)
		require.Empty(t, d.OrderNo)
	}

	var staffImage string
	for i, expected := range [][]ticketTestImage{files, {files[1]}, {files[0]}} {
		msg := detail.Messages[i]
		require.Equal(t, []string{body, userReply, "公开答复"}[i], msg.Body)
		require.Equal(t, i == 2, msg.IsStaff)
		require.False(t, msg.Internal)
		require.Len(t, msg.Attachments, len(expected))
		for j, f := range expected {
			var meta struct{ ID int64 }
			require.NoError(t, json.Unmarshal(msg.Attachments[j], &meta))
			require.Positive(t, meta.ID)
			require.JSONEq(t, fmt.Sprintf(`{"id":%d,"content_type":%q,"size":%d}`, meta.ID, f.mime, len(f.data)), string(msg.Attachments[j]))
			imagePath := fmt.Sprintf("%s/attachments/%d", path, meta.ID)
			for _, rec := range []*httptest.ResponseRecorder{
				request(owner, "GET", imagePath, ""), request(admin, "GET", "/admin"+imagePath, ""),
			} {
				require.Equal(t, http.StatusOK, rec.Code)
				require.Equal(t, f.mime, rec.Header().Get("Content-Type"))
				require.Contains(t, rec.Header().Get("Cache-Control"), "no-store")
				require.Equal(t, f.data, rec.Body.Bytes())
			}
			if msg.IsStaff {
				staffImage = imagePath
			}
		}
	}
	require.Equal(t, int64(1), call[ticketPage](t, owner, "GET", "/tickets", "").Quota.Used)

	second := call[ticket](t, other, "POST", "/tickets", `{"title":"另一主题","category":"other","body":"合成内容"}`)
	wrongTicket := strings.Replace(staffImage, path, fmt.Sprintf("/tickets/%d", second.ID), 1)
	before := store.downloads
	require.Equal(t, 401, request(guest, "GET", staffImage, "").Code)
	require.Equal(t, 401, request(guest, "GET", "/admin"+staffImage, "").Code)
	require.Equal(t, 403, request(owner, "GET", "/admin"+staffImage, "").Code)
	require.Equal(t, 404, request(other, "GET", staffImage, "").Code)
	require.Equal(t, 404, request(other, "GET", wrongTicket, "").Code)
	require.Equal(t, 404, request(admin, "GET", "/admin"+wrongTicket, "").Code)

	// Simulate an existing image whose parent message is no longer public.
	_, err := db.Exec("UPDATE sources_ticket_messages SET internal = TRUE WHERE id = $1", detail.Messages[2].ID)
	require.NoError(t, err)
	require.Len(t, call[ticketImageDetail](t, owner, "GET", path, "").Messages, 2)
	require.Equal(t, 404, request(owner, "GET", staffImage, "").Code)
	require.Equal(t, before, store.downloads, "denied reads must never fetch private objects")
}

func TestTicketAttachmentFieldsPostgres(t *testing.T) {
	db := ticketDatabase(t)
	setDailyLimit(t, db, "0")
	store := &ticketTestBucket{unavailable: true}
	h := New(db, store)
	owner, admin := routes(h, 1, domain.RoleUser), routes(h, 3, domain.RoleAdmin)
	long := strings.Repeat("字", 128)
	code := strings.Repeat("码", 64)
	const when = "2024-03-01T23:59"
	// The first 2,000 characters and the overflow must behave as one body,
	// including UTF-8 text longer than 32 KiB and terms spanning the split.
	const seam = "JoinHere"
	body := strings.Repeat("🌱", 1996) + seam + strings.Repeat("🌱", 7996)
	create := func(category, body, extra string) string {
		return fmt.Sprintf(`{"title":"测试","category":%q,"body":%q%s}`, category, body, extra)
	}
	for _, tc := range []struct {
		category, extra string
	}{
		{"api", fmt.Sprintf(`,"contact":%q,"model":%q,"request_id":%q,"error_code":%q`, long, long, long, code)},
		{"billing", fmt.Sprintf(`,"occurred_at":%q,"order_no":%q`, when, long)},
		{"account", `,"contact":"contactMarker"`},
		{"other", ""},
	} {
		created := call[ticket](t, owner, "POST", "/tickets", create(tc.category, body, tc.extra))
		path := fmt.Sprintf("/tickets/%d", created.ID)
		d := call[ticketImageDetail](t, owner, "GET", path, "")
		require.Len(t, d.Messages, 1)
		require.Equal(t, body, d.Messages[0].Body)
		require.Empty(t, d.Messages[0].Attachments)
		switch tc.category {
		case "api":
			require.Equal(t, long, d.Contact)
			require.Equal(t, long, d.Model)
			require.Equal(t, long, d.RequestID)
			require.Equal(t, code, d.ErrorCode)
		case "billing":
			require.Equal(t, when, d.OccurredAt)
			require.Equal(t, long, d.OrderNo)
			require.Equal(t, long, call[ticketImageDetail](t, admin, "GET", "/admin"+path, "").OrderNo)
		case "account":
			require.Equal(t, "contactMarker", d.Contact)
		}
	}
	page := call[ticketPage](t, owner, "GET", "/tickets?q=joinhere", "")
	require.Equal(t, int64(4), page.Total)
	require.Equal(t, page.Total, page.Counts.All)
	require.Equal(t, page.Total, call[ticketPage](t, admin, "GET", "/admin/tickets?q=joinhere", "").Total)

	for _, tc := range []struct {
		category, field, value string
	}{
		{"api", "contact", long + "字"}, {"api", "model", long + "字"},
		{"api", "request_id", long + "字"}, {"api", "error_code", code + "码"},
		{"billing", "order_no", long + "字"},
		{"api", "occurred_at", "2023-02-29T12:00"}, {"billing", "occurred_at", when + "Z"},
		{"api", "order_no", "test"}, {"billing", "model", "test"},
		{"billing", "request_id", "test"}, {"billing", "error_code", "test"},
		{"account", "occurred_at", when}, {"other", "occurred_at", when},
		{"account", "model", "test"}, {"other", "order_no", "test"},
	} {
		payload := create(tc.category, "测试", fmt.Sprintf(`,%q:%q`, tc.field, tc.value))
		require.Equal(t, 400, request(owner, "POST", "/tickets", payload).Code, "%s %s", tc.category, tc.field)
	}
	require.Equal(t, 400, request(owner, "POST", "/tickets", create("other", body+"字", "")).Code)
	require.Equal(t, page.Total, call[ticketPage](t, owner, "GET", "/tickets", "").Quota.Used)
	require.Zero(t, store.uploads)
}

func TestTicketAttachmentValidationPostgres(t *testing.T) {
	db := ticketDatabase(t)
	store := &ticketTestBucket{}
	h := New(db, store)
	user, other, admin := routes(h, 1, domain.RoleUser), routes(h, 2, domain.RoleUser), routes(h, 3, domain.RoleAdmin)
	files := ticketTestImages(t)
	const create = `{"title":"合成主题","category":"other","body":"合成内容"}`
	bad := files[0]
	bad.data = bad.data[:len(bad.data)-1] // PNG signature and dimensions still valid.
	tooBig := files[0]
	tooBig.data = make([]byte, (5<<20)+1)
	copy(tooBig.data, files[0].data)
	for _, tc := range []struct {
		files  []ticketTestImage
		status int
		reason string
	}{
		{[]ticketTestImage{files[1], bad}, 400, "TICKET_IMAGE_INVALID"},
		{append(files, files[0]), 413, "TICKET_IMAGE_LIMIT"},
		{[]ticketTestImage{tooBig}, 413, "TICKET_IMAGE_LIMIT"},
	} {
		requireTicketImageError(t, postTicketImages(t, user, "/tickets", create, tc.files...), tc.status, tc.reason)
	}
	for _, payload := range []string{
		`{"title":"测试","category":"api","body":" ","client_id":"` + uuid.NewString() + `"}`,
		`{"title":"测试","category":"api","body":"测试","client_id":"bad"}`,
		`{"title":"测试","category":"api","body":"` + strings.Repeat("字", 10001) + `"}`,
		`{"title":"测试","category":"api","body":"测试","order_no":"test"}`,
	} {
		require.Equal(t, 400, postTicketImages(t, user, "/tickets", payload, files[0]).Code)
	}
	require.Zero(t, store.uploads)
	require.Zero(t, call[ticketPage](t, user, "GET", "/tickets", "").Quota.Used)

	created := call[ticket](t, user, "POST", "/tickets", create)
	path := fmt.Sprintf("/tickets/%d", created.ID)
	for _, tc := range []struct {
		router     http.Handler
		path, body string
		status     int
	}{
		{user, path, `{"body":" "}`, 400},
		{user, path, `{"body":"` + strings.Repeat("字", 2001) + `"}`, 400},
		{admin, "/admin" + path, `{"body":""}`, 400},
		{admin, "/admin" + path, `{"body":"内部备注","internal":true}`, 400},
		{user, path, `{"body":"内部备注","internal":true}`, 403},
		{other, path, `{"body":"补充"}`, 404},
		{user, "/admin" + path, `{"body":"补充"}`, 403},
	} {
		rec := postTicketImages(t, tc.router, tc.path+"/messages", tc.body, files[0])
		require.Equal(t, tc.status, rec.Code, rec.Body.String())
	}
	call[struct{}](t, user, "PATCH", path, `{"status":"closed"}`)
	require.Equal(t, 409, postTicketImages(t, user, path+"/messages", `{"body":"补充"}`, files[0]).Code)
	require.Len(t, call[ticketImageDetail](t, admin, "GET", "/admin"+path, "").Messages, 1)
	require.Empty(t, store.objects)
}

func TestTicketAttachmentRollbackPostgres(t *testing.T) {
	db := ticketDatabase(t)
	store := &ticketTestBucket{unavailable: true}
	h := New(db, store)
	user, admin := routes(h, 1, domain.RoleUser), routes(h, 3, domain.RoleAdmin)
	files := ticketTestImages(t)[:2]
	payload := fmt.Sprintf(`{"title":"测试","category":"api","body":"合成内容","client_id":%q}`, uuid.NewString())
	create := func() *httptest.ResponseRecorder {
		return postTicketImages(t, user, "/tickets", payload, files...)
	}
	checkState := func(wantTickets, wantMessages, wantFiles int) {
		t.Helper()
		page := call[ticketPage](t, user, "GET", "/tickets", "")
		require.Equal(t, int64(wantTickets), page.Total)
		require.Equal(t, int64(wantTickets), page.Quota.Used)
		var messages, submissions, attachments int
		require.NoError(t, db.QueryRow(`SELECT (SELECT count(*) FROM sources_ticket_messages),
			(SELECT count(*) FROM sources_ticket_submissions), (SELECT count(*) FROM sources_ticket_attachments)`).
			Scan(&messages, &submissions, &attachments))
		require.Equal(t, wantMessages, messages)
		require.Equal(t, wantMessages, submissions)
		require.Equal(t, wantFiles, attachments)
		require.Len(t, store.objects, wantFiles)
	}

	requireTicketImageError(t, create(), 503, "TICKET_STORAGE_UNAVAILABLE")
	checkState(0, 0, 0)
	store.unavailable = false
	store.failAt = 2
	requireTicketImageError(t, create(), 503, "TICKET_STORAGE_UNAVAILABLE")
	require.Equal(t, 2, store.uploads)
	checkState(0, 0, 0)

	// Cancel after the first PUT. Cleanup must outlive the request context.
	req := ticketImageRequest(t, "/tickets", payload, files...)
	ctx, cancel := context.WithCancel(req.Context())
	defer cancel()
	store.failAt, store.cancel = store.uploads+1, cancel
	user.ServeHTTP(httptest.NewRecorder(), req.WithContext(ctx))
	require.ErrorIs(t, ctx.Err(), context.Canceled)
	checkState(0, 0, 0)

	// Reject the binding of staged files after the ticket, message and retry
	// record were written, so a partial rollback cannot pass this check.
	rejectPublish := func(reject bool) {
		t.Helper()
		clause := "ADD CONSTRAINT reject_publish CHECK (message_id IS NULL) NOT VALID"
		if !reject {
			clause = "DROP CONSTRAINT reject_publish"
		}
		_, err := db.Exec("ALTER TABLE sources_ticket_attachments " + clause)
		require.NoError(t, err)
	}
	rejectPublish(true)
	require.Equal(t, 500, create().Code)
	checkState(0, 0, 0)
	rejectPublish(false)
	first := requireTicketImageSuccess[ticket](t, create())
	checkState(1, 1, 2)

	path := fmt.Sprintf("/admin/tickets/%d", first.ID)
	before := call[ticketImageDetail](t, admin, "GET", path, "")
	reply := fmt.Sprintf(`{"body":"公开回复","client_id":%q}`, uuid.NewString())
	send := func() *httptest.ResponseRecorder {
		return postTicketImages(t, admin, path+"/messages", reply, files[0])
	}
	rejectPublish(true)
	require.Equal(t, 500, send().Code)
	checkState(1, 1, 2)
	require.Equal(t, before, call[ticketImageDetail](t, admin, "GET", path, ""))
	rejectPublish(false)
	requireTicketImageSuccess[struct{}](t, send())
	checkState(1, 2, 3)
	require.True(t, call[ticketImageDetail](t, user, "GET", strings.TrimPrefix(path, "/admin"), "").Unread)
}

func TestTicketAttachmentRetryPostgres(t *testing.T) {
	db := ticketDatabase(t)
	store := &ticketTestBucket{}
	user := routes(New(db, store), 1, domain.RoleUser)
	files := ticketTestImages(t)
	key := uuid.NewString()
	payload := fmt.Sprintf(`{"title":"合成主题","category":"api","body":"合成内容","client_id":%q}`, key)

	// Same client_id from overlapping requests must return the same ticket
	// even when only one creation is allowed today.
	start := make(chan struct{})
	results := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		req := ticketImageRequest(t, "/tickets", payload, files[0])
		go func() {
			<-start
			rec := httptest.NewRecorder()
			user.ServeHTTP(rec, req)
			results <- rec
		}()
	}
	close(start)
	a, b := <-results, <-results
	first := requireTicketImageSuccess[ticket](t, a)
	require.Positive(t, first.ID)
	require.Equal(t, first.ID, requireTicketImageSuccess[ticket](t, b).ID)
	require.Len(t, store.objects, 1)

	// A lost response can be retried through a fresh handler after commit.
	user = routes(New(db, store), 1, domain.RoleUser)
	uploads := store.uploads
	retried := requireTicketImageSuccess[ticket](t, postTicketImages(t, user, "/tickets", payload, files[0]))
	require.Equal(t, first.ID, retried.ID)
	require.Equal(t, uploads, store.uploads)
	requireTicketImageError(t, postTicketImages(t, user, "/tickets", payload, files[1]), 409, "TICKET_SUBMISSION_CONFLICT")
	changed := strings.Replace(payload, "合成内容", "另一内容", 1)
	requireTicketImageError(t, postTicketImages(t, user, "/tickets", changed, files[0]), 409, "TICKET_SUBMISSION_CONFLICT")
	requireDailyLimit(t, postTicketImages(t, user, "/tickets", strings.Replace(payload, key, uuid.NewString(), 1), files[0]))

	path := fmt.Sprintf("/tickets/%d", first.ID)
	reply := fmt.Sprintf(`{"body":"追问","client_id":%q}`, uuid.NewString())
	requireTicketImageSuccess[struct{}](t, postTicketImages(t, user, path+"/messages", reply, files[1]))
	admin := routes(New(db, store), 3, domain.RoleAdmin)
	call[struct{}](t, admin, "POST", "/admin"+path+"/read", "")
	before := call[ticketImageDetail](t, admin, "GET", "/admin"+path, "")
	require.False(t, before.Unread)
	require.Len(t, before.Messages, 2)
	requireTicketImageSuccess[struct{}](t, postTicketImages(t, user, path+"/messages", reply, files[1]))
	requireTicketImageError(t, postTicketImages(t, user, path+"/messages", reply, files[2]), 409, "TICKET_SUBMISSION_CONFLICT")
	require.Equal(t, before, call[ticketImageDetail](t, admin, "GET", "/admin"+path, ""))
	require.Len(t, store.objects, 2)
	page := call[ticketPage](t, user, "GET", "/tickets", "")
	require.Equal(t, int64(1), page.Total)
	require.Equal(t, int64(1), page.Quota.Used)

	// The same random UUID from another account cannot replay our receipt.
	other := routes(New(db, store), 2, domain.RoleUser)
	second := requireTicketImageSuccess[ticket](t, postTicketImages(t, other, "/tickets", payload, files[0]))
	require.NotEqual(t, first.ID, second.ID)
	require.Equal(t, int64(2), second.UserID)
}

func TestTicketAttachmentDraftRecoveryPostgres(t *testing.T) {
	db := ticketDatabase(t)
	store := &ticketTestBucket{}
	user := routes(New(db, store), 1, domain.RoleUser)
	files := ticketTestImages(t)
	first := requireTicketImageSuccess[ticket](t, postTicketImages(t, user, "/tickets",
		`{"title":"合成主题","category":"other","body":"合成内容"}`, files[0]))
	path := fmt.Sprintf("/tickets/%d", first.ID)
	reply := fmt.Sprintf(`{"body":"用户补充","client_id":%q}`, uuid.NewString())

	// Simulate losing the connection to storage during both PUT and cleanup.
	store.failAt, store.failDelete = store.uploads+1, true
	before := call[ticketImageDetail](t, user, "GET", path, "")
	requireTicketImageError(t, postTicketImages(t, user, path+"/messages", reply, files[1]), 503, "TICKET_STORAGE_UNAVAILABLE")
	require.Equal(t, before, call[ticketImageDetail](t, user, "GET", path, ""))
	require.Len(t, store.objects, 2)
	var draft, published int64
	require.NoError(t, db.QueryRow(`SELECT id FROM sources_ticket_attachments WHERE message_id IS NULL`).Scan(&draft))
	require.NoError(t, db.QueryRow(`SELECT id FROM sources_ticket_attachments WHERE message_id IS NOT NULL`).Scan(&published))
	draftPath := fmt.Sprintf("%s/attachments/%d", path, draft)
	admin := routes(New(db, store), 3, domain.RoleAdmin)
	require.Equal(t, 404, request(user, "GET", draftPath, "").Code)
	require.Equal(t, 404, request(admin, "GET", "/admin"+draftPath, "").Code)

	// Age both rows to verify a later upload only reaps the orphan.
	_, err := db.Exec(`UPDATE sources_ticket_attachments SET created_at = now() - interval '1 day'`)
	require.NoError(t, err)
	store.failDelete = false
	user = routes(New(db, store), 1, domain.RoleUser)
	requireTicketImageSuccess[struct{}](t, postTicketImages(t, user, path+"/messages", reply, files[1]))
	require.Len(t, store.objects, 2)
	var drafts int
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM sources_ticket_attachments WHERE message_id IS NULL`).Scan(&drafts))
	require.Zero(t, drafts)
	require.Len(t, call[ticketImageDetail](t, user, "GET", path, "").Messages, 2)
	original := fmt.Sprintf("%s/attachments/%d", path, published)
	require.Equal(t, files[0].data, request(user, "GET", original, "").Body.Bytes())

	// Even a same-size corrupted object must never be returned as the original.
	for _, data := range store.objects {
		data[0] ^= 1
	}
	requireTicketImageError(t, request(user, "GET", original, ""), 503, "TICKET_STORAGE_UNAVAILABLE")
}
