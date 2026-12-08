package admin

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type walletCleanupHandlerRepository struct {
	service.WalletRegistryRepository
	input service.WalletProfileCleanupInput
	err   error
	calls int
}

func (r *walletCleanupHandlerRepository) CleanupHistoricalProfile(_ context.Context, input service.WalletProfileCleanupInput) error {
	r.calls++
	r.input = input
	return r.err
}

func TestWalletCleanupHandlerRequiresExplicitMemberRevisionsAndFullAdmin(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const valid = `{"id":"sub:fixture","revision":3,"expected_name":"Before","member_revisions":{"1":4}}`
	for _, tc := range []struct {
		label, body   string
		restricted    bool
		err           error
		status, calls int
	}{
		{"reviewed profile", valid, false, nil, http.StatusOK, 1},
		{"explicit empty members", `{"id":"sub:fixture","revision":3,"expected_name":"Before","member_revisions":{}}`, false, nil, http.StatusOK, 1},
		{"missing members", `{"id":"sub:fixture","revision":3,"expected_name":"Before"}`, false, nil, http.StatusBadRequest, 0},
		{"null members", `{"id":"sub:fixture","revision":3,"expected_name":"Before","member_revisions":null}`, false, nil, http.StatusBadRequest, 0},
		{"missing expected name", `{"id":"sub:fixture","revision":3,"member_revisions":{}}`, false, nil, http.StatusBadRequest, 0},
		{"invalid revision", `{"id":"sub:fixture","revision":0,"expected_name":"Before","member_revisions":{}}`, false, nil, http.StatusBadRequest, 0},
		{"negative member revision", `{"id":"sub:fixture","revision":3,"expected_name":"Before","member_revisions":{"1":-1}}`, false, nil, http.StatusBadRequest, 0},
		{"unknown field", `{"id":"sub:fixture","revision":3,"expected_name":"Before","member_revisions":{},"force":true}`, false, nil, http.StatusBadRequest, 0},
		{"multiple objects", valid + `{}`, false, nil, http.StatusBadRequest, 0},
		{"restricted key", valid, true, nil, http.StatusForbidden, 0},
		{"wallet changed", valid, false, service.ErrWalletRegistryConflict, http.StatusConflict, 1},
	} {
		t.Run(tc.label, func(t *testing.T) {
			repo := &walletCleanupHandlerRepository{err: tc.err}
			reader := service.NewAccountWalletReader(nil)
			t.Cleanup(reader.Stop)
			reader.Manager = &service.WalletManager{Repo: repo}
			h := &AccountHandler{automaticWallet: reader}
			rec := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(rec)
			c.Request = httptest.NewRequest(http.MethodPost, "/wallet-settings/cleanup", strings.NewReader(tc.body))
			if tc.restricted {
				c.Request = c.Request.WithContext(adminaccess.WithPrincipal(c.Request.Context(), &adminaccess.Principal{}))
			}
			h.CleanupHistoricalWallet(c)
			require.Equal(t, tc.status, rec.Code)
			require.Equal(t, tc.calls, repo.calls)
			if tc.status == http.StatusOK {
				var payload struct {
					Data struct {
						ID      string `json:"id"`
						Deleted bool   `json:"deleted"`
					} `json:"data"`
				}
				require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &payload))
				require.Equal(t, "sub:fixture", payload.Data.ID)
				require.True(t, payload.Data.Deleted)
				if tc.body == valid {
					require.Equal(t, map[int64]int64{1: 4}, repo.input.MemberRevisions)
				}
			}
		})
	}
}
