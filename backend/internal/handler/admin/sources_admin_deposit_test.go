package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func (s *stubAdminService) AddUserDeposit(_ context.Context, in service.AdminDepositInput) (*service.User, error) {
	return &service.User{ID: in.UserID, Balance: float64(in.TotalCents) / 100}, nil
}

type depositSpy struct {
	*stubAdminService
	deposits []service.AdminDepositInput
	legacy   int
}

func (s *depositSpy) AddUserDeposit(ctx context.Context, in service.AdminDepositInput) (*service.User, error) {
	s.deposits = append(s.deposits, in)
	return s.stubAdminService.AddUserDeposit(ctx, in)
}

func (s *depositSpy) UpdateUserBalance(ctx context.Context, userID int64, balance float64, operation, notes string) (*service.User, error) {
	s.legacy++
	return s.stubAdminService.UpdateUserBalance(ctx, userID, balance, operation, notes)
}

func TestAdminDepositRequest(t *testing.T) {
	old := service.DefaultIdempotencyCoordinator()
	t.Cleanup(func() { service.SetDefaultIdempotencyCoordinator(old) })
	service.SetDefaultIdempotencyCoordinator(service.NewIdempotencyCoordinator(newMemoryIdempotencyRepoStub(), service.DefaultIdempotencyConfig()))
	spy := &depositSpy{stubAdminService: newStubAdminService()}
	h := &UserHandler{adminService: spy}
	ref := uuid.NewString()
	body := func(op, total, bonus, id string) string {
		return fmt.Sprintf(`{"balance":%s,"operation":%q,"bonus_cents":%s,"credit_ref":%q,"notes":"fixture"}`, total, op, bonus, id)
	}
	post := func(b, key, auth string) int {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/admin/users/1/balance", strings.NewReader(b))
		c.Request.Header.Set("Idempotency-Key", key)
		c.Params = gin.Params{{Key: "id", Value: "1"}}
		c.Set("auth_method", service.AuditAuthMethodJWT)
		c.Set(string(middleware.ContextKeyUserRole), service.RoleAdmin)
		if auth != "missing" {
			c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 2})
		}
		switch auth {
		case "user":
			c.Set(string(middleware.ContextKeyUserRole), service.RoleUser)
		case "key":
			c.Set("auth_method", service.AuditAuthMethodAdminAPIKey)
		case "principal":
			c.Request = c.Request.WithContext(adminaccess.WithPrincipal(c.Request.Context(), &adminaccess.Principal{Policy: adminaccess.Policy{FullAccess: true}}))
		}
		h.UpdateBalance(c)
		return w.Code
	}
	valid := body("add", "0.29", "0", ref)
	for _, b := range []string{
		body("set", "1", "0", ref), body("subtract", "1", "0", ref),
		body("add", "0", "0", ref), body("add", "0.011", "1", ref),
		body("add", "0.29000000000000001", "0", ref), body("add", "1e12", "0", ref),
		body("add", "1", "-1", ref), body("add", "1", "101", ref),
		body("add", "1", "1.5", ref), body("add", "1", "1.0", ref),
		body("add", "1", `"0"`, ref), body("add", "1", "null", ref),
		body("add", "1", "0", "bad"), body("add", "1", "0", uuid.Nil.String()),
		`{"balance":1,"operation":"add","bonus_cents":0}`,
		`{"balance":1,"operation":"add","credit_ref":"` + ref + `"}`,
		`{"balance":1,"operation":"add","bonus_cents":null,"credit_ref":null}`,
	} {
		require.Equal(t, http.StatusBadRequest, post(b, ref, "admin"))
	}
	require.Equal(t, http.StatusBadRequest, post(valid, "", "admin"))
	require.Equal(t, http.StatusBadRequest, post(valid, uuid.NewString(), "admin"))
	require.Empty(t, spy.deposits)
	require.Zero(t, spy.legacy)
	require.Equal(t, http.StatusOK, post(valid, ref, "admin"))
	require.Equal(t, http.StatusOK, post(valid, ref, "admin"))
	for _, auth := range []string{"key", "user", "principal", "missing"} {
		require.Equal(t, http.StatusForbidden, post(valid, ref, auth))
	}
	require.Equal(t, http.StatusConflict, post(body("add", "0.29", "1", ref), ref, "admin"))
	require.Len(t, spy.deposits, 1)
	require.Equal(t, service.AdminDepositInput{AdminID: 2, UserID: 1, TotalCents: 29, CreditRef: uuid.MustParse(ref), Notes: "fixture"}, spy.deposits[0])
	require.Zero(t, spy.legacy)

	const legacy = `{"balance":0.001,"operation":"add","notes":""}`
	var req UpdateBalanceRequest
	require.NoError(t, json.Unmarshal([]byte(legacy), &req))
	encoded, err := json.Marshal(req)
	require.NoError(t, err)
	require.Equal(t, legacy, string(encoded))
	key := uuid.NewString()
	require.Equal(t, http.StatusOK, post(legacy, key, "key"))
	require.Equal(t, http.StatusOK, post(legacy, key, "key"))
	require.Equal(t, 1, spy.legacy)
}
