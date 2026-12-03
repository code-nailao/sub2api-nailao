package service

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/shopspring/decimal"
)

const rechargePricingSchemaVersion = 1

// QuoteRechargePricing calculates a server quote for a balance recharge. Route
// sources are the effective provider keys, independent of hidden instance IDs.
func QuoteRechargePricing(cfg *PaymentConfig, amount float64, paymentType, currency string, routeSources []string) (*RechargePricing, error) {
	if cfg == nil {
		return nil, fmt.Errorf("recharge quote settings unavailable")
	}
	method := NormalizeVisibleMethod(paymentType)
	if method == "" {
		return nil, infraerrors.BadRequest("INVALID_PAYMENT_TYPE", "payment type is required")
	}
	normalizedCurrency, err := payment.NormalizePaymentCurrency(currency)
	if err != nil {
		return nil, fmt.Errorf("invalid recharge currency: %w", err)
	}
	resolved, effective, err := ResolveRechargeMethodPolicy(cfg, method)
	if err != nil {
		return nil, err
	}
	quote, err := calculateRechargePricing(resolved, effective, amount, method, normalizedCurrency)
	if err != nil {
		return nil, err
	}
	sources := append([]string{}, routeSources...)
	slices.Sort(sources)
	sources = slices.Compact(sources)
	// Include the entire effective ladder and configuration used for this
	// method, but not other methods or bypassed global fees and benefit rules.
	// A change to a hidden instance in the same source does not change pricing.
	payload := struct {
		Quote        *RechargePricing
		Policy       EffectiveRechargeMethodPolicy
		RouteSources []string
	}{quote, effective, sources}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode recharge quote fingerprint: %w", err)
	}
	digest := sha256.Sum256(encoded)
	quote.Fingerprint = hex.EncodeToString(digest[:])
	return quote, nil
}

// ValidateRechargePricingConfirmation accepts an explicit matching confirmation.
// Old clients without a fingerprint may proceed only when the payable and
// ledger amounts (including the free portion) match the legacy pricing rules.
func ValidateRechargePricingConfirmation(cfg *PaymentConfig, quote *RechargePricing, fingerprint string) error {
	if quote == nil || cfg == nil {
		return fmt.Errorf("recharge quote unavailable")
	}
	if fingerprint = strings.TrimSpace(fingerprint); fingerprint != "" {
		if fingerprint != quote.Fingerprint {
			return rechargeQuoteChanged()
		}
		return nil
	}
	input, err := decimal.NewFromString(quote.InputAmount)
	if err != nil {
		return fmt.Errorf("parse recharge quote input: %w", err)
	}
	legacyCfg := *cfg
	legacyCfg.RechargeMethodPolicies = nil
	_, effective, err := ResolveRechargeMethodPolicy(&legacyCfg, quote.PaymentType)
	if err != nil {
		return err
	}
	legacy, err := calculateRechargePricing(&legacyCfg, effective, input.InexactFloat64(), quote.PaymentType, quote.Currency)
	if err != nil {
		return rechargeQuoteChanged()
	}
	if quote.InputAmount != legacy.InputAmount || quote.BaseCredit != legacy.BaseCredit ||
		quote.BonusAmount != legacy.BonusAmount || quote.PayBase != legacy.PayBase ||
		quote.FeeRate != legacy.FeeRate || quote.FeeAmount != legacy.FeeAmount ||
		quote.PayAmount != legacy.PayAmount || quote.CreditedAmount != legacy.CreditedAmount ||
		quote.BenefitMode != legacy.BenefitMode || quote.BenefitPercent != legacy.BenefitPercent {
		return rechargeQuoteChanged()
	}
	return nil
}

func rechargeQuoteChanged() error {
	return infraerrors.Conflict("RECHARGE_QUOTE_CHANGED", "recharge pricing changed; refresh and confirm the current quote")
}

