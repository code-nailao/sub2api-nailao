package sourcesinvoices

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/stretchr/testify/require"
)

const policyPath = "/admin/invoices/policy"

func TestInvoicePolicyMinimumAmount(t *testing.T) {
	const legacy = `{"revision":"initial","processing_days":1,"rules":[]}`
	p, err := decodeInvoicePolicy([]byte(legacy))
	require.NoError(t, err)
	require.EqualValues(t, 10_000, p.MinimumAmountCents)

	doc := func(raw string) []byte {
		return []byte(strings.TrimSuffix(legacy, "}") + `,"minimum_amount_cents":` + raw + `}`)
	}
	for _, cents := range []int64{0, 1, 9_999, 10_000, 99_999_999_999} {
		p, err := decodeInvoicePolicy(doc(fmt.Sprint(cents)))
		require.NoError(t, err)
		require.Equal(t, cents, p.MinimumAmountCents)
	}
	admin := routes(New(nil), 1, domain.RoleAdmin)
	for _, raw := range []string{
		"null", "-1", "1.5", "1.0", "1e2", "100000000000", "9223372036854775808",
		`"0"`, "false", "[]", "{}", `1,"minimum_amount_cents":0`,
	} {
		_, err := decodeInvoicePolicy(doc(raw))
		require.ErrorIs(t, err, errInput, raw)
		res := request(admin, "PUT", policyPath, json.RawMessage(doc(raw)))
		require.Equal(t, http.StatusBadRequest, res.Code, raw)
	}
}

func TestInvoicePolicyRequiresCompleteDocument(t *testing.T) {
	const normal = `{"id":"A","seller":"default","item":"甲","category":"normal","tax_bps":0,"enabled":true}`
	const disabled = `{"id":"B","seller":"default","item":"乙","category":"normal","tax_bps":null,"enabled":false}`
	const doc = `{"revision":"initial","processing_days":0,"rules":[` + normal + "," + disabled + `]}`
	change := func(before, after string) string { return strings.Replace(doc, before, after, 1) }

	p, err := decodeInvoicePolicy([]byte(doc))
	require.NoError(t, err)
	require.Equal(t, new(0), p.Rules[0].TaxBPS)
	require.Nil(t, p.Rules[1].TaxBPS)
	require.False(t, p.Rules[1].Enabled)

	for name, raw := range map[string]string{
		"not an object":           "[]",
		"trailing":                doc + "{}",
		"oversized":               doc + strings.Repeat(" ", maxInvoicePolicyBytes),
		"invalid utf8":            change("default", "\xff"),
		"unknown field":           change(`"revision"`, `"extra":0,"revision"`),
		"unknown rule field":      change(`"id":"B"`, `"id":"B","extra":null`),
		"ambiguous rules":         change(`"rules":`, `"rules":[],"rules":`),
		"ambiguous tax":           change(`"tax_bps":0`, `"tax_bps":0,"\u0074ax_bps":null`),
		"wrong case":              change(`"tax_bps"`, `"TAX_BPS"`),
		"missing revision":        change(`"revision":"initial",`, ""),
		"blank revision":          change("initial", " "),
		"null revision":           change(`"initial"`, "null"),
		"missing days":            change(`"processing_days":0,`, ""),
		"null days":               change(`"processing_days":0`, `"processing_days":null`),
		"fractional days":         change(`"processing_days":0`, `"processing_days":1.5`),
		"negative days":           change(`"processing_days":0`, `"processing_days":-1`),
		"too many days":           change(`"processing_days":0`, `"processing_days":91`),
		"missing rules":           `{"revision":"initial","processing_days":0}`,
		"null rules":              `{"revision":"initial","processing_days":0,"rules":null}`,
		"null rule":               change(disabled, "null"),
		"missing ID":              change(`"id":"B",`, ""),
		"missing seller":          change(`"seller":"default",`, ""),
		"missing item":            change(`"item":"乙",`, ""),
		"missing category":        change(`"category":"normal",`, ""),
		"null display flag":       change(`"enabled":true`, `"show_tax_rate":null,"enabled":true`),
		"nonboolean display flag": change(`"enabled":true`, `"show_tax_rate":1,"enabled":true`),
		"null fee":                change(`"enabled":true`, `"fee_bps":null,"enabled":true`),
		"fractional fee":          change(`"enabled":true`, `"fee_bps":0.1,"enabled":true`),
		"string fee":              change(`"enabled":true`, `"fee_bps":"100","enabled":true`),
		"missing tax":             change(`"tax_bps":null,`, ""),
		"string tax":              change(`"tax_bps":null`, `"tax_bps":"0"`),
		"fractional tax":          change(`"tax_bps":null`, `"tax_bps":0.5`),
		"missing enabled":         change(`,"enabled":false`, ""),
		"null enabled":            change("false", "null"),
		"string enabled":          change("false", `"false"`),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := decodeInvoicePolicy([]byte(raw))
			require.ErrorIs(t, err, errInput)
		})
	}

	admin := routes(New(nil), 1, domain.RoleAdmin)
	for _, raw := range []string{change(`"tax_bps":null,`, ""), doc + strings.Repeat(" ", maxInvoicePolicyBytes)} {
		res := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPut, policyPath, strings.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		admin.ServeHTTP(res, req)
		require.Equal(t, http.StatusBadRequest, res.Code)
		require.NotContains(t, res.Body.String(), "fixture")
		require.Contains(t, res.Header().Get("Cache-Control"), "no-store")
	}
}

