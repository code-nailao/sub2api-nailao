//go:build integration

package sourcesinvoices

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/Wei-Shaw/sub2api/internal/payment/proof"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func postgres(t *testing.T) *sql.DB {
	t.Helper()
	db := postgresBeforeHandoff(t)
	migrateInvoiceWorkflow(t, db)
	return db
}

// Start a private Unix-socket-only cluster. Never accept an application DSN.
func postgresBeforeHandoff(t *testing.T) *sql.DB {
	t.Helper()
	bindir, err := exec.Command("pg_config", "--bindir").Output()
	require.NoError(t, err)
	root, err := os.MkdirTemp("", "invoice-pg-")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, os.RemoveAll(root)) })
	data := filepath.Join(root, "data")
	run := func(bin string, args ...string) error {
		cmd := exec.Command(filepath.Join(strings.TrimSpace(string(bindir)), bin), args...)
		cmd.Env = []string{"LC_ALL=C", "HOME=" + root, "PATH=" + os.Getenv("PATH")}
		return cmd.Run()
	}
	require.NoError(t, run("initdb", "-D", data, "-U", "invoice_test", "--auth-local=trust", "--auth-host=reject", "-E", "UTF8", "--no-sync"))
	require.NoError(t, run("pg_ctl", "-D", data, "-l", filepath.Join(root, "invoice-pg.log"), "-o", "-F -k "+root+" -c listen_addresses=''", "-w", "start"))
	t.Cleanup(func() { require.NoError(t, run("pg_ctl", "-D", data, "-m", "fast", "-w", "stop")) })
	t.Setenv("PGPASSFILE", os.DevNull)
	db, err := sql.Open("postgres", "host="+root+" user=invoice_test dbname=postgres sslmode=disable statement_timeout=5000")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	for _, name := range []string{
		"001_init.sql", "004_add_redeem_code_notes.sql", "005_schema_parity.sql", "007_add_user_allowed_groups.sql", "092_payment_orders.sql", "096_payment_provider_instances.sql",
		"102_add_balance_notify_threshold_type.sql", "102_add_out_trade_no_to_payment_orders.sql", "112_add_payment_order_provider_key_snapshot.sql",
		"117_add_payment_order_provider_snapshot.sql", "160_add_user_frozen_balance.sql", "184_auth_cache_invalidation_outbox.sql", "241_add_payment_order_bonus_amount.sql",
		"243_payment_verified_receipts.sql", "281_sources_invoices.sql", "281_sources_invoices.sql",
		"282_sources_invoice_credits.sql", "283_sources_admin_deposits.sql", "284_sources_invoice_attachments.sql",
		"288_sources_invoice_terms.sql", "288_sources_invoice_terms.sql",
		"289_sources_invoice_fees.sql", "289_sources_invoice_fees.sql",
		"290_sources_invoice_order_parts.sql", "290_sources_invoice_order_parts.sql",
		"291_sources_invoice_split_reviews.sql", "291_sources_invoice_split_reviews.sql",
	} {
		raw, err := migrations.FS.ReadFile(name)
		require.NoError(t, err)
		execSQL(t, db, string(raw))
	}
	return db
}

func migrateInvoiceWorkflow(t *testing.T, db *sql.DB) {
	t.Helper()
	for _, name := range []string{
		"295_sources_invoice_handoff.sql", "295_sources_invoice_handoff.sql",
		"296_sources_invoice_rework.sql", "296_sources_invoice_rework.sql",
		"297_sources_invoice_pictures.sql", "297_sources_invoice_pictures.sql",
		"298_sources_invoice_picture_size_contract.sql", "298_sources_invoice_picture_size_contract.sql",
	} {
		raw, err := migrations.FS.ReadFile(name)
		require.NoError(t, err)
		execSQL(t, db, string(raw))
	}
}

func execSQL(t *testing.T, db *sql.DB, q string) {
	t.Helper()
	_, err := db.Exec(q)
	require.NoError(t, err)
}

func call(t *testing.T, r http.Handler, method, path string, body any, code int, out any) {
	t.Helper()
	res := request(r, method, path, body)
	require.Equal(t, code, res.Code)
	require.NotContains(t, res.Body.String(), "PRIVATE-REF")
	require.NotContains(t, res.Body.String(), "provider_snapshot")
	require.NotContains(t, res.Body.String(), "credit_ref")
	require.NotContains(t, res.Body.String(), "transaction_hash")
	var reply struct {
		Code int
		Data json.RawMessage
	}
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &reply))
	if code == http.StatusOK {
		require.Zero(t, reply.Code)
	}
	if out != nil {
		require.NoError(t, json.Unmarshal(reply.Data, out))
	}
}