func calculateRechargePricing(cfg *PaymentConfig, effective EffectiveRechargeMethodPolicy, amount float64, method, currency string) (*RechargePricing, error) {
	if math.IsNaN(amount) || math.IsInf(amount, 0) || amount <= 0 {
		return nil, infraerrors.BadRequest("INVALID_AMOUNT", "amount must be a positive number")
	}
	if math.IsNaN(cfg.RechargeFeeRate) || math.IsInf(cfg.RechargeFeeRate, 0) {
		return nil, rechargeMethodPoliciesUnavailable()
	}
	// Validate the same provider base and fees used by existing orders. Balance
	// conversions and tier calculations continue to use their existing rounding.
	baseCredit := calculateCreditedBalance(amount, cfg.BalanceRechargeMultiplier)
	if !rechargeLedgerAmountFits(baseCredit) {
		return nil, infraerrors.BadRequest("INVALID_AMOUNT", "recharge credit exceeds the supported range")
	}
	benefit := quoteRechargeBonus(cfg, amount, currency)
	if !rechargeLedgerAmountFits(benefit.Credited) || !rechargeLedgerAmountFits(benefit.Bonus) {
		return nil, infraerrors.BadRequest("INVALID_AMOUNT", "recharge credit exceeds the supported range")
	}
	payAmount, _, err := calculateCreateOrderPayAmount(benefit.PayBase, cfg.RechargeFeeRate, currency)
	if err != nil {
		return nil, err
	}
	currencyDigits := int32(payment.CurrencyMaxFractionDigits(currency))
	payBase := decimal.NewFromFloat(benefit.PayBase)
	pay, err := decimal.NewFromString(payAmount)
	if err != nil {
		return nil, fmt.Errorf("parse recharge pay amount: %w", err)
	}
	minor := pay.Shift(int32(payment.CurrencyMinorUnit(currency)))
	if !pay.IsPositive() || !rechargeLedgerAmountFits(pay.InexactFloat64()) || minor.GreaterThan(decimal.NewFromInt(math.MaxInt64)) {
		return nil, infraerrors.BadRequest("INVALID_AMOUNT", "recharge payment exceeds the supported range")
	}
	// The existing pay_amount column has two decimals. Do not create a payment
	// if its currency amount cannot be frozen in the existing order layout.
	if !pay.Equal(pay.Round(2)) {
		return nil, infraerrors.BadRequest("INVALID_AMOUNT", "recharge payment precision is not supported for this amount")
	}
	credited := decimal.NewFromFloat(benefit.Credited)
	bonus := decimal.NewFromFloat(benefit.Bonus)
	// The paid portion is credited minus the free portion for both bonus and
	// discount, matching the base used by the existing referral ledger.
	paidCredit := credited.Sub(bonus)
	benefitMode := effective.BenefitMode
	if benefit.Percent == 0 {
		benefitMode = rechargePolicyOff
	}
	return &RechargePricing{
		SchemaVersion:             rechargePricingSchemaVersion,
		PaymentType:               method,
		OrderType:                 payment.OrderTypeBalance,
		InputAmount:               decimal.NewFromFloat(amount).String(),
		BaseCredit:                paidCredit.StringFixed(2),
		BonusAmount:               bonus.StringFixed(2),
		PayBase:                   payBase.StringFixed(currencyDigits),
		FeeRate:                   decimal.NewFromFloat(cfg.RechargeFeeRate).String(),
		FeeAmount:                 pay.Sub(payBase).StringFixed(currencyDigits),
		PayAmount:                 payAmount,
		CreditedAmount:            credited.StringFixed(2),
		Currency:                  currency,
		BenefitMode:               benefitMode,
		BenefitPercent:            decimal.NewFromFloat(benefit.Percent).String(),
		BalanceRechargeMultiplier: decimal.NewFromFloat(normalizeBalanceRechargeMultiplier(cfg.BalanceRechargeMultiplier)).String(),
		PolicyVersion:             rechargeMethodPolicySchemaVersion,
		FeeSource:                 effective.FeeSource,
		BenefitSource:             effective.BenefitSource,
	}, nil
}

// Existing payment orders store amount, pay_amount and bonus_amount as decimal(20,2).
func rechargeLedgerAmountFits(amount float64) bool {
	return amount >= 0 && amount < 1e18
}
