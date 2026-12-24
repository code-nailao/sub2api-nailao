package admin

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestAccountQualityRestrictedAdminDenied(t *testing.T) {
	h := &AccountHandler{}
	for _, handler := range []gin.HandlerFunc{
		h.QualityBatch, h.ProbeDefaults, h.PreviewProbePlans, h.ApplyProbePlans,
		h.ProbeBanks, h.SaveProbeBank, h.DeleteProbeBank,
		h.ProbeDetails, h.SaveProbePlan, h.RunProbe, h.AcknowledgeProbe,
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		req := httptest.NewRequest(http.MethodPost, "/", nil)
		c.Request = req.WithContext(adminaccess.WithPrincipal(req.Context(), &adminaccess.Principal{
			Policy: adminaccess.Policy{Rules: []adminaccess.Rule{{AllGroups: true, Permissions: []string{"accounts.read"}}}},
		}))
		handler(c)
		require.Equal(t, http.StatusForbidden, w.Code)
		require.Equal(t, "no-store", w.Header().Get("Cache-Control"))
	}
}

func TestAccountQualityRunInputCannotSupplyQuestionOrAnswer(t *testing.T) {
	for _, tc := range []struct {
		body  string
		valid bool
	}{
		{`{"bank_id":2,"model":"test","confirm_cost":true}`, true},
		{`{"bank_ids":[2,3],"model":"test","confirm_cost":true}`, true},
		{`{"answer":"injected"}`, false},
		{`{"question":{"prompt":"untrusted"}}`, false},
		{`{"bank_ids":[2,3]}{}`, false},
		{`{"model":"` + strings.Repeat("x", 4096) + `"}`, false},
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tc.body))
		var input service.ProbeRunInput
		require.Equal(t, tc.valid, qualityJSON(c, &input, 4096))
		if !tc.valid {
			require.Equal(t, http.StatusBadRequest, w.Code)
		}
	}
}
