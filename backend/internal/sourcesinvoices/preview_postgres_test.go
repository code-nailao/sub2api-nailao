//go:build integration

package sourcesinvoices

import (
	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/stretchr/testify/require"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestInvoicePolicyRateDisplayAndMultipleRates(t *testing.T) {
	db := postgres(t)
	seed(t, db)
	h := New(db)
	admin := routes(h, 3, domain.RoleAdmin)
	user := routes(h, 1, domain.RoleUser)
	rule := invoiceRule{ID: "basic", Seller: "default", Item: "示例", Category: "normal", TaxBPS: new(100), FeeBPS: 500, Enabled: true}
	p := invoicePolicy{Revision: "initial", MinimumAmountCents: 0, Rules: []invoiceRule{rule}}
	preview := func() invoiceQuote {
		t.Helper()
		var q invoiceQuote
		call(t, user, "POST", "/invoices/preview", map[string]any{"order_ids": []int64{1}}, 200, &q)
		return q
	}
	call(t, admin, "PUT", policyPath, p, 200, &p)
	before := preview()
	require.Len(t, before.Options, 1)
	require.False(t, before.Options[0].ShowTaxRate)
	p.Rules[0].ShowTaxRate = true
	call(t, admin, "PUT", policyPath, p, 200, &p)
	after := preview()
	require.True(t, after.Options[0].ShowTaxRate)
	require.Equal(t, before.Options[0].FeeCents, after.Options[0].FeeCents)
	require.Equal(t, before.Options[0].TaxCents, after.Options[0].TaxCents)
	rule.ID, rule.FeeBPS = "another", 600
	p.Rules = append(p.Rules, rule)
	call(t, admin, "PUT", policyPath, p, 200, &p)
	q := preview()
	require.Len(t, q.Options, 2)
	require.NotEqual(t, q.Options[0].RuleID, q.Options[1].RuleID)
	require.NotEqual(t, q.Options[0].FeeCents, q.Options[1].FeeCents)
}

