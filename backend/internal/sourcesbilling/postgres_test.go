//go:build integration

package sourcesbilling

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/migrations"
	_ "github.com/lib/pq"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/require"
)

func execSQL(t *testing.T, db *sql.DB, statement string) {
	t.Helper()
	_, err := db.Exec(statement)
	require.NoError(t, err)
}

// Only use a disposable local socket. No application configuration or DSN.
func postgres(t *testing.T) *sql.DB {
	t.Helper()
	root, err := os.MkdirTemp("", "b")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, os.RemoveAll(root)) })
	bin, err := exec.Command("pg_config", "--bindir").Output()
	require.NoError(t, err)
	data := filepath.Join(root, "data")
	run := func(name string, args ...string) {
		t.Helper()
		cmd := exec.Command(filepath.Join(strings.TrimSpace(string(bin)), name), args...)
		cmd.Env = []string{"LC_ALL=C", "HOME=" + root, "PATH=" + os.Getenv("PATH")}
		require.NoError(t, cmd.Run(), name)
	}
	run("initdb", "-D", data, "-U", "billing_test", "--auth-local=trust", "--auth-host=reject", "-E", "UTF8", "--no-sync")
	run("pg_ctl", "-D", data, "-l", filepath.Join(root, "log"), "-o", "-F -h '' -k "+root, "-w", "start")
	t.Cleanup(func() { run("pg_ctl", "-D", data, "-m", "fast", "-w", "stop") })
	t.Setenv("PGPASSFILE", os.DevNull)
	db, err := sql.Open("postgres", "host="+root+" user=billing_test dbname=postgres sslmode=disable TimeZone=UTC statement_timeout=5000")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	for _, name := range []string{"001_init.sql", "003_subscription.sql", "004_add_redeem_code_notes.sql", "005_schema_parity.sql",
		"033_add_promo_codes.sql", "092_payment_orders.sql", "093_payment_audit_logs.sql", "131_affiliate_rebate_hardening.sql",
		"241_add_payment_order_bonus_amount.sql", "281_sources_invoices.sql", "282_sources_invoice_credits.sql", "283_sources_admin_deposits.sql",
		"289_sources_invoice_fees.sql", "301_sources_teams.sql"} {
		raw, err := migrations.FS.ReadFile(name)
		require.NoError(t, err)
		execSQL(t, db, string(raw))
	}
	return db
}

type entry struct {
	ID, Type, Amount, Date string
	At                     time.Time `json:"occurred_at"`
	Order                  int64     `json:"order_id"`
	Invoice                int64     `json:"invoice_id"`
	Requests               int64
}

type page struct {
	Items              []entry
	Total, Page, Pages int
	Size               int `json:"page_size"`
	Summary            summary
	Timezone           string
}

const period = "start_date=2024-01-01&end_date=2024-01-02&timezone=Asia/Shanghai"

func get(t *testing.T, db *sql.DB, uid int64, params string) page {
	t.Helper()
	res := call(db, uid, "GET", period+params)
	require.Equal(t, 200, res.Code, res.Body.String())
	require.Equal(t, "private, no-store", res.Header().Get("Cache-Control"))
	for _, field := range []string{"hidden", "user_id", "notes", "recharge_code", "credit_ref", "reference", "balanceDeducted"} {
		require.NotContains(t, res.Body.String(), field)
	}
	var reply struct {
		Code int
		Data page
	}
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &reply))
	require.Zero(t, reply.Code)
	require.NotNil(t, reply.Data.Items)
	require.Equal(t, "Asia/Shanghai", reply.Data.Timezone)
	return reply.Data
}