type orderResult struct {
	Total int
	Items []struct {
		ID               int64
		OrderNo          string `json:"order_no"`
		PaidCents        int64  `json:"paid_cents"`
		Bonus            float64
		Currency, Reason string
		Eligible         bool
		CreatedAt        time.Time `json:"created_at"`
	}
}
type invoiceResult struct {
	Total int
	Items []struct {
		ID                                  int64
		Header                              header
		Amount                              int64   `json:"amount_cents"`
		IDs                                 []int64 `json:"order_ids"`
		Status, Email, Note, Reason, Number string
		CreatedAt                           time.Time `json:"created_at"`
	}
}

func seed(t *testing.T, db *sql.DB) {
	t.Helper()
	execSQL(t, db, `INSERT INTO users(email,password_hash,role) VALUES
        ('buyer-a','','user'),('buyer-b','','user'),('reviewer','','admin');
        INSERT INTO payment_orders
        (user_id,amount,pay_amount,bonus_amount,out_trade_no,payment_trade_no,payment_type,
        provider_key,provider_snapshot,status,paid_at,completed_at,expires_at)
        SELECT CASE WHEN n=2 THEN 2 ELSE 1 END,12,7.19,2,'PAY-'||n,'TRADE-'||n,'wxpay',
        'wxpay','{"currency":"CNY"}','COMPLETED',now(),now(),now() FROM generate_series(1,19) AS n;
        UPDATE payment_orders SET status='REFUND_PENDING' WHERE id=3;
        UPDATE payment_orders SET refund_amount=1 WHERE id=4;
        UPDATE payment_orders SET status='PAID' WHERE id=5;
        UPDATE payment_orders SET order_type='subscription' WHERE id=6;
        UPDATE payment_orders SET provider_snapshot=NULL WHERE id=7;
        UPDATE payment_orders SET provider_key='bepusdt',payment_type='usdt_bsc' WHERE id=8;
        UPDATE payment_orders SET provider_snapshot='{"currency":"USD"}' WHERE id=9;
        UPDATE payment_orders SET provider_key='unknown' WHERE id=10;
        UPDATE payment_orders SET amount=bonus_amount WHERE id=11;
        UPDATE payment_orders SET provider_snapshot='{"currency":"CNY","recharge_pricing":{"currency":"USD"}}' WHERE id=12;
        UPDATE payment_orders SET provider_key='easypay',provider_snapshot=NULL WHERE id=13;
        INSERT INTO payment_receipts (order_id,namespace,trade_id,provider_key,payment_type,currency,amount,evidence)
            VALUES (13,'test','TRADE-13','easypay','wxpay','CNY','7.19','{"order_id":"PAY-13"}');
        UPDATE payment_orders SET provider_key='alipay',payment_type='alipay',
            provider_snapshot='{"recharge_pricing":{"currency":"CNY"}}' WHERE id=14;
        UPDATE payment_orders SET provider_key='easypay' WHERE id=15;
        UPDATE payment_orders SET refund_at=now() WHERE id=16;
        UPDATE payment_orders SET payment_trade_no='' WHERE id=17;
        UPDATE payment_orders SET provider_snapshot='{"currency":"CNY","provider_key":"alipay"}' WHERE id=18;
        UPDATE payment_orders SET refund_reason='test' WHERE id=19;
        INSERT INTO sources_invoice_credits
            (user_id,adjustment_id,source,paid_cents,principal_cents,bonus_cents,reference,admin_id)
        VALUES (1,1,'transfer',345,500,5,'PRIVATE-REF-A',3),(2,2,'transfer',345,500,5,'PRIVATE-REF-B',3),
               (1,3,'u',345,500,5,'PRIVATE-REF-C',3),(1,4,'gift',0,0,5,'PRIVATE-REF-D',3);
        INSERT INTO sources_admin_deposits
            (user_id,adjustment_id,principal_cents,bonus_cents,credit_ref,admin_id)
        VALUES (1,5,301,87,gen_random_uuid(),3),(1,6,0,83,gen_random_uuid(),3),
               (2,7,410,0,gen_random_uuid(),3),(1,8,450,0,gen_random_uuid(),3)`)
}

