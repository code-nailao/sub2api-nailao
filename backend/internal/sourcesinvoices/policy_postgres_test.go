//go:build integration

package sourcesinvoices

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestInvoicePolicyPostgres(t *testing.T) {
	db := postgres(t)
	execSQL(t, db, `INSERT INTO settings (key, value, updated_at) VALUES ('invoice_mode', 'paused', 'epoch')`)
	admin := routes(New(db), 1, domain.RoleAdmin)
	read := func() invoicePolicy {
		t.Helper()
		var p invoicePolicy
		call(t, admin, "GET", policyPath, nil, http.StatusOK, &p)
		return p
	}
	save := func(next invoicePolicy) invoicePolicy {
		t.Helper()
		var p invoicePolicy
		call(t, admin, "PUT", policyPath, next, http.StatusOK, &p)
		require.NotEmpty(t, p.Revision)
		require.NotEqual(t, next.Revision, p.Revision)
		next.Revision = p.Revision
		require.Equal(t, next, p)
		require.Equal(t, p, read())
		return p
	}

	initial := read()
	require.Equal(t, invoicePolicy{Revision: "initial", Rules: []invoiceRule{}}, initial)
	var exists bool
	require.NoError(t, db.QueryRow("SELECT EXISTS (SELECT FROM settings WHERE key = $1)", invoicePolicyKey).Scan(&exists))
	require.False(t, exists)
	next := invoicePolicy{Revision: initial.Revision, ProcessingDays: 7, Rules: []invoiceRule{
		{ID: "a", Seller: "default", Item: "甲", Category: "normal", TaxBPS: new(0), Enabled: true},
		{ID: "b", Seller: "default", Item: "甲", Category: "special", TaxBPS: new(1), Enabled: true},
		{ID: "c", Seller: "default", Item: "乙", Category: "normal", Enabled: false},
	}}
	saved := save(next)
	stale := request(admin, "PUT", policyPath, next)
	require.Equal(t, http.StatusConflict, stale.Code)
	require.Contains(t, stale.Body.String(), "INVOICE_POLICY_CONFLICT")
	require.NotContains(t, stale.Body.String(), "fixture")
	require.Equal(t, saved, read())

	same := save(saved)
	cleared := save(invoicePolicy{Revision: same.Revision, Rules: []invoiceRule{}})
	require.NotEqual(t, initial.Revision, cleared.Revision)
	call(t, admin, "PUT", policyPath, next, http.StatusConflict, nil)
	require.Equal(t, cleared, read())
	var untouched bool
	require.NoError(t, db.QueryRow(`SELECT value = 'paused' AND updated_at = 'epoch'
		FROM settings WHERE key = 'invoice_mode'`).Scan(&untouched))
	require.True(t, untouched)

	// A failure at commit must leave the previous revision usable.
	execSQL(t, db, `CREATE FUNCTION fail_policy_save() RETURNS TRIGGER LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'PRIVATE-REF'; END $$;
		CREATE CONSTRAINT TRIGGER fail_save AFTER UPDATE ON settings
		DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION fail_policy_save()`)
	next.Revision = cleared.Revision
	call(t, admin, "PUT", policyPath, next, http.StatusInternalServerError, nil)
	require.Equal(t, cleared, read())
}