func TestHistoryPostgres(t *testing.T) {
	db := postgres(t)
	execSQL(t, db, `
	INSERT INTO users(email,password_hash) VALUES ('fixture-a',''),('fixture-b','');
	INSERT INTO payment_orders(user_id,order_type,amount,pay_amount,bonus_amount,recharge_code,status,expires_at,completed_at,refund_at,refund_amount)
	SELECT uid,kind,amount,77,bonus,code,state,now(),stamp,'2024-01-02 00:00Z',9
	FROM (VALUES
	(1,'balance',12,2,'hidden-1','PARTIALLY_REFUNDED','2024-01-03'::timestamptz),
	(2,'balance',4,1,'hidden-2','REFUNDED','2024-01-01'),
	(1,'balance',4,1,'hidden-3','PENDING',NULL),
	(1,'subscription',4,1,'hidden-4','REFUNDED','2024-01-01'),
	(1,'balance',4,1,'hidden-5','COMPLETED','2024-01-01'),
	(1,'balance',4,1,'hidden-6','REFUNDED','2023-01-01'),
	(1,'balance',4,1,'hidden-7','REFUNDED','2023-01-01'),
	(1,'balance',4,1,'hidden-8','REFUND_PENDING','2023-01-01'),
	(1,'balance',4,1,'hidden-9','REFUNDED','2023-01-01'),
	(1,'balance',4,1,'hidden-10','REFUNDED','2023-01-01')
	) AS orders(uid,kind,amount,bonus,code,state,stamp);
	INSERT INTO payment_audit_logs(order_id,action,detail,created_at) VALUES
	('1','REFUND_SUCCESS','{"balanceDeducted":1.25,"reason":"hidden"}','2024-01-02'),
	('2','REFUND_SUCCESS','{"balanceDeducted":9}','2024-01-02'),
	('4','REFUND_SUCCESS','{"balanceDeducted":9}','2024-01-02'),
	('6','REFUND_SUCCESS','{"balanceDeducted":0}','2024-01-02'),
	('7','REFUND_SUCCESS','{"balanceDeducted":0}','2024-01-02'),
	('7','REFUND_ROLLBACK_FAILED','{"balanceDeducted":0.00000001}','2024-01-01'),
	('8','REFUND_PENDING','{"balanceDeducted":4,"deductionHeld":true}','2024-01-01'),
	('9','REFUND_SUCCESS','hidden malformed text','2024-01-02');
	INSERT INTO redeem_codes(id,code,type,value,status,used_by,used_at,notes)
	SELECT n,'hidden-'||n,kind,amount,state,uid,'2024-01-01 04:00Z','hidden'
	FROM (VALUES
	(1,'balance',12,'used',1),(2,'balance',4,'used',2),(3,'balance',4,'unused',1),
	(11,'balance',1,'used',1),(12,'admin_balance',5.05,'used',1),(13,'admin_balance',4,'used',1),
	(14,'admin_balance',-1.11,'used',1),(15,'invoice_fee',-0.08,'used',1),(16,'invoice_refund',0.08,'used',1),
	(17,'admin_balance',0.5,'used',1),(18,'admin_balance',0.2,'used',1),
	(19,'admin_concurrency',5,'used',1),(20,'subscription',5,'used',1),(21,'balance',-9,'used',1),
	(22,'admin_balance',7,'used',2),(23,'balance',0,'used',1)) AS records(n,kind,amount,state,uid);
	INSERT INTO sources_admin_deposits(adjustment_id,user_id,admin_id,principal_cents,bonus_cents,credit_ref,created_at) VALUES
	(13,1,2,300,100,gen_random_uuid(),'2024-01-01'),(24,1,2,60,0,gen_random_uuid(),'2024-01-01'),
	(25,2,1,70,0,gen_random_uuid(),'2024-01-01');
	INSERT INTO sources_invoice_credits(user_id,adjustment_id,source,paid_cents,principal_cents,bonus_cents,reference,admin_id)
	VALUES (1,12,'u',123,500,5,'A',2),(1,17,'gift',0,0,50,'B',2),(2,18,'gift',0,0,20,'C',2);
	INSERT INTO sources_invoices(user_id,header,amount_cents,email,fee_cents,fee_debit_id,fee_refund_id)
	VALUES (1,'{}',100,'hidden',8,15,16),(2,'{}',100,'hidden',8,15,16);
	INSERT INTO user_affiliate_ledger(user_id,action,amount,created_at) VALUES
	(1,'transfer',0.7,'2024-01-01'),(1,'withdraw',5,'2024-01-01'),(1,'accrue',5,'2024-01-01'),(2,'transfer',2,'2024-01-01');
	INSERT INTO promo_codes(code) VALUES ('hidden');
	INSERT INTO promo_code_usages(promo_code_id,user_id,bonus_amount,used_at) VALUES (1,1,0.03,'2024-01-01'),(1,2,4,'2024-01-01');`)
	q, ok := parseQuery(period, time.Now())
	require.True(t, ok)
	_, err := New(db).read(t.Context(), 1, q)
	require.NoError(t, err)
	all := get(t, db, 1, "")
	got := map[string][]string{}
	seen := map[string]bool{}
	for _, item := range all.Items {
		require.NotEmpty(t, item.ID)
		require.False(t, seen[item.ID])
		seen[item.ID] = true
		got[item.Type] = append(got[item.Type], item.Amount)
		if strings.HasPrefix(item.Type, "invoice_") {
			require.EqualValues(t, 1, item.Invoice)
		}
	}
	require.Equal(t, map[string][]string{
		"payment": {"10", "3"}, "bonus": {"0.05", "1", "0.5", "2", "0.03", "1"},
		"redeem": {"1"}, "admin_credit": {"5", "3", "0.2", "0.6"}, "deduction": {"-1.11"},
		"invoice_fee": {"-0.08"}, "invoice_refund": {"0.08"}, "affiliate": {"0.7"}, "refund": {"-1.25", "-0.00000001"},
	}, got)
	require.Equal(t, summary{"28.16", "2.44000001", "25.71999999"}, all.Summary)
	require.Equal(t, all.Total, len(all.Items))
	require.Equal(t, 20, all.Size)
	require.Equal(t, 1, all.Page)
	// A late completion must not introduce a new credit in a later period.
	later, ok := parseQuery("start_date=2024-01-03&end_date=2024-01-03&timezone=Asia/Shanghai", time.Now())
	require.True(t, ok)
	after, err := New(db).read(t.Context(), 1, later)
	require.NoError(t, err)
	require.Zero(t, after.Total)
	var pages []entry
	for n := 1; n <= all.Total/3+1; n++ {
		p := get(t, db, 1, fmt.Sprintf("&page_size=3&page=%d", n))
		require.Equal(t, n, p.Page)
		require.Equal(t, 3, p.Size)
		require.Equal(t, (all.Total+2)/3, p.Pages)
		require.Equal(t, all.Total, p.Total)
		require.Equal(t, all.Summary, p.Summary)
		pages = append(pages, p.Items...)
	}
	require.Equal(t, all.Items, pages)
	empty := get(t, db, 1, "&page=500")
	require.Empty(t, empty.Items)
	require.Equal(t, all.Summary, empty.Summary)
	refunds := get(t, db, 1, "&type=refund")
	require.EqualValues(t, 1, refunds.Items[0].Order)
	require.EqualValues(t, 7, refunds.Items[1].Order)
	require.Equal(t, summary{"0", "2.44000001", "-2.44000001"}, get(t, db, 1, "&direction=expense").Summary)
	require.Equal(t, summary{"4.58", "0", "4.58"}, get(t, db, 1, "&type=bonus&direction=income").Summary)
	require.Equal(t, summary{"0", "0", "0"}, get(t, db, 1, "&type=usage&direction=income").Summary)
	execSQL(t, db, `UPDATE payment_audit_logs SET detail='{"balanceDeducted":1e-8}'
		WHERE order_id='7' AND action='REFUND_ROLLBACK_FAILED';
		UPDATE payment_orders SET amount=999999999999.99 WHERE id=10;
		INSERT INTO payment_audit_logs(order_id,action,detail)
		VALUES ('10','REFUND_SUCCESS','{"balanceDeducted":999999999999.98999999}')`)
	require.Equal(t, summary{"0", "1000000000001.24", "-1000000000001.24"}, get(t, db, 1, "&type=refund").Summary)
}