func TestInvoiceModesPostgres(t *testing.T) {
	db := postgres(t)
	seed(t, db)
	h := NewWithStorage(db, &attachmentBucket{objects: map[string][]byte{}})
	user, other := routes(h, 1, domain.RoleUser), routes(h, 2, domain.RoleUser)
	admin := routes(h, 3, domain.RoleAdmin)
	setInitialInvoiceMinimum(t, admin, 0)
	execSQL(t, db, "INSERT INTO settings (key, value) VALUES ('ticket_mode', 'disabled')")
	var saved header
	call(t, user, "POST", "/invoices/headers", header{Kind: "person", Name: "测试"}, 200, &saved)
	apply := application{HeaderID: saved.ID, OrderIDs: []int64{1}, Email: "test@example.invalid"}
	call(t, user, "POST", "/invoices", apply, 200, nil)

	execSQL(t, db, "INSERT INTO settings (key, value) VALUES ('invoice_mode', 'disabled')")
	call(t, user, "GET", "/invoices", nil, 403, nil)
	call(t, admin, "GET", "/admin/invoices", nil, 200, nil)
	xml := []byte("<Invoice/>")
	rec := httptest.NewRecorder()
	admin.ServeHTTP(rec, deliveryRequest(t, "TEST", "", map[string][]byte{"test.xml": xml}))
	require.Equal(t, 200, rec.Code)
	var id int64
	require.NoError(t, db.QueryRow("SELECT id FROM sources_invoice_attachments WHERE invoice_id=1").Scan(&id))
	file := "/invoices/1/attachments/" + strconv.FormatInt(id, 10)
	require.Equal(t, 403, request(user, "GET", file, nil).Code)
	require.Equal(t, 403, request(user, "GET", "/admin"+file, nil).Code)
	require.Equal(t, xml, request(admin, "GET", "/admin"+file, nil).Body.Bytes())

	execSQL(t, db, "UPDATE settings SET value='paused' WHERE key='invoice_mode'")
	var history invoiceResult
	call(t, user, "GET", "/invoices?invoice_id=1", nil, 200, &history)
	require.Len(t, history.Items, 1)
	require.Equal(t, "issued", history.Items[0].Status)
	require.Equal(t, xml, request(user, "GET", file, nil).Body.Bytes())
	require.Equal(t, 404, request(other, "GET", file, nil).Code)
	call(t, user, "GET", "/invoices/orders", nil, 200, nil)
	call(t, user, "POST", "/invoices", apply, 403, nil)
	headerPath := "/invoices/headers/" + strconv.FormatInt(saved.ID, 10)
	call(t, user, "DELETE", headerPath, nil, 403, nil)
	var headers []header
	call(t, user, "GET", "/invoices/headers", nil, 200, &headers)
	require.Equal(t, []header{saved}, headers)

	execSQL(t, db, "UPDATE settings SET value='enabled' WHERE key='invoice_mode'")
	call(t, user, "POST", "/invoices", apply, 409, nil) // Issued orders remain claimed.
	call(t, user, "DELETE", headerPath, nil, 200, nil)
}

func TestInvoiceHeaderOptionalEmail(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := postgres(t)
	seed(t, db)
	setInitialInvoiceMinimum(t, routes(New(db), 3, domain.RoleAdmin), 0)
	user := routes(New(db), 1, domain.RoleUser)
	const path = "/invoices/headers"
	company := header{Kind: "company", Name: "企业抬头", Tax: strings.Repeat("B", 18), Email: "  "}
	var saved header
	call(t, user, "POST", path, company, 200, &saved)
	require.Empty(t, saved.Email)
	item := path + "/" + strconv.FormatInt(saved.ID, 10)
	company.Email = "invalid"
	call(t, user, "PUT", item, company, 400, nil)
	company.Email = "buyer@example.invalid"
	call(t, user, "PUT", item, company, 200, &saved)
	require.Equal(t, company.Email, saved.Email)
	company.Email = ""
	call(t, user, "PUT", item, company, 200, &saved)
	require.Empty(t, saved.Email)
	call(t, user, "POST", "/invoices", application{HeaderID: saved.ID, OrderIDs: []int64{1}, Email: "invalid"}, 400, nil)
	call(t, user, "POST", "/invoices", application{HeaderID: saved.ID, OrderIDs: []int64{1}}, 200, nil)
	call(t, user, "POST", path, header{Kind: "person", Name: "个人抬头"}, 200, nil)
}