func TestInvoicePolicyCorruptSettingPostgres(t *testing.T) {
	db := postgres(t)
	admin := routes(New(db), 1, domain.RoleAdmin)
	next := invoicePolicy{Revision: "old", Rules: []invoiceRule{}}
	for _, invalid := range []string{
		"", "null", `{"revision":"old","processing_days":0}`,
		`{"revision":"old","processing_days":0,"rules":null}`,
		`{"revision":"initial","processing_days":0,"rules":[]}`,
		`{"revision":"old","processing_days":0,"rules":[{"id":"a","seller":"PRIVATE-REF","item":"甲","category":"normal","enabled":true}]}`,
	} {
		_, err := db.Exec(`INSERT INTO settings (key, value) VALUES ($1, $2)
			ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, invoicePolicyKey, invalid)
		require.NoError(t, err)
		call(t, admin, "GET", policyPath, nil, http.StatusInternalServerError, nil)
		call(t, admin, "PUT", policyPath, next, http.StatusInternalServerError, nil)
		tx, err := db.BeginTx(t.Context(), nil)
		require.NoError(t, err)
		for _, lock := range []bool{false, true} {
			_, err = readInvoicePolicy(t.Context(), tx, lock)
			require.ErrorIs(t, err, errStoredPolicy)
		}
		require.NoError(t, tx.Rollback())
		var raw string
		require.NoError(t, db.QueryRow("SELECT value FROM settings WHERE key = $1", invoicePolicyKey).Scan(&raw))
		require.Equal(t, invalid, raw)
	}
}

func TestInvoicePolicyConcurrentPostgres(t *testing.T) {
	db := postgres(t)
	admin := routes(New(db), 1, domain.RoleAdmin)
	for _, phase := range []string{"first save", "replacement"} {
		t.Run(phase, func(t *testing.T) {
			ctx := t.Context()
			current := invoicePolicy{Revision: "initial", Rules: []invoiceRule{}}
			if phase == "replacement" {
				// A pre-existing document may have different whitespace and key order.
				current.Revision = "old"
				_, err := db.Exec(`INSERT INTO settings (key, value) VALUES ($1, $2)
					ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`,
					invoicePolicyKey, `{"rules": [], "processing_days": 0, "revision": "old"}`)
				require.NoError(t, err)
			}
			preview, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
			require.NoError(t, err)
			defer func() { _ = preview.Rollback() }()
			before, err := readInvoicePolicy(ctx, preview, false)
			require.NoError(t, err)
			require.Equal(t, current, before)

			// Hold a submission open, including when there is no setting row yet.
			submit, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
			require.NoError(t, err)
			defer func() { _ = submit.Rollback() }()
			locked, err := readInvoicePolicy(ctx, submit, true)
			require.NoError(t, err)
			require.Equal(t, current, locked)

			results := make(chan *httptest.ResponseRecorder, 2)
			for i := range 2 {
				next := current
				next.ProcessingDays = i + 1
				go func() { results <- request(admin, "PUT", policyPath, next) }()
			}
			waitForLocks := func(count int) {
				t.Helper()
				require.Eventually(t, func() bool {
					var waiting int
					err := db.QueryRow("SELECT count(*) FROM pg_locks WHERE NOT granted").Scan(&waiting)
					return err == nil && waiting == count
				}, 2*time.Second, 10*time.Millisecond)
			}
			waitForLocks(2)

			// A submission queued behind the writers must read the new revision,
			// even if its transaction began before the setting existed.
			after, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
			require.NoError(t, err)
			defer func() { _ = after.Rollback() }()
			var observed invoicePolicy
			done := make(chan error, 1)
			go func() {
				p, err := readInvoicePolicy(ctx, after, true)
				observed = p
				done <- err
			}()
			waitForLocks(3)
			require.NoError(t, submit.Commit())
			winner, loser := <-results, <-results
			if winner.Code != http.StatusOK {
				winner, loser = loser, winner
			}
			require.Equal(t, http.StatusOK, winner.Code)
			require.Equal(t, http.StatusConflict, loser.Code)
			require.Contains(t, loser.Body.String(), "INVOICE_POLICY_CONFLICT")

			// The non-locking preview retains its snapshot without blocking the save.
			stillBefore, err := readInvoicePolicy(ctx, preview, false)
			require.NoError(t, err)
			require.Equal(t, before, stillBefore)
			require.NoError(t, preview.Commit())
			var reply struct{ Data invoicePolicy }
			require.NoError(t, json.Unmarshal(winner.Body.Bytes(), &reply))
			require.NotEqual(t, current.Revision, reply.Data.Revision)
			call(t, admin, "GET", policyPath, nil, http.StatusOK, &current)
			require.Equal(t, reply.Data, current)
			require.NoError(t, <-done)
			require.Equal(t, current, observed)
		})
	}
}
