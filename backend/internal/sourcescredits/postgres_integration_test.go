//go:build integration

package sourcescredits

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/migrations"
	"github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

// Start a fresh cluster on a private Unix socket. Do not accept an external DSN.
// Use a short directory because Unix socket paths have a small length limit.
func isolatedPostgres(t *testing.T) *sql.DB {
	t.Helper()
	root, err := os.MkdirTemp("/tmp", "credits-pg-")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, os.RemoveAll(root)) })
	data := filepath.Join(root, "data")
	bin, err := exec.Command("pg_config", "--bindir").Output()
	require.NoError(t, err)
	bindir := strings.TrimSpace(string(bin))
	require.True(t, filepath.IsAbs(bindir))
	run := func(name string, args ...string) {
		t.Helper()
		cmd := exec.Command(filepath.Join(bindir, name), args...)
		cmd.Env = []string{"LC_ALL=C", "PATH=" + os.Getenv("PATH"), "HOME=" + root}
		require.NoError(t, cmd.Run(), name)
	}
	run("initdb", "-D", data, "-U", "credits_test", "--no-sync", "--encoding=UTF8",
		"--auth-local=trust", "--auth-host=reject")
	run("pg_ctl", "-D", data, "-l", filepath.Join(root, "log"),
		"-o", "-h '' -k "+root, "-w", "start")
	t.Cleanup(func() { run("pg_ctl", "-D", data, "-m", "fast", "-w", "stop") })
	t.Setenv("PGPASSFILE", os.DevNull)
	db, err := sql.Open("postgres", "host="+root+" dbname=postgres user=credits_test sslmode=disable")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	for _, file := range []string{"001_init.sql", "004_add_redeem_code_notes.sql",
		"282_sources_invoice_credits.sql", "282_sources_invoice_credits.sql",
		"283_sources_admin_deposits.sql"} {
		migration, err := migrations.FS.ReadFile(file)
		require.NoError(t, err)
		_, err = db.Exec(string(migration))
		require.NoError(t, err, file)
	}
	return db
}