func TestDailyBalanceUsagePostgres(t *testing.T) {
	db := postgres(t)
	execSQL(t, db, `
	INSERT INTO users(email,password_hash) VALUES ('fixture-a',''),('fixture-b','');
	INSERT INTO api_keys(user_id,key,name) VALUES (1,'fixture-a',''),(2,'fixture-b','');
	INSERT INTO accounts(name,platform,type) VALUES ('fixture','','');
	INSERT INTO groups(name) VALUES ('fixture');
	INSERT INTO user_subscriptions(user_id,group_id,starts_at,expires_at) VALUES (1,1,now(),now());
	INSERT INTO usage_logs(user_id,api_key_id,account_id,model,total_cost,actual_cost,billing_type,subscription_id,created_at)
	SELECT uid,uid,1,'hidden',10,cost,kind,sub,stamp::timestamptz FROM (VALUES
	(1,1,0,NULL,'2023-12-31 15:59:59.999999Z'),
	(1,0.000000005,0,NULL,'2023-12-31 16:00Z'),
	(1,0.000000005,0,NULL,'2024-01-01 15:59:59.999999Z'),
	(1,0.123456789,0,NULL,'2024-01-01 16:00Z'),
	(1,1,0,NULL,'2024-01-02 16:00Z'),
	(1,1,1,NULL,'2024-01-02 00:00Z'),
	(1,1,0,1,'2024-01-02 00:00Z'),
	(1,0,0,NULL,'2024-01-02 00:00Z'),
	(1,0.0000000049,0,NULL,'2024-01-02 00:00Z'),
	(1,-1,0,NULL,'2024-01-02 00:00Z'),
	(1,'NaN'::numeric,0,NULL,'2024-01-02 00:00Z'),
	(2,2,0,NULL,'2024-01-02 00:00Z')
	) AS records(uid,cost,kind,sub,stamp);`)
	p := get(t, db, 1, "&type=usage&direction=expense")
	require.Equal(t, 2, p.Total)
	require.Equal(t, summary{"0", "0.12345681", "-0.12345681"}, p.Summary)
	require.Equal(t, "usage", p.Items[0].Type)
	require.Equal(t, "2024-01-02", p.Items[0].Date)
	require.Equal(t, "-0.12345679", p.Items[0].Amount)
	require.EqualValues(t, 1, p.Items[0].Requests)
	require.Equal(t, "2024-01-01", p.Items[1].Date)
	require.Equal(t, "-0.00000002", p.Items[1].Amount)
	require.EqualValues(t, 2, p.Items[1].Requests)
	require.Equal(t, "2024-01-01T15:59:59.999999Z", p.Items[1].At.UTC().Format(time.RFC3339Nano))
	require.Equal(t, p, get(t, db, 1, ""))
	require.Equal(t, summary{"0", "2", "-2"}, get(t, db, 2, "").Summary)
	require.Equal(t, 1, get(t, db, 1, "&direction=income").Pages)

	t.Run("unbilled simple mode", func(t *testing.T) {
		t.Cleanup(viper.Reset)
		viper.Set("run_mode", "simple")
		require.Empty(t, get(t, db, 1, "").Items)
		require.Empty(t, get(t, db, 1, "&type=usage").Items)
	})

	// Generate enough unrelated traffic for the planner to prefer the
	// existing user/time index without disabling alternative scan methods.
	execSQL(t, db, `INSERT INTO usage_logs(user_id,api_key_id,account_id,model,actual_cost,created_at)
	    SELECT 2,2,1,'hidden',1,'2024-01-01'::timestamptz + n*interval '1 minute'
	    FROM generate_series(1,20000) n`)
	execSQL(t, db, "VACUUM ANALYZE usage_logs")
	q, ok := parseQuery(period, time.Now())
	require.True(t, ok)
	plan := func(direction string) string {
		t.Helper()
		rows, err := db.Query("EXPLAIN (ANALYZE, COSTS OFF, TIMING OFF) "+historySQL, 1, q.start, q.end, "Asia/Shanghai", "", direction, "[]", 20, 0, true)
		require.NoError(t, err)
		defer func() { _ = rows.Close() }()
		var lines []string
		for rows.Next() {
			var line string
			require.NoError(t, rows.Scan(&line))
			lines = append(lines, line)
		}
		require.NoError(t, rows.Err())
		return strings.Join(lines, "\n")
	}
	usagePlan := plan("")
	require.Contains(t, usagePlan, "idx_usage_logs_user_created")
	require.NotContains(t, usagePlan, "Seq Scan on usage_logs")
	require.NotContains(t, plan("income"), " on usage_logs")
}

func TestTeamMovementsInPersonalHistory(t *testing.T) {
	db := postgres(t)
	execSQL(t, db, `INSERT INTO users(email,password_hash) VALUES ('fixture-a',''),('fixture-b','');
 INSERT INTO sources_teams(name,owner_user_id,wallet_user_id,max_members,max_api_keys) VALUES ('hidden',1,2,5,5);
 INSERT INTO sources_team_ledger(team_id,actor_user_id,action,amount,team_balance_after,ref_id,note,created_at)
 VALUES(1,1,'deposit',2,2,'hidden-a','hidden','2024-01-01'),(1,1,'withdraw',-1,1,'hidden-b','hidden','2024-01-02');`)
	require.Equal(t, summary{"1", "2", "-1"}, get(t, db, 1, "").Summary)
	require.Equal(t, "-2", get(t, db, 1, "&type=team_deposit").Items[0].Amount)
	require.Equal(t, "1", get(t, db, 1, "&type=team_withdraw").Items[0].Amount)
	require.Zero(t, get(t, db, 2, "").Total)
	require.Zero(t, get(t, db, 1, "&type=payment").Total)
}
