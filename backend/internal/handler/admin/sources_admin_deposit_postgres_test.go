//go:build integration

package admin

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"entgo.io/ent/dialect"
	entsql "entgo.io/ent/dialect/sql"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	_ "github.com/Wei-Shaw/sub2api/ent/runtime"
	"github.com/Wei-Shaw/sub2api/internal/repository"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	_ "github.com/lib/pq"
	"github.com/stretchr/testify/require"
)

// Only a fresh cluster on a private Unix socket. Never consume an application DSN.
func adminDepositPostgres(t *testing.T) *sql.DB {
	t.Helper()
	bin, err := exec.Command("pg_config", "--bindir").Output()
	require.NoError(t, err)
	// Keep the socket path independent of checkout depth and a possibly long TMPDIR.
	root, err := os.MkdirTemp("/tmp", "admin-pg-")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, os.RemoveAll(root)) })
	data := filepath.Join(root, "data")
	run := func(name string, args ...string) {
		t.Helper()
		cmd := exec.Command(filepath.Join(strings.TrimSpace(string(bin)), name), args...)
		cmd.Env = []string{"LC_ALL=C", "HOME=" + root, "PATH=" + os.Getenv("PATH")}
		require.NoError(t, cmd.Run(), name)
	}
	run("initdb", "-D", data, "-U", "deposit_test", "--no-sync", "-E", "UTF8", "--auth-local=trust", "--auth-host=reject")
	run("pg_ctl", "-D", data, "-l", filepath.Join(root, "log"), "-o", "-h '' -k '"+root+"'", "-w", "start")
	t.Cleanup(func() { run("pg_ctl", "-D", data, "-m", "fast", "-w", "stop") })
	t.Setenv("PGPASSFILE", os.DevNull)
	t.Setenv("PGPASSWORD", "")
	db, err := sql.Open("postgres", "host='"+root+"' dbname=postgres user=deposit_test sslmode=disable statement_timeout=10000")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	var isolated bool
	require.NoError(t, db.QueryRow(`SELECT inet_server_addr() IS NULL
		AND current_setting('listen_addresses')=''
		AND current_setting('unix_socket_directories')=$1`, root).Scan(&isolated))
	require.True(t, isolated)
	require.NoError(t, repository.ApplyMigrations(t.Context(), db))
	return db
}

