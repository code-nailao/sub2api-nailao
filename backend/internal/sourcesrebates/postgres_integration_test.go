//go:build integration

package sourcesrebates

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/migrations"
	_ "github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

// Run on a new private Unix socket only, never on an application database.
func rebateDB(t *testing.T) *sql.DB {
	t.Helper()
	bin, err := exec.Command("pg_config", "--bindir").Output()
	require.NoError(t, err)
	root, err := os.MkdirTemp("", "rb-")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, os.RemoveAll(root)) })
	data := filepath.Join(root, "data")
	run := func(name string, args ...string) {
		t.Helper()
		cmd := exec.Command(filepath.Join(strings.TrimSpace(string(bin)), name), args...)
		cmd.Env = []string{"LC_ALL=C", "HOME=" + root, "PATH=" + os.Getenv("PATH")}
		require.NoError(t, cmd.Run(), name)
	}
	run("initdb", "-D", data, "-U", "rebate_test", "--auth-local=trust", "--auth-host=reject", "--no-sync", "-E", "UTF8")
	run("pg_ctl", "-D", data, "-w", "-l", filepath.Join(root, "log"), "-o", "-F -k "+root+" -h ''", "start")
	t.Cleanup(func() { run("pg_ctl", "-D", data, "-w", "-m", "fast", "stop") })
	t.Setenv("PGPASSFILE", os.DevNull)
	db, err := sql.Open("postgres", "host="+root+" user=rebate_test dbname=postgres sslmode=disable TimeZone=UTC")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	for _, name := range []string{
		"001_init.sql", "005_schema_parity.sql", "092_payment_orders.sql", "093_payment_audit_logs.sql",
		"130_add_user_affiliates.sql", "131_affiliate_rebate_hardening.sql", "132_affiliate_custom_settings.sql",
		"133_affiliate_rebate_freeze.sql", "134_affiliate_ledger_audit_snapshots.sql", "240_affiliate_ledger_operation_id.sql",
	} {
		script, err := migrations.FS.ReadFile(name)
		require.NoError(t, err)
		_, err = db.Exec(string(script))
		require.NoError(t, err, name)
	}
	return db
}

func TestRebateRecordsPostgres(t *testing.T) {
	db := rebateDB(t)
	_, err := db.Exec(`
		INSERT INTO users (email, username, password_hash)
		SELECT n || 'PRIVATE@fixture.invalid', '名PRIVATE', '' FROM generate_series(1,5) n;
		INSERT INTO user_affiliates (user_id, aff_code, inviter_id) VALUES
		  (2,'first',1), (3,'second',1), (5,'other',4);
		INSERT INTO payment_orders (user_id,amount,pay_amount,expires_at,payment_trade_no)
		VALUES (2,1,1,now(),'PRIVATE');
		INSERT INTO user_affiliate_ledger (user_id,action,amount,source_user_id,source_order_id,created_at,frozen_until) VALUES
		  (1,'accrue',0.00000001,2,1,'2025-01-01 16:00Z',NULL),
		  (1,'accrue',2,2,NULL,'2025-01-01 16:00Z',now()+interval '1 day'),
		  (1,'accrue',3,3,NULL,'2025-01-02 15:59:59.999999Z',now()-interval '1 day'),
		  (1,'accrue',4,NULL,1,'2025-01-02 16:00Z',NULL),
		  (1,'transfer',5,NULL,NULL,'2025-01-03 00:00Z',NULL),
		  (1,'withdraw',6,NULL,NULL,'2025-01-04 00:00Z',NULL),
		  (4,'accrue',7,5,NULL,'2025-01-05 00:00Z',NULL),
		  (1,'accrue',8,5,NULL,'2025-01-06 00:00Z',NULL);`)
	require.NoError(t, err)
	h := New(db)
	read := func(owner int64, query string, total int) []record {
		t.Helper()
		w := request(h, owner, "", query)
		require.Equal(t, http.StatusOK, w.Code)
		require.NotContains(t, w.Body.String(), "PRIVATE")
		var envelope struct {
			Data struct {
				Total int      `json:"total"`
				Items []record `json:"items"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &envelope))
		require.Equal(t, total, envelope.Data.Total)
		require.NotNil(t, envelope.Data.Items)
		return envelope.Data.Items
	}
	all := read(1, "", 7)
	require.Len(t, all, 7)
	require.Empty(t, all[0].InviteeEmail) // invitation belongs to a different user
	require.Empty(t, all[3].InviteeEmail) // even an order link cannot supply a missing invitee
	require.Equal(t, "withdraw", read(1, "status=withdrawn", 1)[0].SourceType)
	require.Equal(t, "transferred", read(1, "source_type=transfer", 1)[0].Status)
	require.Empty(t, read(1, "source_user_id=5", 0))
	require.Empty(t, read(4, "source_user_id=2", 0))
	require.Empty(t, read(2, "", 0))
	require.Equal(t, "5***@f***.invalid", read(4, "", 1)[0].InviteeEmail)

	q := "source_user_id=2&page_size=1"
	first := read(1, q, 2)[0]
	require.Equal(t, "frozen", first.Status)
	require.NotNil(t, first.FrozenUntil)
	require.Equal(t, "unknown", first.SourceType)
	require.Equal(t, "0.00000001", read(1, q+"&page=2", 2)[0].Amount)
	require.Empty(t, read(1, q+"&page=3", 2))
	require.Empty(t, read(1, q+"&source_type=withdraw", 0))
	day := "start_at=2025-01-02&end_at=2025-01-02&timezone=Asia/Shanghai"
	require.Len(t, read(1, day, 3), 3)
	require.Len(t, read(1, day+"&source_type=order&source_user_id=2&status=credited", 1), 1)
	mature := read(1, day+"&source_type=unknown&status=credited", 1)[0]
	require.Nil(t, mature.FrozenUntil)
	require.Equal(t, "3***@f***.invalid", mature.InviteeEmail)
	var frozen int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM user_affiliate_ledger WHERE frozen_until IS NOT NULL").Scan(&frozen))
	require.Equal(t, 2, frozen)
}