func TestInvoicePostgres(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := postgres(t)
	seed(t, db)
	h := New(db)
	user, other, admin := routes(h, 1, domain.RoleUser), routes(h, 2, domain.RoleUser), routes(h, 3, domain.RoleAdmin)
	setInitialInvoiceMinimum(t, admin, 0)
	const headers = "/invoices/headers"
	const orders = "/invoices/orders"
	const mine = "/invoices"
	const all = "/admin/invoices"
	buyer := header{Kind: "person", Name: "个人抬头", Email: "owner@example.invalid"}
	company := header{Kind: "company", Name: "企业抬头", Tax: strings.Repeat("A", 18), Email: buyer.Email, Default: true}
	var first, second header
	call(t, user, "POST", headers, buyer, 200, &first)
	require.True(t, first.Default)
	call(t, user, "POST", headers, buyer, 409, nil)
	call(t, user, "POST", headers, company, 200, &second)
	require.True(t, second.Default)
	companyPath := headers + "/" + strconv.FormatInt(second.ID, 10)
	call(t, other, "PUT", companyPath, buyer, 404, nil)
	call(t, other, "DELETE", companyPath, nil, 404, nil)
	var stored []header
	call(t, user, "GET", headers, nil, 200, &stored)
	require.Len(t, stored, 2)
	require.Equal(t, second, stored[0])
	require.False(t, stored[1].Default)
	var result orderResult
	call(t, user, "GET", orders+"?page_size=50", nil, 200, &result)
	expected := map[int64]string{1: "", 3: "refund", 4: "refund", 5: "unpaid", 6: "unavailable", 7: "currency",
		8: "currency", 9: "currency", 10: "unavailable", 11: "unavailable", 12: "currency", 13: "", 14: "",
		15: "unavailable", 16: "refund", 17: "unavailable", 18: "unavailable", 19: "refund",
		-1: "", -3: "", -4: "unavailable", -5: "", -6: "unavailable", -8: ""}
	require.Equal(t, len(expected), result.Total)
	require.Len(t, result.Items, len(expected))
	for _, item := range result.Items {
		require.Contains(t, expected, item.ID)
		require.Equal(t, expected[item.ID], item.Reason)
		require.Equal(t, item.Reason == "", item.Eligible)
		require.False(t, item.CreatedAt.IsZero())
		if item.Eligible {
			require.Equal(t, "CNY", item.Currency)
		}
		switch item.ID {
		case -1:
			require.Equal(t, "TR-1", item.OrderNo)
			require.EqualValues(t, 345, item.PaidCents)
			require.Equal(t, 0.05, item.Bonus)
		case -3:
			require.Equal(t, "CR-3", item.OrderNo)
			require.EqualValues(t, 500, item.PaidCents)
			require.Equal(t, 0.05, item.Bonus)
		case -5:
			require.Equal(t, "AD-5", item.OrderNo)
			require.EqualValues(t, 301, item.PaidCents)
			require.Equal(t, 0.87, item.Bonus)
		case -6:
			require.Zero(t, item.PaidCents)
			require.Equal(t, 0.83, item.Bonus)
		case -8:
			require.EqualValues(t, 450, item.PaidCents)
			require.Zero(t, item.Bonus)
		}
	}
	call(t, user, "GET", orders+"?eligible=true&page_size=1&page=10", nil, 200, &result)
	require.Equal(t, 7, result.Total)
	require.Empty(t, result.Items)
	call(t, user, "GET", orders+"?q=tr-", nil, 200, &result)
	require.Equal(t, 1, result.Total)
	call(t, user, "GET", orders+"?q=PRIVATE-REF", nil, 200, &result)
	require.Zero(t, result.Total)

	a := application{HeaderID: second.ID, Email: "apply@example.invalid", Note: "备注"}
	for _, invalid := range []int64{2, -2, -4, -6, -7, -999, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 15, 16, 17, 18, 19, 999} {
		a.OrderIDs = []int64{1, invalid}
		call(t, user, "POST", mine, a, 409, nil)
	}
	a.OrderIDs = []int64{1, -1, 1, -1, -3, -5, -5, -8}
	call(t, other, "POST", mine, a, 404, nil)
	call(t, user, "POST", mine, a, 200, nil)
	call(t, user, "POST", mine, a, 409, nil)
	call(t, user, "GET", orders+"?q=TR-1", nil, 200, &result)
	require.Equal(t, "occupied", result.Items[0].Reason)
	edited := second
	edited.Name = "变更抬头"
	call(t, user, "PUT", companyPath, edited, 200, nil)
	call(t, user, "DELETE", companyPath, nil, 200, nil)
	call(t, user, "GET", headers, nil, 200, &stored)
	require.Equal(t, []header{first}, stored)
	var invoices invoiceResult
	call(t, other, "GET", mine, nil, 200, &invoices)
	require.Zero(t, invoices.Total)
	call(t, admin, "GET", all+"?status=pending&q=tr-1", nil, 200, &invoices)
	require.Equal(t, 1, invoices.Total)
	inv := invoices.Items[0]
	require.Equal(t, second, inv.Header)
	require.EqualValues(t, 1064+500+301+450, inv.Amount)
	require.Equal(t, a.Email, inv.Email)
	require.Equal(t, a.Note, inv.Note)
	require.ElementsMatch(t, []int64{1, -1, -3, -5, -8}, inv.IDs)
	require.False(t, inv.CreatedAt.IsZero())
	reject := decision{Status: "rejected", Reason: "请更正"}
	issue := decision{Status: "issued", Number: "OFFLINE-A"}
	path := all + "/" + strconv.FormatInt(inv.ID, 10)
	call(t, admin, "PATCH", path, reject, 200, nil)
	call(t, admin, "PATCH", path, issue, 409, nil)
	call(t, user, "GET", mine+"?status=rejected", nil, 200, &invoices)
	require.Equal(t, reject.Reason, invoices.Items[0].Reason)
	require.ElementsMatch(t, inv.IDs, invoices.Items[0].IDs)
	a.HeaderID = first.ID
	call(t, user, "POST", mine, a, 200, nil)
	call(t, user, "GET", mine+"?status=pending", nil, 200, &invoices)
	path = all + "/" + strconv.FormatInt(invoices.Items[0].ID, 10)
	execSQL(t, db, `UPDATE sources_admin_deposits SET principal_cents=principal_cents+1 WHERE id=5`)
	call(t, admin, "PATCH", path, issue, 409, nil)
	execSQL(t, db, `UPDATE sources_admin_deposits SET principal_cents=principal_cents-1 WHERE id=5;
        UPDATE sources_invoice_credits SET paid_cents=paid_cents+1 WHERE id=1`)
	call(t, admin, "PATCH", path, issue, 409, nil)
	execSQL(t, db, `UPDATE sources_invoice_credits SET paid_cents=paid_cents-1,source='u' WHERE id=1`)
	call(t, admin, "PATCH", path, issue, 409, nil)
	execSQL(t, db, `UPDATE sources_invoice_credits SET source='transfer' WHERE id=1;
        UPDATE payment_orders SET status='REFUND_REQUESTED' WHERE id=1`)
	call(t, admin, "PATCH", path, issue, 409, nil)
	execSQL(t, db, `UPDATE payment_orders SET status='COMPLETED' WHERE id=1`)
	call(t, admin, "PATCH", path, issue, 200, nil)
	call(t, admin, "PATCH", path, reject, 409, nil)
	call(t, user, "POST", mine, a, 409, nil)
	call(t, user, "GET", mine+"?q=offline-a", nil, 200, &invoices)
	require.Equal(t, "issued", invoices.Items[0].Status)
	require.Equal(t, issue.Number, invoices.Items[0].Number)
	call(t, user, "GET", orders+"?q=TR-1", nil, 200, &result)
	require.Equal(t, "issued", result.Items[0].Reason)
	// A failed commit must not leave either an application or an occupied line.
	execSQL(t, db, `CREATE FUNCTION invoice_test_fail() RETURNS TRIGGER LANGUAGE plpgsql AS $$
        BEGIN RAISE EXCEPTION 'PRIVATE-REF'; END $$;
        CREATE CONSTRAINT TRIGGER invoice_test_failure AFTER INSERT ON sources_invoices
        DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN (NEW.note='reject-commit')
        EXECUTE FUNCTION invoice_test_fail()`)
	a.OrderIDs = []int64{13}
	a.Note = "reject-commit"
	call(t, user, "POST", mine, a, 500, nil)
	call(t, user, "GET", mine+"?status=pending", nil, 200, &invoices)
	require.Zero(t, invoices.Total)
	a.Note = ""
	call(t, user, "POST", mine, a, 200, nil)
	call(t, user, "GET", mine+"?status=pending", nil, 200, &invoices)
	require.Equal(t, 1, invoices.Total)
	path = all + "/" + strconv.FormatInt(invoices.Items[0].ID, 10)
	call(t, admin, "PATCH", path, issue, 409, nil)
	call(t, admin, "PATCH", path, reject, 200, nil)

	var otherHeader header
	call(t, other, "POST", headers, buyer, 200, &otherHeader)
	a.HeaderID = otherHeader.ID
	a.OrderIDs = []int64{-2}
	call(t, other, "POST", mine, a, 200, nil)
	call(t, other, "GET", mine, nil, 200, &invoices)
	require.Equal(t, 1, invoices.Total)
	require.EqualValues(t, 345, invoices.Items[0].Amount)
	require.Equal(t, a.OrderIDs, invoices.Items[0].IDs)
	path = all + "/" + strconv.FormatInt(invoices.Items[0].ID, 10)
	call(t, admin, "PATCH", path, decision{Status: "issued", Number: "OFFLINE-C"}, 200, nil)
	call(t, user, "GET", mine+"?q=OFFLINE-C", nil, 200, &invoices)
	require.Zero(t, invoices.Total)
	// Simulate a stale writer duplicating a deposit after it was invoiced.
	// Neither the duplicate nor a separate conflicting pair may be claimed.
	execSQL(t, db, `INSERT INTO sources_invoice_credits
        (user_id,adjustment_id,source,paid_cents,principal_cents,bonus_cents,reference,admin_id)
        VALUES (1,5,'transfer',384,384,4,'PRIVATE-REF-E',3),(1,9,'u',1,99,1,'PRIVATE-REF-F',3);
        INSERT INTO sources_admin_deposits
        (user_id,adjustment_id,principal_cents,bonus_cents,credit_ref,admin_id)
        VALUES (1,9,100,0,gen_random_uuid(),3)`)
	for _, id := range []int64{-9, -10, -11} {
		call(t, user, "POST", mine, application{HeaderID: first.ID, Email: buyer.Email, OrderIDs: []int64{id}}, 409, nil)
	}
	var untouched bool
	require.NoError(t, db.QueryRow(`SELECT bool_and(balance=0) FROM users`).Scan(&untouched))
	require.True(t, untouched)
}

