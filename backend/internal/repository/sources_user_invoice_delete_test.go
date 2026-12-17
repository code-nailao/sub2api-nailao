package repository

import (
	"net/http"
	"testing"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

func requirePendingInvoiceConflict(t *testing.T, err error) {
	t.Helper()
	require.Equal(t, http.StatusConflict, infraerrors.Code(err))
	require.Equal(t, "USER_INVOICE_CONFLICT", infraerrors.Reason(err))
}

func TestUserDeleteInvoiceFeesSQLite(t *testing.T) {
	ctx := t.Context()
	repo, client := newUserEntRepo(t)
	create := func(name string) int64 {
		t.Helper()
		u, err := client.User.Create().SetEmail(name).SetPasswordHash("hash").Save(ctx)
		require.NoError(t, err)
		return u.ID
	}
	require.NoError(t, repo.Delete(ctx, create("without-extension")))

	blocked, allowed := create("blocked"), create("allowed")
	_, err := client.ExecContext(ctx, `CREATE TABLE sources_invoices (user_id INTEGER, status TEXT, fee_cents INTEGER)`)
	require.NoError(t, err)
	_, err = client.ExecContext(ctx, `INSERT INTO sources_invoices VALUES
		($1,'pending',1), ($2,'pending',0), ($2,'issued',1), ($2,'rejected',1)`, blocked, allowed)
	require.NoError(t, err)

	requirePendingInvoiceConflict(t, repo.Delete(ctx, blocked))
	_, err = repo.GetByID(ctx, blocked)
	require.NoError(t, err)
	require.NoError(t, repo.Delete(ctx, allowed))
	_, err = repo.GetByID(ctx, allowed)
	require.ErrorIs(t, err, service.ErrUserNotFound)
}
