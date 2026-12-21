//go:build integration

package repository

import "testing"

func TestUserListExactIDPostgres(t *testing.T) {
	tx := testEntTx(t)
	checkUserListExactID(t, newUserRepositoryWithSQL(tx.Client(), tx))
}