func TestInvoiceConcurrentClaims(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := postgres(t)
	seed(t, db)
	h := New(db)
	user := routes(h, 1, domain.RoleUser)
	admin := routes(h, 3, domain.RoleAdmin)
	setInitialInvoiceMinimum(t, admin, 0)
	buyer := header{Kind: "person", Name: "测试抬头", Email: "owner@example.invalid"}
	const headers = "/invoices/headers"
	race := func(action func(int) int) []int {
		start := make(chan struct{})
		result := make(chan int, 2)
		for i := range 2 {
			go func() { <-start; result <- action(i) }()
		}
		close(start)
		return []int{<-result, <-result}
	}
	require.Equal(t, []int{200, 200}, race(func(i int) int {
		v := buyer
		v.Name += strconv.Itoa(i)
		return request(user, "POST", headers, v).Code
	}))
	var saved []header
	call(t, user, "GET", headers, nil, 200, &saved)
	require.Len(t, saved, 2)
	require.True(t, saved[0].Default)
	require.False(t, saved[1].Default)
	a := application{HeaderID: saved[0].ID, Email: buyer.Email}
	// A concurrent refund may commit between the initial request and the lock grant.
	refund, err := db.Begin()
	require.NoError(t, err)
	defer func() { _ = refund.Rollback() }()
	_, err = refund.Exec("UPDATE payment_orders SET status='REFUNDING' WHERE id=1")
	require.NoError(t, err)
	done := make(chan int, 1)
	go func(v application) {
		v.OrderIDs = []int64{1, -1}
		done <- request(user, "POST", "/invoices", v).Code
	}(a)
	require.Eventually(t, func() bool {
		var waiting bool
		err := db.QueryRow("SELECT EXISTS (SELECT 1 FROM pg_locks WHERE NOT granted)").Scan(&waiting)
		return err == nil && waiting
	}, 2*time.Second, 10*time.Millisecond)
	require.NoError(t, refund.Commit())
	require.Equal(t, 409, <-done)

	require.ElementsMatch(t, []int{200, 409}, race(func(i int) int {
		v := a
		v.OrderIDs = [][]int64{{13, 14, -5, -8, -1, -3}, {-3, -1, -8, -5, 14, 13}}[i]
		return request(user, "POST", "/invoices", v).Code
	}))
	var entries invoiceResult
	call(t, user, "GET", "/invoices", nil, 200, &entries)
	require.Equal(t, 1, entries.Total)
	path := "/admin/invoices/" + strconv.FormatInt(entries.Items[0].ID, 10)
	require.ElementsMatch(t, []int{200, 409}, race(func(i int) int {
		d := []decision{{Status: "issued", Number: "OFFLINE-B"}, {Status: "rejected", Reason: "请复核"}}[i]
		return request(admin, "PATCH", path, d).Code
	}))
	var consistent bool
	require.NoError(t, db.QueryRow(`SELECT count(*)=6 AND bool_and(i.reviewed_by=3
        AND ((i.status='issued' AND l.released_at IS NULL) OR (i.status='rejected' AND l.released_at IS NOT NULL)))
        FROM sources_invoice_orders l JOIN sources_invoices i ON i.id=l.invoice_id`).Scan(&consistent))
	require.True(t, consistent)
}

