package service

import (
	"context"
	"encoding/json"
	"math"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
)

func testRechargePolicyConfig(t *testing.T, policies map[string]RechargeMethodPolicy) *PaymentConfig {
	t.Helper()
	methods, err := normalizeRechargeMethodPolicies(policies)
	require.NoError(t, err)
	return &PaymentConfig{
		BalanceRechargeMultiplier: 1.25,
		RechargeFeeRate:           2,
		RechargeBonusMode:         RechargeBonusModeBonus,
		RechargeBonusTiers:        []RechargeBonusTier{{MinAmount: 0, BonusPercent: 10}},
		RechargeBonusNotice:       "Global bonus notice",
		RechargeMethodPolicies:    &RechargeMethodPolicies{SchemaVersion: rechargeMethodPolicySchemaVersion, Methods: methods},
	}
}

func TestRechargeMethodPolicyResolution(t *testing.T) {
	t.Parallel()
	zero := 0.0
	cfg := testRechargePolicyConfig(t, map[string]RechargeMethodPolicy{
		"alipay_direct": {FeeMode: "override", FeeRate: &zero},
		"wxpay":         {BenefitMode: "off"},
		"synthetic_one": {BenefitMode: "bonus", BenefitTiers: []RechargeBonusTier{{MinAmount: 10, BonusPercent: 20}, {MinAmount: 1, BonusPercent: 5}}, NoticeMode: "override", Notice: "Method notice"},
		"synthetic_two": {NoticeMode: "override"},
	})

	_, inherited, err := ResolveRechargeMethodPolicy(cfg, "wxpay_other")
	require.NoError(t, err)
	require.Equal(t, 2.0, inherited.FeeRate)
	require.Equal(t, "global", inherited.FeeSource)
	require.Equal(t, "off", inherited.BenefitMode)
	require.Equal(t, "method", inherited.BenefitSource)
	require.Empty(t, inherited.Notice, "a global bonus notice must not advertise a benefit that the method disabled")
	require.Equal(t, "method", inherited.NoticeSource)
	ch := CheckoutRechargeMethodPolicies(cfg, map[string]MethodLimits{"alipay": {}, "synthetic_one": {}, "synthetic_two": {}, "synthetic_three": {}})
	require.Len(t, ch, 4)
	require.Zero(t, ch["alipay"].FeeRate)
	require.Equal(t, "method", ch["alipay"].FeeSource)
	require.Equal(t, "bonus", ch["alipay"].BenefitMode)
	require.Equal(t, "global", ch["alipay"].BenefitSource)
	require.Equal(t, "Global bonus notice", ch["alipay"].Notice)
	require.Equal(t, "Method notice", ch["synthetic_one"].Notice)
	require.Equal(t, "method", ch["synthetic_one"].NoticeSource)
	require.Equal(t, []RechargeBonusTier{{MinAmount: 1, BonusPercent: 5}, {MinAmount: 10, BonusPercent: 20}}, ch["synthetic_one"].BenefitTiers)
	require.Empty(t, ch["synthetic_two"].Notice, "an explicit empty notice hides the global notice")
	require.Equal(t, "global", ch["synthetic_three"].NoticeSource)

	resolved, _, err := ResolveRechargeMethodPolicy(cfg, "synthetic_one")
	require.NoError(t, err)
	require.Equal(t, cfg.BalanceRechargeMultiplier, resolved.BalanceRechargeMultiplier)
	resolved.RechargeBonusTiers[0].BonusPercent = 99
	ch["synthetic_three"].BenefitTiers[0].BonusPercent = 99
	require.Equal(t, 5.0, cfg.RechargeMethodPolicies.Methods["synthetic_one"].BenefitTiers[0].BonusPercent)
	require.Equal(t, 10.0, cfg.RechargeBonusTiers[0].BonusPercent)
}