func TestPreviewCapturesOnlyCurrentReviewedTerms(t *testing.T) {
	db := postgres(t)
	seed(t, db)
	store := &attachmentBucket{objects: map[string][]byte{}}
	h := NewWithStorage(db, store)
	user, other, admin := routes(h, 1, domain.RoleUser), routes(h, 2, domain.RoleUser), routes(h, 3, domain.RoleAdmin)
	var buyer, person header
	call(t, user, "POST", "/invoices/headers", header{Kind: "company", Name: "示例企业", Tax: "123456789012345"}, 200, &buyer)
	call(t, user, "POST", "/invoices/headers", header{Kind: "person", Name: "示例"}, 200, &person)
	const policyURL = "/admin/invoices/policy"
	const previewURL = "/invoices/preview"
	rate := 600
	policy := invoicePolicy{Revision: "initial", ProcessingDays: 4, MinimumAmountCents: 0, Rules: []invoiceRule{
		{ID: "personal", Category: "normal", Seller: "default", Item: "服务", Enabled: true},
		{ID: "enterprise", Category: "special", Seller: "default", Item: "技术服务", TaxBPS: &rate, Enabled: true},
		{ID: "inactive", Category: "normal", Seller: "tech", Item: "服务", Enabled: false},
	}}
	call(t, admin, "PUT", policyURL, policy, 200, &policy)
	ids := []int64{1, -3, -5, 1}
	input := map[string]any{"order_ids": ids}
	call(t, user, "POST", previewURL, map[string]any{"order_ids": []int64{2}}, 409, nil)
	call(t, user, "POST", previewURL, map[string]any{"order_ids": []int64{3}}, 409, nil)
	call(t, other, "POST", previewURL, input, 409, nil)
	call(t, user, "POST", previewURL, map[string]any{"order_ids": ids, "tax_bps": 0}, 400, nil)
	var q invoiceQuote
	call(t, user, "POST", previewURL, input, 200, &q)
	require.Len(t, q.Lines, 3)
	require.Len(t, q.Headers, 2)
	require.Len(t, q.Options, 2)
	for _, option := range q.Options {
		require.Empty(t, option.Seller)
	}
	require.NotContains(t, request(user, "POST", previewURL, input).Body.String(), `"seller"`)
	require.Nil(t, q.Options[0].TaxBPS)
	require.Equal(t, int64(719+500+301), q.AmountCents)
	require.Equal(t, int64(1434), q.Options[1].NetCents)
	require.Equal(t, int64(86), q.Options[1].TaxCents)
	require.Equal(t, q.AmountCents, q.Options[1].TaxCents+q.Options[1].NetCents)
	var pending int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM sources_invoice_orders").Scan(&pending))
	require.Zero(t, pending)
	a := application{OrderIDs: ids, HeaderID: buyer.ID, Email: "review@example.invalid"}
	call(t, user, "POST", "/invoices", a, 409, nil)
	selectHeader := func(id int64) {
		for _, r := range q.Headers {
			if r.ID == id {
				a.HeaderID = id
				if a.RuleID != "" {
					a.RuleID = q.Options[1].RuleID
				}
				a.PreviewRevision = r.PreviewRevision
				a.RequestID = q.RequestID
				return
			}
		}
		t.Fatal("missing header")
	}
	selectHeader(person.ID)
	a.RuleID = q.Options[1].RuleID
	call(t, user, "POST", "/invoices", a, 400, nil)
	selectHeader(buyer.ID)
	a.RuleID = "unlisted"
	call(t, user, "POST", "/invoices", a, 400, nil)
	a.RuleID = q.Options[1].RuleID
	// Another administrator edits the rules after the preview.
	policy.ProcessingDays++
	call(t, admin, "PUT", policyURL, policy, 200, &policy)
	call(t, user, "POST", "/invoices", a, 409, nil)
	call(t, user, "POST", previewURL, input, 200, &q)
	selectHeader(buyer.ID)
	execSQL(t, db, "UPDATE sources_invoice_headers SET name='更名示例' WHERE kind='company'")
	call(t, user, "POST", "/invoices", a, 409, nil)
	call(t, user, "POST", previewURL, input, 200, &q)
	selectHeader(buyer.ID)
	a.OrderIDs = []int64{-5, 1}
	call(t, user, "POST", "/invoices", a, 409, nil)
	a.OrderIDs = []int64{-5, 1, -3}
	call(t, user, "POST", "/invoices", a, 200, nil)
	call(t, user, "POST", "/invoices", a, 409, nil)
	call(t, user, "POST", previewURL, input, 409, nil)
	policy.Rules = []invoiceRule{}
	call(t, admin, "PUT", policyURL, policy, 200, nil)
	var result struct {
		Items []struct{ Terms invoiceTerms }
	}
	call(t, user, "GET", "/invoices", nil, 200, &result)
	require.Len(t, result.Items, 1)
	require.Empty(t, result.Items[0].Terms.RuleID)
	q.Options[1].RuleID = ""
	require.Equal(t, q.Options[1], result.Items[0].Terms)
	require.Equal(t, 5, result.Items[0].Terms.ProcessingDays)
	call(t, admin, "PATCH", "/admin/invoices/1", decision{Status: "issued", Number: "TEST"}, 400, nil)
	files := map[string][]byte{"example.pdf": invoiceTestPDF(false, false)}
	deny := httptest.NewRecorder()
	admin.ServeHTTP(deny, deliveryRequest(t, "TEST", "", files))
	require.Equal(t, 400, deny.Code)
	require.Empty(t, store.objects)
	allow := httptest.NewRecorder()
	admin.ServeHTTP(allow, deliveryRequest(t, "TEST", "", files, true))
	require.Equal(t, 200, allow.Code)
	require.Len(t, store.objects, 2)
	var changed bool
	require.NoError(t, db.QueryRow("SELECT EXISTS (SELECT 1 FROM users WHERE balance<>0)").Scan(&changed))
	require.False(t, changed)
	// Never expose free-form seller names or operator-only rule IDs from a
	// previously imported snapshot. The buyer remains visible to its owner.
	execSQL(t, db, `UPDATE sources_invoices SET terms=terms||'{"seller":"INTERNAL_SELLER","rule_id":"INTERNAL_ID","comment":"INTERNAL_FIELD"}'::jsonb`)
	for _, endpoint := range []struct {
		router http.Handler
		path   string
	}{{user, "/invoices"}, {admin, "/admin/invoices"}} {
		reply := request(endpoint.router, "GET", endpoint.path, nil)
		require.Equal(t, http.StatusOK, reply.Code)
		require.NotContains(t, reply.Body.String(), "INTERNAL_")
		if endpoint.path == "/admin/invoices" {
			require.Contains(t, reply.Body.String(), `"seller":"other"`)
		} else {
			require.NotContains(t, reply.Body.String(), `"seller"`)
		}
	}
}