func TestCreditsPostgres(t *testing.T) {
	db := isolatedPostgres(t)
	_, err := db.Exec(`
		INSERT INTO users (email, password_hash, role, balance) VALUES
			('fixture-one', '', 'user', 3.12345678), ('fixture-two', '', 'user', 0),
			('fixture-admin', '', 'admin', 0);
		INSERT INTO redeem_codes (code, type, value, status, used_by, used_at, notes)
			SELECT 'hidden-code-' || n, kind, amount, state, owner_id, used, 'hidden-notes'
			FROM (VALUES
				(1, 'admin_balance',     1.52,       'used', 1, now()),
				(2, 'admin_balance',     1.50,       'used', 1, now()),
				(3, 'admin_balance',     0.07,       'used', 1, now()),
				(4, 'admin_balance',     1.52,       'used', 2, now()),
				(5, 'balance',           1.52,       'used', 1, now()),
				(6, 'admin_concurrency', 1.52,       'used', 1, now()),
				(7, 'admin_balance',     1.52,     'unused', 1, now()),
				(8, 'admin_balance',     1.52,       'used', 1, NULL),
				(9, 'admin_balance',    -1.52,       'used', 1, now()),
				(10,'admin_balance',     0,          'used', 1, now()),
				(11,'admin_balance',     1.52000001, 'used', 1, now()),
				(12,'admin_balance',     'NaN',      'used', 1, now())
			) AS records(n,kind,amount,state,owner_id,used) ORDER BY n;
		CREATE FUNCTION reject_receipt() RETURNS trigger LANGUAGE plpgsql AS $$
			BEGIN RAISE EXCEPTION 'hidden-error'; END $$;
		CREATE CONSTRAINT TRIGGER reject_receipt AFTER INSERT ON sources_invoice_credits
			DEFERRABLE INITIALLY DEFERRED FOR EACH ROW WHEN (NEW.reference = 'REJECT')
			EXECUTE FUNCTION reject_receipt();`)
	require.NoError(t, err)
	router := testRouter(db, 3, domain.RoleAdmin)
	snapshot := func() string {
		var digest string
		require.NoError(t, db.QueryRow(`SELECT md5(
			(SELECT jsonb_agg(u ORDER BY id)::text FROM users u) ||
			(SELECT jsonb_agg(r ORDER BY id)::text FROM redeem_codes r))`).Scan(&digest))
		return digest
	}
	before := snapshot()
	get := func(id int) []adjustment {
		t.Helper()
		resp := request(router, http.MethodGet, fmt.Sprintf("%s?user_id=%d", creditsURL, id), "")
		require.Equal(t, http.StatusOK, resp.Code)
		require.NotContains(t, resp.Body.String(), "hidden-")
		require.NotContains(t, resp.Body.String(), "credit_ref")
		var result struct {
			Data struct{ Items []adjustment }
		}
		require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &result))
		require.NotNil(t, result.Data.Items)
		return result.Data.Items
	}
	post := func(want int, body string) {
		t.Helper()
		resp := request(router, http.MethodPost, creditsURL, body)
		require.Equal(t, want, resp.Code)
		require.NotContains(t, resp.Body.String(), "hidden-")
		require.NotContains(t, resp.Body.String(), "REJECT")
		if want == http.StatusOK {
			var result struct {
				Data struct {
					ID         int64
					Registered bool
				}
			}
			require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &result))
			require.Positive(t, result.Data.ID)
			require.True(t, result.Data.Registered)
		}
	}

	require.Empty(t, get(3))
	items := get(1)
	require.Len(t, items, 3)
	for i, item := range items {
		require.Equal(t, int64(3-i), item.AdjustmentID)
		require.False(t, item.CreatedAt.IsZero())
		require.False(t, item.Registered)
		require.Nil(t, item.Reference)
		require.Nil(t, item.PaidCents)
	}
	require.Equal(t, int64(152), items[2].CreditedCents)
	for id := 4; id <= 13; id++ {
		post(http.StatusBadRequest, payload(1, id, "gift", 0, 0, "invalid"))
	}
	post(http.StatusBadRequest, payload(1, 1, "transfer", 500, 151, "receipt-1"))
	post(http.StatusInternalServerError, payload(1, 1, "transfer", 500, 150, "REJECT"))
	require.False(t, get(1)[2].Registered)
	post(http.StatusOK, payload(1, 1, "transfer", 500, 150, " receipt-1 "))
	post(http.StatusConflict, payload(1, 1, "gift", 0, 0, "different"))
	post(http.StatusConflict, payload(2, 4, "u", 100, 150, "RECEIPT-1"))
	post(http.StatusOK, payload(1, 2, "u", 777, 149, "receipt-2"))
	post(http.StatusOK, payload(1, 3, "gift", 0, 0, "receipt-3"))
	require.False(t, get(2)[0].Registered)

	items = get(1)
	for i, want := range []struct {
		source                 string
		paid, principal, bonus int64
	}{{"gift", 0, 0, 7}, {"u", 777, 149, 1}, {"transfer", 500, 150, 2}} {
		a := items[i]
		require.True(t, a.Registered)
		require.Equal(t, want.source, *a.Source)
		require.Equal(t, want.paid, *a.PaidCents)
		require.Equal(t, want.bonus, *a.BonusCents)
		require.Equal(t, fmt.Sprintf("RECEIPT-%d", a.AdjustmentID), *a.Reference)
		var principal, adminID int64
		require.NoError(t, db.QueryRow(`SELECT principal_cents, admin_id
			FROM sources_invoice_credits WHERE adjustment_id = $1 AND user_id = 1`,
			a.AdjustmentID).Scan(&principal, &adminID))
		require.Equal(t, want.principal, principal)
		require.Equal(t, int64(3), adminID)
	}
	require.Equal(t, before, snapshot())

	_, err = db.Exec(`INSERT INTO redeem_codes (code, type, value, status, used_by, used_at)
		SELECT 'concurrent-' || n, 'admin_balance', 1, 'used', 2, now()
		FROM generate_series(1, 55) n`)
	require.NoError(t, err)
	before = snapshot()
	recent := get(2)
	require.Len(t, recent, 50)
	require.Equal(t, int64(67), recent[0].AdjustmentID)
	require.Equal(t, int64(18), recent[49].AdjustmentID)
	concurrent := func(makeBody func(int) string) {
		t.Helper()
		start := make(chan struct{})
		status := make(chan int, 8)
		for i := range cap(status) {
			go func() {
				<-start
				status <- request(router, http.MethodPost, creditsURL, makeBody(i)).Code
			}()
		}
		close(start)
		got := map[int]int{}
		for range cap(status) {
			got[<-status]++
		}
		require.Equal(t, map[int]int{http.StatusOK: 1, http.StatusConflict: cap(status) - 1}, got)
	}
	concurrent(func(i int) string { return payload(2, 67, "gift", 0, 0, fmt.Sprintf("unique-%d", i)) })
	concurrent(func(i int) string { return payload(2, 66-i, "gift", 0, 0, strings.Repeat("C", 20)) })
	require.Equal(t, before, snapshot())
	var count int
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM sources_invoice_credits WHERE user_id = 2`).Scan(&count))
	require.Equal(t, 2, count)

	// The automatic path may record an arbitrary bonus, including the whole
	// amount. Never infer its source or leak its idempotency key to the picker.
	_, err = db.Exec(`INSERT INTO sources_admin_deposits
		(adjustment_id, user_id, admin_id, principal_cents, bonus_cents, credit_ref)
		VALUES (58, 2, 3, 61, 39, gen_random_uuid()), (57, 2, 3, 0, 100, gen_random_uuid())`)
	require.NoError(t, err)
	byID := make(map[int64]adjustment)
	for _, item := range get(2) {
		byID[item.AdjustmentID] = item
	}
	for id, principal := range map[int64]int64{58: 61, 57: 0} {
		item := byID[id]
		require.True(t, item.Registered)
		require.Nil(t, item.Source)
		require.Nil(t, item.Reference)
		require.Equal(t, principal, *item.PaidCents)
		require.Equal(t, item.CreditedCents-principal, *item.BonusCents)
	}
	post(http.StatusConflict, payload(2, 58, "transfer", 99, 99, "other-receipt"))
	post(http.StatusConflict, payload(2, 57, "gift", 0, 0, "other-gift"))
	post(http.StatusBadRequest, payload(1, 58, "gift", 0, 0, "wrong-owner"))
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM sources_invoice_credits WHERE user_id = 2`).Scan(&count))
	require.Equal(t, 2, count)
	require.Equal(t, before, snapshot())

	// A bad direct insert must also fail the migration's amount checks.
	for _, source := range []string{"gift", "transfer", "u"} {
		_, err = db.Exec(`INSERT INTO sources_invoice_credits
			(user_id, adjustment_id, source, paid_cents, principal_cents, bonus_cents, reference, admin_id)
			VALUES (2, 4, $1, 1, 150, 1, 'INVALID', 3)`, source)
		var pgErr *pq.Error
		require.ErrorAs(t, err, &pgErr)
		require.Equal(t, "check_violation", pgErr.Code.Name())
	}
}
