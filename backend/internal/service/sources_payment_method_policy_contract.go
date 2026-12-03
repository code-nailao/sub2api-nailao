package service

// RechargeMethodPolicy configures a customer-visible payment method. Empty modes
// inherit the global setting. Notice may be empty when notice_mode is override.
type RechargeMethodPolicy struct {
	FeeMode      string              `json:"fee_mode"`
	FeeRate      *float64            `json:"fee_rate,omitempty"`
	BenefitMode  string              `json:"benefit_mode"`
	BenefitTiers []RechargeBonusTier `json:"benefit_tiers,omitempty"`
	NoticeMode   string              `json:"notice_mode"`
	Notice       string              `json:"notice,omitempty"`
}

type RechargeMethodPolicies struct {
	SchemaVersion int                             `json:"schema_version"`
	Revision      string                          `json:"revision"`
	Methods       map[string]RechargeMethodPolicy `json:"methods"`
}

type UpdateRechargeMethodPoliciesRequest struct {
	Revision string                          `json:"revision"`
	Methods  map[string]RechargeMethodPolicy `json:"methods"`
}

// EffectiveRechargeMethodPolicy is the public display configuration for a method.
// It does not expose provider configuration or credentials.
type EffectiveRechargeMethodPolicy struct {
	FeeRate       float64             `json:"fee_rate"`
	FeeSource     string              `json:"fee_source"`
	BenefitMode   string              `json:"benefit_mode"`
	BenefitSource string              `json:"benefit_source"`
	BenefitTiers  []RechargeBonusTier `json:"benefit_tiers"`
	Notice        string              `json:"notice"`
	NoticeSource  string              `json:"notice_source"`
}

// RechargePricing is a whitelist of the public quote and immutable order pricing.
// Monetary amounts and rates are decimal strings. No credentials are stored here.
type RechargePricing struct {
	SchemaVersion             int    `json:"schema_version"`
	PaymentType               string `json:"payment_type"`
	OrderType                 string `json:"order_type"`
	InputAmount               string `json:"input_amount"`
	BaseCredit                string `json:"base_credit"` // paid USD balance: credited amount minus free credit
	BonusAmount               string `json:"bonus_amount"`
	PayBase                   string `json:"pay_base"`
	FeeRate                   string `json:"fee_rate"`
	FeeAmount                 string `json:"fee_amount"`
	PayAmount                 string `json:"pay_amount"`
	CreditedAmount            string `json:"credited_amount"`
	Currency                  string `json:"currency"`
	BenefitMode               string `json:"benefit_mode"`
	BenefitPercent            string `json:"benefit_percent"`
	BalanceRechargeMultiplier string `json:"balance_recharge_multiplier"`
	PolicyVersion             int    `json:"policy_version"`
	FeeSource                 string `json:"fee_source"`
	BenefitSource             string `json:"benefit_source"`
	Fingerprint               string `json:"fingerprint"`
}