func TestAdminDepositPostgres(t *testing.T) {
	db := adminDepositPostgres(t)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	client := dbent.NewClient(dbent.Driver(entsql.OpenDB(dialect.Postgres, db)))
	users := repository.NewUserRepository(client, db)
	settingsRepo := repository.NewSettingRepository(client)
	settings := service.NewSettingService(settingsRepo, nil)
	affRepo := repository.NewAffiliateRepository(client, db)
	aff := service.NewAffiliateService(affRepo, settings, nil, nil)
	svc := service.NewAdminService(nil, users, nil, nil, nil, nil, repository.NewRedeemCodeRepository(client),
		nil, nil, nil, nil, nil, nil, client, settings, nil, nil, nil, nil, aff, nil, nil, nil, nil, nil)
	create := func(role string) int64 {
		t.Helper()
		var id int64
		require.NoError(t, db.QueryRowContext(ctx, `INSERT INTO users (email, password_hash, role)
			VALUES ($1, '', $2) RETURNING id`, uuid.NewString(), role).Scan(&id))
		return id
	}
	adminID, uid, inviter := create(service.RoleAdmin), create(service.RoleUser), create(service.RoleUser)
	require.NoError(t, settingsRepo.Set(ctx, service.SettingKeyAffiliateEnabled, "true"))
	require.NoError(t, settingsRepo.Set(ctx, service.SettingKeyAffiliateAdminRechargeEnabled, "true"))
	require.NoError(t, settingsRepo.Set(ctx, service.SettingKeyAffiliateRebateRate, "10"))
	bound, err := affRepo.BindInviter(ctx, uid, inviter)
	require.NoError(t, err)
	require.True(t, bound)

	execSQL := func(q string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(ctx, q, args...)
		require.NoError(t, err)
	}
	check := func(q string, args ...any) {
		t.Helper()
		var ok bool
		require.NoError(t, db.QueryRowContext(ctx, q, args...).Scan(&ok))
		require.True(t, ok)
	}
	execSQL(`WITH old AS (
        INSERT INTO redeem_codes (code, type, value, status, used_by, used_at)
        VALUES ('fixture', 'admin_balance', 0.01, 'used', $1, now()) RETURNING id, used_by
    )
    INSERT INTO sources_invoice_credits (user_id, admin_id, adjustment_id, source, paid_cents, principal_cents, bonus_cents, reference)
    SELECT used_by, $2, id, 'gift', 0, 0, 1, 'FIXTURE' FROM old`, inviter, adminID)
	in := service.AdminDepositInput{UserID: uid, AdminID: adminID, TotalCents: 129, BonusCents: 29, CreditRef: uuid.New(), Notes: "fixture"}
	// Race the service directly, bypassing HTTP's short-lived coordinator.
	const workers = 8
	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for range workers {
		wg.Go(func() {
			<-start
			_, err := svc.AddUserDeposit(ctx, in)
			errs <- err
		})
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	check(`SELECT count(*)=1 AND bool_and(d.user_id=$1 AND d.admin_id=$2 AND d.credit_ref=$3 AND d.principal_cents=100
		AND d.bonus_cents=29 AND r.used_by=d.user_id AND r.value=1.29 AND r.status='used' AND r.type='admin_balance'
		AND r.used_at IS NOT NULL AND r.notes='fixture' AND d.id<>c.id)
		FROM sources_admin_deposits d JOIN redeem_codes r ON r.id=d.adjustment_id CROSS JOIN sources_invoice_credits c`, uid, adminID, in.CreditRef)
	state := func() {
		t.Helper()
		check(`SELECT (SELECT balance=1.29 FROM users WHERE id=$1)
			AND (SELECT count(*)=1 FROM redeem_codes WHERE used_by=$1)
			AND (SELECT count(*)=1 FROM sources_admin_deposits)
			AND (SELECT count(*)=1 AND sum(amount)=0.10 FROM user_affiliate_ledger WHERE source_user_id=$1)
			AND (SELECT aff_history_quota=0.10 FROM user_affiliates WHERE user_id=$2)`, uid, inviter)
	}
	state()
	for _, change := range []func(*service.AdminDepositInput){
		func(i *service.AdminDepositInput) { i.BonusCents++ },
		func(i *service.AdminDepositInput) { i.TotalCents++ },
		func(i *service.AdminDepositInput) { i.AdminID++ },
		func(i *service.AdminDepositInput) { i.UserID = inviter },
		func(i *service.AdminDepositInput) { i.Notes = "" },
	} {
		changed := in
		change(&changed)
		_, err := svc.AddUserDeposit(ctx, changed)
		require.ErrorIs(t, err, service.ErrIdempotencyKeyConflict)
	}
	// Fail at each write and again at COMMIT, after the real rebate has run.
	execSQL(`CREATE FUNCTION reject_deposit() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'fixture failure'; END $$`)
	failed := in
	failed.CreditRef = uuid.New()
	for _, table := range []string{"redeem_codes", "sources_admin_deposits", "user_affiliate_ledger"} {
		execSQL("CREATE TRIGGER reject_write BEFORE INSERT ON " + table + " FOR EACH ROW EXECUTE FUNCTION reject_deposit()")
		_, err := svc.AddUserDeposit(ctx, failed)
		require.Error(t, err)
		require.NotContains(t, err.Error(), "fixture failure")
		state()
		execSQL("DROP TRIGGER reject_write ON " + table)
	}
	execSQL(`CREATE CONSTRAINT TRIGGER reject_commit AFTER INSERT ON sources_admin_deposits
		DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION reject_deposit()`)
	_, err = svc.AddUserDeposit(ctx, failed)
	require.Error(t, err)
	state()
	execSQL("DROP TRIGGER reject_commit ON sources_admin_deposits")
	// The transaction must not need a second connection to read rebate settings.
	db.SetMaxOpenConns(1)
	single, release := context.WithTimeout(ctx, 3*time.Second)
	defer release()
	_, err = svc.AddUserDeposit(single, failed)
	require.NoError(t, err)
	db.SetMaxOpenConns(0)

	// Exercise the actual handler and persistent HTTP coordinator with an authenticated fixture.
	old := service.DefaultIdempotencyCoordinator()
	t.Cleanup(func() { service.SetDefaultIdempotencyCoordinator(old) })
	service.SetDefaultIdempotencyCoordinator(service.NewIdempotencyCoordinator(repository.NewIdempotencyRepository(client, db), service.DefaultIdempotencyConfig()))
	h := &UserHandler{adminService: svc}
	router := gin.New()
	router.POST("/api/v1/admin/users/:id/balance", func(c *gin.Context) {
		c.Set("auth_method", service.AuditAuthMethodJWT)
		c.Set(string(middleware.ContextKeyUserRole), service.RoleAdmin)
		c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: adminID})
		h.UpdateBalance(c)
	})
	post := func(key string, bonus int, status int) *httptest.ResponseRecorder {
		t.Helper()
		body := fmt.Sprintf(`{"operation":"add","balance":0.29,"bonus_cents":%d,"credit_ref":%q}`, bonus, key)
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("/api/v1/admin/users/%d/balance", uid), strings.NewReader(body))
		req.Header.Set("Idempotency-Key", key)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, status, w.Code)
		return w
	}
	key := uuid.NewString()
	post(key, 29, http.StatusOK)
	require.Equal(t, "true", post(key, 29, http.StatusOK).Header().Get("X-Idempotency-Replayed"))
	post(key, 0, http.StatusConflict)
	execSQL("DELETE FROM idempotency_records")
	post(key, 29, http.StatusOK)
	post(key, 0, http.StatusConflict)
	post(uuid.NewString(), 0, http.StatusOK)
	check(`SELECT (SELECT balance=3.16 FROM users WHERE id=$1)
		AND (SELECT count(*)=4 FROM redeem_codes WHERE used_by=$1)
		AND (SELECT count(*)=4 AND sum(principal_cents)=229 AND sum(bonus_cents)=87 FROM sources_admin_deposits)
		AND (SELECT count(*)=3 AND sum(amount)=0.229 FROM user_affiliate_ledger WHERE source_user_id=$1)`, uid)

	// Different references must not overwrite a concurrent usage deduction.
	require.NoError(t, settingsRepo.Set(ctx, service.SettingKeyAffiliateAdminRechargeEnabled, "false"))
	start = make(chan struct{})
	errs = make(chan error, workers+1)
	for range workers {
		next := in
		next.CreditRef = uuid.New()
		wg.Go(func() {
			<-start
			_, err := svc.AddUserDeposit(ctx, next)
			errs <- err
		})
	}
	wg.Go(func() {
		<-start
		errs <- users.DeductBalance(ctx, uid, 0.125)
	})
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	check(`SELECT (SELECT balance=3.16+1.29*$2-0.125 FROM users WHERE id=$1)
		AND (SELECT count(*)=4+$2 FROM sources_admin_deposits)
		AND (SELECT count(*)=3 FROM user_affiliate_ledger WHERE source_user_id=$1)`, uid, workers)

}