func TestRechargeMethodPolicyValidation(t *testing.T) {
	t.Parallel()
	badFraction := 1.001
	badFee := math.NaN()
	zero := 0.0
	for _, tc := range []struct {
		name    string
		methods map[string]RechargeMethodPolicy
	}{
		{"missing methods", nil},
		{"invalid id", map[string]RechargeMethodPolicy{"not a method": {}}},
		{"ambiguous alias", map[string]RechargeMethodPolicy{"card": {}, "stripe": {}}},
		{"fee missing", map[string]RechargeMethodPolicy{"stripe": {FeeMode: "override"}}},
		{"fee conflicts", map[string]RechargeMethodPolicy{"stripe": {FeeRate: &zero}}},
		{"fee precision", map[string]RechargeMethodPolicy{"stripe": {FeeMode: "override", FeeRate: &badFraction}}},
		{"invalid fee", map[string]RechargeMethodPolicy{"stripe": {FeeMode: "override", FeeRate: &badFee}}},
		{"tiers without mode", map[string]RechargeMethodPolicy{"stripe": {BenefitMode: "off", BenefitTiers: []RechargeBonusTier{{BonusPercent: 5}}}}},
		{"duplicate tiers", map[string]RechargeMethodPolicy{"stripe": {BenefitMode: "bonus", BenefitTiers: []RechargeBonusTier{{BonusPercent: 5}, {BonusPercent: 8}}}}},
		{"discount cannot make a free payment", map[string]RechargeMethodPolicy{"stripe": {BenefitMode: "discount", BenefitTiers: []RechargeBonusTier{{BonusPercent: 100}}}}},
		{"notice without override", map[string]RechargeMethodPolicy{"stripe": {Notice: "unexpected notice"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := normalizeRechargeMethodPolicies(tc.methods)
			require.Equal(t, "INVALID_RECHARGE_METHOD_POLICIES", infraerrors.Reason(err))
		})
	}
	var req UpdateRechargeMethodPoliciesRequest
	for _, raw := range []string{
		`{"revision":"r","methods":{"stripe":{},"stripe":{"fee_mode":"override","fee_rate":0}}}`,
		`{"revision":"r","methods":{"stripe":{"fee_mode":"override","fee_mode":"inherit"}}}`,
		`{"revision":"r","methods":{"stripe":{"fee_type":"override"}}}`,
	} {
		require.Error(t, json.Unmarshal([]byte(raw), &req))
	}
	require.NoError(t, json.Unmarshal([]byte(`{"revision":"r","methods":{"stripe":{"fee_mode":"override","fee_rate":0}}}`), &req))
	require.NotNil(t, req.Methods["stripe"].FeeRate)
	require.Equal(t, 0.0, *req.Methods["stripe"].FeeRate)
}

func TestRechargeMethodPolicyCorruptionFailsClosed(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{
		"",
		`{"schema_version":2,"methods":{}}`,
		`{"schema_version":1,"methods":null}`,
		`{"schema_version":1,"methods":{"card":{},"stripe":{}}}`,
		`{"schema_version":1,"methods":{"stripe":{"fee_mode":"override"}}}`,
	} {
		repo := &paymentConfigSettingRepoStub{values: map[string]string{SettingRechargeMethodPolicies: raw, SettingRechargeFeeRate: "2.1"}}
		svc := NewPaymentConfigService(nil, repo, nil)
		cfg, err := svc.GetPaymentConfig(context.Background())
		require.NoError(t, err, "subscriptions and legacy settings remain readable")
		require.InDelta(t, 2.1, cfg.RechargeFeeRate, 1e-12)
		require.Empty(t, CheckoutRechargeMethodPolicies(cfg, map[string]MethodLimits{"stripe": {}}))
		_, err = svc.GetRechargeMethodPolicies(context.Background())
		require.Equal(t, "RECHARGE_METHOD_POLICIES_UNAVAILABLE", infraerrors.Reason(err))
		q, err := QuoteRechargePricing(cfg, 10, payment.TypeStripe, "USD", []string{payment.TypeStripe})
		require.Nil(t, q)
		require.Equal(t, "RECHARGE_METHOD_POLICIES_UNAVAILABLE", infraerrors.Reason(err))
	}
}

func TestRechargePricingInheritedParity(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{RechargeBonusModeBonus, RechargeBonusModeDiscount} {
		for _, currency := range []string{"USD", "JPY"} {
			for _, amount := range []float64{1, 4, 11, 15} {
				cfg := testRechargePolicyConfig(t, map[string]RechargeMethodPolicy{})
				cfg.RechargeBonusMode = mode
				cfg.RechargeBonusTiers[0].MinAmount = 11
				want := quoteRechargeBonus(cfg, amount, currency)
				wantTotal, _, err := calculateCreateOrderPayAmount(want.PayBase, cfg.RechargeFeeRate, currency)
				require.NoError(t, err)
				q, err := QuoteRechargePricing(cfg, amount, "card", currency, []string{"stripe"})
				require.NoError(t, err)
				credited, payBase, bonus, fee, _, err := rechargePricingAmounts(q)
				require.NoError(t, err)
				require.Equal(t, want.Credited, credited)
				require.Equal(t, want.PayBase, payBase)
				require.Equal(t, want.Bonus, bonus)
				require.Equal(t, q.CreditedAmount, decimal.RequireFromString(q.BaseCredit).Add(decimal.RequireFromString(q.BonusAmount)).StringFixed(2))
				require.Equal(t, cfg.RechargeFeeRate, fee)
				require.Equal(t, wantTotal, q.PayAmount)
				require.Equal(t, "stripe", q.PaymentType)
				require.NoError(t, ValidateRechargePricingConfirmation(cfg, q, ""))
			}
		}
	}
}

func TestRechargePricingOverridesAndConfirmation(t *testing.T) {
	t.Parallel()
	zero, fee := 0.0, 1.25
	cfg := testRechargePolicyConfig(t, map[string]RechargeMethodPolicy{
		"alipay": {FeeMode: "override", FeeRate: &zero, BenefitMode: "off"},
		"stripe": {FeeMode: "override", FeeRate: &fee, BenefitMode: "discount", BenefitTiers: []RechargeBonusTier{{MinAmount: 10, BonusPercent: 15}}},
	})
	q, err := QuoteRechargePricing(cfg, 10, "alipay_direct", "CNY", []string{"synthetic_route"})
	require.NoError(t, err)
	require.Equal(t, "12.50", q.BaseCredit)
	require.Equal(t, "12.50", q.CreditedAmount)
	require.Equal(t, "0.00", q.BonusAmount)
	require.Equal(t, "10.00", q.PayAmount)
	require.Equal(t, "0.00", q.FeeAmount)
	require.Equal(t, "off", q.BenefitMode)
	require.Equal(t, "RECHARGE_QUOTE_CHANGED", infraerrors.Reason(ValidateRechargePricingConfirmation(cfg, q, "")))
	require.NoError(t, ValidateRechargePricingConfirmation(cfg, q, q.Fingerprint))

	discount, err := QuoteRechargePricing(cfg, 10, "stripe", "USD", []string{"stripe"})
	require.NoError(t, err)
	require.Equal(t, "8.50", discount.PayBase)
	require.Equal(t, "0.11", discount.FeeAmount, "fees round up on the discounted base")
	require.Equal(t, "8.61", discount.PayAmount)
	require.Equal(t, "12.50", discount.CreditedAmount)
	require.Equal(t, "10.63", discount.BaseCredit)
	require.Equal(t, "1.87", discount.BonusAmount, "discount creates free credit without adding a second benefit")
	require.Equal(t, "15", discount.BenefitPercent)
	require.Equal(t, "1.25", discount.BalanceRechargeMultiplier)
	require.Equal(t, "RECHARGE_QUOTE_CHANGED", infraerrors.Reason(ValidateRechargePricingConfirmation(cfg, discount, q.Fingerprint)))

	belowTier := testRechargePolicyConfig(t, map[string]RechargeMethodPolicy{
		"stripe": {BenefitMode: "discount", BenefitTiers: []RechargeBonusTier{{MinAmount: 10, BonusPercent: 15}}},
	})
	belowTier.RechargeBonusTiers[0].MinAmount = 10
	unchanged, err := QuoteRechargePricing(belowTier, 9, "stripe", "USD", []string{"stripe"})
	require.NoError(t, err)
	require.NoError(t, ValidateRechargePricingConfirmation(belowTier, unchanged, ""), "different policies can yield the exact same current legacy quote")
}

func TestRechargePricingFingerprintChangesOnlyWithEffectiveInputs(t *testing.T) {
	t.Parallel()
	fee := 1.25
	cfg := testRechargePolicyConfig(t, map[string]RechargeMethodPolicy{
		"stripe": {FeeMode: "override", FeeRate: &fee, BenefitMode: "off"},
	})
	quote := func(amount float64, method, currency string, route ...string) *RechargePricing {
		t.Helper()
		q, err := QuoteRechargePricing(cfg, amount, method, currency, route)
		require.NoError(t, err)
		return q
	}
	before := quote(10, " link ", "usd", "b", "a", "a")
	require.Len(t, before.Fingerprint, 64)
	require.Equal(t, before.Fingerprint, quote(10, "stripe", "USD", "a", "b").Fingerprint)
	cfg.RechargeFeeRate = 5
	cfg.RechargeBonusTiers[0].BonusPercent = 13
	cfg.RechargeMethodPolicies.Methods["alipay"] = RechargeMethodPolicy{BenefitMode: "off"}
	require.Equal(t, before.Fingerprint, quote(10, "stripe", "USD", "a", "b").Fingerprint, "bypassed global rules and unrelated methods do not change a quote")
	require.NotEqual(t, before.Fingerprint, quote(10, "stripe", "USD", "a").Fingerprint)
	require.NotEqual(t, before.Fingerprint, quote(10, "stripe", "CAD", "a", "b").Fingerprint)
	require.NotEqual(t, before.Fingerprint, quote(11, "stripe", "USD", "a", "b").Fingerprint)
	cfg.BalanceRechargeMultiplier = 1.5
	after := quote(10, "stripe", "USD", "a", "b")
	require.Equal(t, before.PayAmount, after.PayAmount)
	require.NotEqual(t, before.Fingerprint, after.Fingerprint)
	require.Equal(t, "RECHARGE_QUOTE_CHANGED", infraerrors.Reason(ValidateRechargePricingConfirmation(cfg, after, before.Fingerprint)))
}

func TestRechargePricingRejectsUnfreezableAmounts(t *testing.T) {
	t.Parallel()
	cfg := &PaymentConfig{BalanceRechargeMultiplier: 1}
	for _, tc := range []struct {
		amount   float64
		currency string
	}{
		{math.Inf(1), "USD"},
		{1.25, "JPY"},
		{1.234, "KWD"}, // the existing order column cannot freeze three decimals
		{1e19, "USD"},
	} {
		q, err := QuoteRechargePricing(cfg, tc.amount, "stripe", tc.currency, []string{"stripe"})
		require.Nil(t, q)
		require.Equal(t, "INVALID_AMOUNT", infraerrors.Reason(err))
	}
	q, err := QuoteRechargePricing(cfg, 1.23, "stripe", "KWD", []string{"stripe"})
	require.NoError(t, err)
	require.Equal(t, "1.230", q.PayAmount)
}

func TestRechargeMethodSingleBonusReplacesGlobalBonus(t *testing.T) {
	zero := 0.0
	cfg := testRechargePolicyConfig(t, map[string]RechargeMethodPolicy{
		"usdt_bsc": {FeeMode: "override", FeeRate: &zero, BenefitMode: "bonus", BenefitTiers: []RechargeBonusTier{{MinAmount: 0, BonusPercent: 1}}},
	})
	cfg.BalanceRechargeMultiplier = 1
	cfg.RechargeBonusTiers = []RechargeBonusTier{{MinAmount: 0, BonusPercent: 10}}
	q, err := QuoteRechargePricing(cfg, 100, "usdt_bsc", "CNY", []string{"bepusdt"})
	require.NoError(t, err)
	require.Equal(t, "100.00", q.PayAmount)
	require.Equal(t, "0.00", q.FeeAmount)
	require.Equal(t, "1.00", q.BonusAmount)
	require.Equal(t, "101.00", q.CreditedAmount)
	require.Equal(t, "100.00", q.BaseCredit)
	// A pre-existing conversion multiplier is never rewritten or guessed to
	// contain a promotion by deploying this feature.
	cfg.RechargeMethodPolicies = nil
	cfg.RechargeBonusTiers = nil
	cfg.RechargeFeeRate = 0
	cfg.BalanceRechargeMultiplier = 1.01
	legacy, err := QuoteRechargePricing(cfg, 100, "usdt_bsc", "CNY", []string{"bepusdt"})
	require.NoError(t, err)
	require.Equal(t, "101.00", legacy.CreditedAmount)
	require.Equal(t, "0.00", legacy.BonusAmount)
	require.NoError(t, ValidateRechargePricingConfirmation(cfg, legacy, ""))
}