func TestInvoiceVerifiedUSDT(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := postgres(t)
	seed(t, db)
	h := New(db)
	user, admin := routes(h, 1, domain.RoleUser), routes(h, 3, domain.RoleAdmin)
	setInitialInvoiceMinimum(t, admin, 1_000)
	var buyer header
	call(t, user, "POST", "/invoices/headers", header{Kind: "person", Name: "测试", Email: "owner@example.invalid"}, 200, &buyer)
	a := application{HeaderID: buyer.ID, Email: buyer.Email, OrderIDs: []int64{8, 8}}
	const orders = "/invoices/orders?q=MAIN_USDT_"
	var result orderResult

	// Mirror paymentEvidence and use the payment package's actual receipt store.
	n, ok := payment.BEPusdtNetworkByMethod(payment.TypeUSDTBSC)
	require.True(t, ok)
	quote := payment.CryptoPaymentDetails{
		Asset: "USDT", Network: n.Network, TradeType: n.TradeType, TradeID: "TRADE-8",
		Fiat: "CNY", FiatAmount: "7.19", ChainAmount: "1.021", Address: "0x" + strings.Repeat("a", 40),
	}
	orderNo := payment.BEPusdtOrderPrefix + "fixture"
	ns := proof.Digest("invoice-test")
	snapshot, err := json.Marshal(gin.H{
		"provider_key": payment.TypeBEPusdt, "provider_instance_id": "1", "provider_version_id": "2",
		"payment_namespace": ns, "crypto_payment": quote, "recharge_pricing": gin.H{"currency": "CNY"},
	})
	require.NoError(t, err)
	_, err = db.Exec(`UPDATE payment_orders SET provider_instance_id='1',out_trade_no=$1,provider_snapshot=$2 WHERE id=8`, orderNo, string(snapshot))
	require.NoError(t, err)
	call(t, user, "GET", orders, nil, 200, &result)
	require.Len(t, result.Items, 1)
	require.False(t, result.Items[0].Eligible)
	call(t, user, "POST", "/invoices", a, 409, nil)

	hash := "0x" + proof.Digest("invoice-transaction")
	receipt := &proof.Receipt{
		OrderID: 8, Namespace: ns, TradeID: quote.TradeID, ProviderKey: payment.TypeBEPusdt,
		PaymentType: n.Method, Currency: quote.Fiat, Amount: quote.FiatAmount,
		ChainIdentity: proof.Digest(n.Network, quote.Asset, hash),
		Evidence: map[string]string{
			"order_id": orderNo, "trade_id": quote.TradeID, "currency": quote.Fiat, "amount": quote.FiatAmount,
			"network": n.Network, "asset": quote.Asset, "chain_amount": quote.ChainAmount,
			"address": quote.Address, "transaction_hash": hash,
		},
	}
	require.NoError(t, proof.Save(t.Context(), db, receipt))
	call(t, user, "GET", orders+"&eligible=true", nil, 200, &result)
	require.Len(t, result.Items, 1)
	require.Equal(t, "CNY", result.Items[0].Currency)
	require.EqualValues(t, 1000, result.Items[0].PaidCents)
	require.EqualValues(t, 2, result.Items[0].Bonus)

	b, err := splitOrders(a.OrderIDs)
	require.NoError(t, err)
	for name, change := range map[string]string{
		"provider":       `UPDATE payment_orders SET provider_key='wxpay' WHERE id=8`,
		"instance":       `UPDATE payment_orders SET provider_instance_id='2' WHERE id=8`,
		"snapshot":       `UPDATE payment_orders SET provider_snapshot=provider_snapshot-'provider_version_id' WHERE id=8`,
		"quote":          `UPDATE payment_orders SET provider_snapshot=jsonb_set(provider_snapshot,'{crypto_payment,network}','"other"') WHERE id=8`,
		"trade":          `UPDATE payment_orders SET payment_trade_no='other' WHERE id=8`,
		"amount":         `UPDATE payment_orders SET pay_amount=pay_amount+1 WHERE id=8`,
		"gift":           `UPDATE payment_orders SET bonus_amount=amount WHERE id=8`,
		"subscription":   `UPDATE payment_orders SET order_type='subscription' WHERE id=8`,
		"review":         `UPDATE payment_orders SET status='PAYMENT_REVIEW' WHERE id=8`,
		"refund":         `UPDATE payment_orders SET refund_requested_at=now() WHERE id=8`,
		"namespace":      `UPDATE payment_receipts SET namespace='other' WHERE order_id=8`,
		"chain":          `UPDATE payment_receipts SET chain_identity=NULL WHERE order_id=8`,
		"method":         `UPDATE payment_receipts SET payment_type='usdt_tron' WHERE order_id=8`,
		"receipt":        `UPDATE payment_receipts SET provider_key='other' WHERE order_id=8`,
		"order":          `UPDATE payment_receipts SET evidence=evidence-'order_id' WHERE order_id=8`,
		"transaction":    `UPDATE payment_receipts SET evidence=evidence-'transaction_hash' WHERE order_id=8`,
		"currency":       `UPDATE payment_receipts SET currency='USD' WHERE order_id=8`,
		"invalid amount": `UPDATE payment_receipts SET amount='invalid' WHERE order_id=8`,
	} {
		t.Run(name, func(t *testing.T) {
			tx, err := db.Begin()
			require.NoError(t, err)
			defer func() { _ = tx.Rollback() }()
			_, err = tx.Exec(change)
			require.NoError(t, err)
			_, err = b.validate(t.Context(), tx, 1, 0)
			require.ErrorIs(t, err, errUnavailable)
		})
	}

	// A verified recovery can have a frozen provider but no creation quote.
	execSQL(t, db, `UPDATE payment_orders SET provider_key=NULL,provider_snapshot=provider_snapshot-'crypto_payment' WHERE id=8`)
	call(t, user, "POST", "/invoices", a, 200, nil)
	call(t, user, "POST", "/invoices", a, 409, nil)
	var entries invoiceResult
	call(t, user, "GET", "/invoices", nil, 200, &entries)
	require.Len(t, entries.Items, 1)
	require.EqualValues(t, 1000, entries.Items[0].Amount)
	require.Equal(t, []int64{8}, entries.Items[0].IDs)
	path := "/admin/invoices/" + strconv.FormatInt(entries.Items[0].ID, 10)
	issue := decision{Status: "issued", Number: "OFFLINE-U"}
	execSQL(t, db, `UPDATE payment_orders SET status='REFUNDING' WHERE id=8`)
	call(t, admin, "PATCH", path, issue, 409, nil)
	execSQL(t, db, `UPDATE payment_orders SET status='COMPLETED',bonus_amount=bonus_amount+1 WHERE id=8`)
	call(t, admin, "PATCH", path, issue, 409, nil)
	execSQL(t, db, `UPDATE payment_orders SET bonus_amount=bonus_amount-1 WHERE id=8;
        UPDATE payment_receipts SET chain_identity=NULL WHERE order_id=8`)
	call(t, admin, "PATCH", path, issue, 409, nil)
	_, err = db.Exec(`UPDATE payment_receipts SET chain_identity=$1 WHERE order_id=8`, receipt.ChainIdentity)
	require.NoError(t, err)
	call(t, admin, "PATCH", path, issue, 200, nil)
	call(t, user, "POST", "/invoices", a, 409, nil)
}