func TestInvoicePolicyRuleValidation(t *testing.T) {
	normal := invoiceRule{ID: "A_1-", Seller: "tech", Item: "乙", Category: "normal", Enabled: true}
	special := invoiceRule{ID: "B", Seller: "tech", Item: "乙 ", Category: "special", TaxBPS: new(1), Enabled: true}
	decodeRules := func(rules ...invoiceRule) (invoicePolicy, error) {
		t.Helper()
		data, err := json.Marshal(invoicePolicy{Revision: "initial", ProcessingDays: 90, Rules: rules})
		require.NoError(t, err)
		return decodeInvoicePolicy(data)
	}
	got, err := decodeRules(normal, special)
	require.NoError(t, err)
	require.Equal(t, 90, got.ProcessingDays)
	require.Equal(t, normal, got.Rules[0])
	require.Equal(t, normal.Seller, got.Rules[1].Seller)
	require.Equal(t, normal.Item, got.Rules[1].Item)
	require.Equal(t, new(1), got.Rules[1].TaxBPS)

	extra := normal
	extra.ID, extra.FeeBPS, extra.ShowTaxRate = "C", 500, true
	zero := normal
	zero.ID, zero.TaxBPS = "D", new(0)
	multi, err := decodeRules(normal, extra, zero)
	require.NoError(t, err)
	require.Equal(t, []invoiceRule{normal, extra, zero}, multi.Rules)

	for name, invalid := range map[string]func(*invoiceRule){
		"duplicate ID":             func(r *invoiceRule) { r.ID = normal.ID },
		"bad ID":                   func(r *invoiceRule) { r.ID = "a.b" },
		"long ID":                  func(r *invoiceRule) { r.ID = strings.Repeat("a", 65) },
		"free-form seller":         func(r *invoiceRule) { r.Seller = "Private Company" },
		"blank seller":             func(r *invoiceRule) { r.Seller = "　" },
		"long seller":              func(r *invoiceRule) { r.Seller = strings.Repeat("甲", 81) },
		"blank item":               func(r *invoiceRule) { r.Item = " " },
		"long item":                func(r *invoiceRule) { r.Item = strings.Repeat("乙", 61) },
		"control":                  func(r *invoiceRule) { r.Item = "a\nb" },
		"unknown category":         func(r *invoiceRule) { r.Category = "other" },
		"duplicate after trimming": func(r *invoiceRule) { r.Category, r.TaxBPS, r.ShowTaxRate = "normal", nil, true },
		"exempt special":           func(r *invoiceRule) { r.TaxBPS = nil },
		"zero special":             func(r *invoiceRule) { r.TaxBPS = new(0) },
		"negative":                 func(r *invoiceRule) { r.TaxBPS = new(-1) },
		"negative fee":             func(r *invoiceRule) { r.FeeBPS = -1 },
		"overflow fee":             func(r *invoiceRule) { r.FeeBPS = 10001 },
		"too large":                func(r *invoiceRule) { r.TaxBPS = new(10_001) },
	} {
		t.Run(name, func(t *testing.T) {
			r := special
			r.Enabled = false
			invalid(&r)
			_, err := decodeRules(normal, r)
			require.ErrorIs(t, err, errInput)
		})
	}
	normal.Enabled = false
	_, err = decodeRules(normal, special)
	require.ErrorIs(t, err, errInput)
	_, err = decodeRules(normal)
	require.ErrorIs(t, err, errInput)

	rules := make([]invoiceRule, 33)
	for i := range rules {
		rules[i] = invoiceRule{
			ID: fmt.Sprintf("R%063d", i), Seller: "tech",
			Item: fmt.Sprintf("%02d", i) + strings.Repeat("乙", 58), Category: "normal",
			TaxBPS: new(10_000), Enabled: i == 0,
		}
	}
	got, err = decodeRules(rules[:32]...)
	require.NoError(t, err)
	require.Equal(t, rules[:32], got.Rules)
	_, err = decodeRules(rules...)
	require.ErrorIs(t, err, errInput)
}
