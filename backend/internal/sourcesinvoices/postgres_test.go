//go:build integration

package sourcesinvoices

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// Start a private Unix-socket-only cluster. Never accept an application DSN.
func postgres(t *testing.T) *sql.DB {
	t.Helper()
	bindir, err := exec.Command("pg_config", "--bindir").Output()
	require.NoError(t, err)
	root, err := os.MkdirTemp("/tmp", "invoice-pg-")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, os.RemoveAll(root)) })
	data := filepath.Join(root, "data")
	run := func(bin string, args ...string) error {
		cmd := exec.Command(filepath.Join(strings.TrimSpace(string(bindir)), bin), args...)
		cmd.Env = []string{"LC_ALL=C", "HOME=" + root, "PATH=" + os.Getenv("PATH")}
		return cmd.Run()
	}
	require.NoError(t, run("initdb", "-D", data, "-U", "invoice_test", "--auth-local=trust", "--auth-host=reject", "-E", "UTF8", "--no-sync"))
	require.NoError(t, run("pg_ctl", "-D", data, "-l", filepath.Join(root, "server.log"), "-o", "-F -k "+root+" -c listen_addresses=''", "-w", "start"))
	t.Cleanup(func() { require.NoError(t, run("pg_ctl", "-D", data, "-m", "fast", "-w", "stop")) })
	t.Setenv("PGPASSFILE", os.DevNull)
	db, err := sql.Open("postgres", "host="+root+" user=invoice_test dbname=postgres sslmode=disable statement_timeout=5000")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	for _, name := range []string{
		"001_init.sql", "092_payment_orders.sql", "096_payment_provider_instances.sql",
		"102_add_out_trade_no_to_payment_orders.sql", "112_add_payment_order_provider_key_snapshot.sql",
		"117_add_payment_order_provider_snapshot.sql", "241_add_payment_order_bonus_amount.sql",
		"243_payment_verified_receipts.sql", "281_sources_invoices.sql", "281_sources_invoices.sql",
		"282_sources_invoice_credits.sql",
	} {
		raw, err := migrations.FS.ReadFile(name)
		require.NoError(t, err)
		execSQL(t, db, string(raw))
	}
	return db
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
               (1,3,'u',345,500,5,'PRIVATE-REF-C',3),(1,4,'gift',0,0,5,'PRIVATE-REF-D',3)`)
}

func TestInvoicePostgres(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := postgres(t)
	seed(t, db)
	h := New(db)
	user, other, admin := routes(h, 1, domain.RoleUser), routes(h, 2, domain.RoleUser), routes(h, 3, domain.RoleAdmin)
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
		15: "unavailable", 16: "refund", 17: "unavailable", 18: "unavailable", 19: "refund", -1: "", -3: "currency", -4: "unavailable"}
	require.Equal(t, len(expected), result.Total)
	require.Len(t, result.Items, len(expected))
	for _, item := range result.Items {
		require.Contains(t, expected, item.ID)
		require.Equal(t, expected[item.ID], item.Reason)
		require.Equal(t, item.Reason == "", item.Eligible)
		require.False(t, item.CreatedAt.IsZero())
		if item.ID == -1 {
			require.Equal(t, "TR-1", item.OrderNo)
			require.EqualValues(t, 345, item.PaidCents)
			require.Equal(t, 0.05, item.Bonus)
		}
	}
	call(t, user, "GET", orders+"?eligible=true&page_size=1&page=10", nil, 200, &result)
	require.Equal(t, 4, result.Total)
	require.Empty(t, result.Items)
	call(t, user, "GET", orders+"?q=tr-", nil, 200, &result)
	require.Equal(t, 1, result.Total)
	call(t, user, "GET", orders+"?q=PRIVATE-REF", nil, 200, &result)
	require.Zero(t, result.Total)

	a := application{HeaderID: second.ID, Email: "apply@example.invalid", Note: "备注"}
	for _, invalid := range []int64{2, -2, -3, -4, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 15, 16, 17, 18, 19, 999} {
		a.OrderIDs = []int64{1, invalid}
		call(t, user, "POST", mine, a, 409, nil)
	}
	a.OrderIDs = []int64{1, -1, 1, -1}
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
	require.EqualValues(t, 1064, inv.Amount)
	require.Equal(t, a.Email, inv.Email)
	require.Equal(t, a.Note, inv.Note)
	require.ElementsMatch(t, []int64{1, -1}, inv.IDs)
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
	execSQL(t, db, `UPDATE sources_invoice_credits SET paid_cents=paid_cents+1 WHERE id=1`)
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
		v.OrderIDs = [][]int64{{13, 14, -1}, {-1, 14, 13}}[i]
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
	require.NoError(t, db.QueryRow(`SELECT count(*)=3 AND bool_and(i.reviewed_by=3
        AND ((i.status='issued' AND l.released_at IS NULL) OR (i.status='rejected' AND l.released_at IS NOT NULL)))
        FROM sources_invoice_orders l JOIN sources_invoices i ON i.id=l.invoice_id`).Scan(&consistent))
	require.True(t, consistent)
}
