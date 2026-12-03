package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"fmt"
	"slices"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	SettingRechargeMethodPolicies     = "RECHARGE_METHOD_POLICIES"
	rechargeMethodPolicySchemaVersion = 1
	maxRechargeMethodPolicies         = 128
	maxRechargeMethodPolicyBytes      = 256 * 1024
	maxRechargeMethodIDLength         = 30 // PaymentOrder.payment_type
	rechargePolicyInherit             = "inherit"
	rechargePolicyOverride            = "override"
	rechargePolicyOff                 = "off"
	rechargePolicySourceGlobal        = "global"
	rechargePolicySourceMethod        = "method"
)

type storedRechargeMethodPolicies struct {
	SchemaVersion int                             `json:"schema_version"`
	Methods       map[string]RechargeMethodPolicy `json:"methods"`
}

type rechargeMethodPoliciesCAS interface {
	CompareAndSwapRechargeMethodPolicies(context.Context, *string, string) (bool, error)
}

func rechargeMethodPoliciesUnavailable() error {
	return infraerrors.ServiceUnavailable("RECHARGE_METHOD_POLICIES_UNAVAILABLE", "recharge method policies are invalid or unavailable")
}

func invalidRechargeMethodPolicies(message string) error {
	return infraerrors.BadRequest("INVALID_RECHARGE_METHOD_POLICIES", message)
}

func rechargeMethodPoliciesConflict() error {
	return infraerrors.Conflict("RECHARGE_METHOD_POLICIES_CONFLICT", "recharge method policies changed; reload before saving")
}

func rechargeMethodPoliciesRevision(raw *string) string {
	if raw == nil {
		return fmt.Sprintf("%x", sha256.Sum256([]byte("missing")))
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte("present\x00"+*raw)))
}

// UnmarshalJSON rejects duplicate and unknown fields in the administrator's
// full replacement document. Typos must not silently remove a pricing rule.
func (req *UpdateRechargeMethodPoliciesRequest) UnmarshalJSON(data []byte) error {
	if len(data) > maxRechargeMethodPolicyBytes {
		return invalidRechargeMethodPolicies("recharge method policies exceed size limit")
	}
	type request UpdateRechargeMethodPoliciesRequest
	var decoded request
	if err := jsonv2.Unmarshal(data, &decoded, jsonv2.RejectUnknownMembers(true)); err != nil {
		return invalidRechargeMethodPolicies("invalid recharge method policies document")
	}
	*req = UpdateRechargeMethodPoliciesRequest(decoded)
	return nil
}

func normalizeRechargeMethodPolicies(in map[string]RechargeMethodPolicy) (map[string]RechargeMethodPolicy, error) {
	if in == nil || len(in) > maxRechargeMethodPolicies {
		return nil, invalidRechargeMethodPolicies("methods must be an object within the policy count limit")
	}
	out := make(map[string]RechargeMethodPolicy, len(in))
	for raw, policy := range in {
		id := strings.TrimSpace(raw)
		if len(id) > maxRechargeMethodIDLength || !easyPayCustomMethodCodePattern.MatchString(id) {
			return nil, invalidRechargeMethodPolicies("invalid payment method ID")
		}
		id = NormalizeVisibleMethod(id)
		if _, exists := out[id]; exists {
			return nil, invalidRechargeMethodPolicies("duplicate payment method ID after normalization")
		}
		normalized, err := normalizeRechargeMethodPolicy(policy)
		if err != nil {
			return nil, invalidRechargeMethodPolicies(fmt.Sprintf("%s: %s", id, err))
		}
		out[id] = normalized
	}
	return out, nil
}

func normalizeRechargePolicyMode(mode string) string {
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode == "" {
		return rechargePolicyInherit
	}
	return mode
}

func normalizeRechargeMethodPolicy(p RechargeMethodPolicy) (RechargeMethodPolicy, error) {
	p.FeeMode = normalizeRechargePolicyMode(p.FeeMode)
	switch p.FeeMode {
	case rechargePolicyInherit:
		if p.FeeRate != nil {
			return p, fmt.Errorf("fee_rate requires fee_mode=override")
		}
	case rechargePolicyOverride:
		if p.FeeRate == nil || !rechargeBonusValueValid(*p.FeeRate, 100) {
			return p, fmt.Errorf("fee_rate must be between 0 and 100 with at most 2 decimals")
		}
		v := *p.FeeRate + 0.0 // canonicalize signed zero and avoid sharing the input pointer
		p.FeeRate = &v
	default:
		return p, fmt.Errorf("fee_mode must be inherit or override")
	}

	p.BenefitMode = normalizeRechargePolicyMode(p.BenefitMode)
	switch p.BenefitMode {
	case rechargePolicyInherit, rechargePolicyOff:
		if len(p.BenefitTiers) != 0 {
			return p, fmt.Errorf("benefit_tiers requires a bonus or discount mode")
		}
		p.BenefitTiers = nil
	case RechargeBonusModeBonus, RechargeBonusModeDiscount:
		if len(p.BenefitTiers) == 0 {
			return p, fmt.Errorf("bonus and discount require at least one benefit tier")
		}
		tiers, err := NormalizeRechargeBonusTiers(p.BenefitTiers)
		if err != nil {
			return p, err
		}
		if err := ValidateRechargeBonusTiersForMode(p.BenefitMode, tiers); err != nil {
			return p, err
		}
		p.BenefitTiers = tiers
	default:
		return p, fmt.Errorf("benefit_mode must be inherit, off, bonus or discount")
	}

	p.NoticeMode = normalizeRechargePolicyMode(p.NoticeMode)
	switch p.NoticeMode {
	case rechargePolicyInherit:
		if p.Notice != "" {
			return p, fmt.Errorf("notice requires notice_mode=override")
		}
	case rechargePolicyOverride:
		if err := validateRechargeBonusNotice(p.Notice); err != nil {
			return p, err
		}
	default:
		return p, fmt.Errorf("notice_mode must be inherit or override")
	}
	return p, nil
}

func readRechargeMethodPolicies(raw *string) (*RechargeMethodPolicies, error) {
	doc := &RechargeMethodPolicies{
		SchemaVersion: rechargeMethodPolicySchemaVersion,
		Revision:      rechargeMethodPoliciesRevision(raw),
		Methods:       map[string]RechargeMethodPolicy{},
	}
	if raw == nil {
		return doc, nil
	}
	if len(*raw) > maxRechargeMethodPolicyBytes {
		return nil, rechargeMethodPoliciesUnavailable()
	}
	var stored storedRechargeMethodPolicies
	if err := jsonv2.Unmarshal([]byte(*raw), &stored, jsonv2.RejectUnknownMembers(true)); err != nil || stored.SchemaVersion != rechargeMethodPolicySchemaVersion {
		return nil, rechargeMethodPoliciesUnavailable()
	}
	methods, err := normalizeRechargeMethodPolicies(stored.Methods)
	if err != nil {
		return nil, rechargeMethodPoliciesUnavailable()
	}
	doc.Methods = methods
	return doc, nil
}

func settingRechargeMethodPoliciesValue(values map[string]string) *string {
	if raw, ok := values[SettingRechargeMethodPolicies]; ok {
		return &raw
	}
	return nil
}

func (s *PaymentConfigService) GetRechargeMethodPolicies(ctx context.Context) (*RechargeMethodPolicies, error) {
	if s == nil || s.settingRepo == nil {
		return nil, rechargeMethodPoliciesUnavailable()
	}
	values, err := s.settingRepo.GetMultiple(ctx, []string{SettingRechargeMethodPolicies})
	if err != nil {
		return nil, fmt.Errorf("read recharge method policies: %w", err)
	}
	return readRechargeMethodPolicies(settingRechargeMethodPoliciesValue(values))
}

// UpdateRechargeMethodPolicies replaces only the policy document. The revision
// and compare-and-swap keep concurrent administrators from overwriting edits.
func (s *PaymentConfigService) UpdateRechargeMethodPolicies(ctx context.Context, req UpdateRechargeMethodPoliciesRequest) (*RechargeMethodPolicies, error) {
	if req.Revision == "" {
		return nil, invalidRechargeMethodPolicies("revision is required; reload the policies before saving")
	}
	methods, err := normalizeRechargeMethodPolicies(req.Methods)
	if err != nil {
		return nil, err
	}
	stored := storedRechargeMethodPolicies{SchemaVersion: rechargeMethodPolicySchemaVersion, Methods: methods}
	data, err := json.Marshal(stored)
	if err != nil {
		return nil, fmt.Errorf("encode recharge method policies: %w", err)
	}
	if len(data) > maxRechargeMethodPolicyBytes {
		return nil, invalidRechargeMethodPolicies("recharge method policies exceed size limit")
	}
	if s == nil || s.settingRepo == nil {
		return nil, rechargeMethodPoliciesUnavailable()
	}
	values, err := s.settingRepo.GetMultiple(ctx, []string{SettingRechargeMethodPolicies})
	if err != nil {
		return nil, fmt.Errorf("read recharge method policies before saving: %w", err)
	}
	original := settingRechargeMethodPoliciesValue(values)
	if req.Revision != rechargeMethodPoliciesRevision(original) {
		return nil, rechargeMethodPoliciesConflict()
	}
	if _, err := readRechargeMethodPolicies(original); err != nil {
		return nil, err
	}
	cas, ok := s.settingRepo.(rechargeMethodPoliciesCAS)
	if !ok {
		return nil, rechargeMethodPoliciesUnavailable()
	}
	encoded := string(data)
	saved, err := cas.CompareAndSwapRechargeMethodPolicies(ctx, original, encoded)
	if err != nil {
		return nil, fmt.Errorf("save recharge method policies: %w", err)
	}
	if !saved {
		return nil, rechargeMethodPoliciesConflict()
	}
	return &RechargeMethodPolicies{SchemaVersion: stored.SchemaVersion, Revision: rechargeMethodPoliciesRevision(&encoded), Methods: methods}, nil
}

// ResolveRechargeMethodPolicy applies independent method overrides to a copy of
// the amounts configuration. It never changes the legacy balance multiplier.
func ResolveRechargeMethodPolicy(cfg *PaymentConfig, method string) (*PaymentConfig, EffectiveRechargeMethodPolicy, error) {
	if cfg == nil {
		return nil, EffectiveRechargeMethodPolicy{}, rechargeMethodPoliciesUnavailable()
	}
	if cfg.rechargeMethodPoliciesErr != nil {
		return nil, EffectiveRechargeMethodPolicy{}, cfg.rechargeMethodPoliciesErr
	}
	resolved := *cfg
	resolved.RechargeBonusMode, _ = NormalizeRechargeBonusMode(cfg.RechargeBonusMode)
	policy := RechargeMethodPolicy{}
	if doc := cfg.RechargeMethodPolicies; doc != nil {
		if doc.SchemaVersion != rechargeMethodPolicySchemaVersion {
			return nil, EffectiveRechargeMethodPolicy{}, rechargeMethodPoliciesUnavailable()
		}
		policy = doc.Methods[NormalizeVisibleMethod(method)]
	}
	policy, err := normalizeRechargeMethodPolicy(policy)
	if err != nil {
		return nil, EffectiveRechargeMethodPolicy{}, rechargeMethodPoliciesUnavailable()
	}
	effective := EffectiveRechargeMethodPolicy{
		FeeSource: rechargePolicySourceGlobal, BenefitSource: rechargePolicySourceGlobal, NoticeSource: rechargePolicySourceGlobal,
	}
	if policy.FeeMode == rechargePolicyOverride {
		resolved.RechargeFeeRate = *policy.FeeRate
		effective.FeeSource = rechargePolicySourceMethod
	}
	if policy.BenefitMode != rechargePolicyInherit {
		effective.BenefitSource = rechargePolicySourceMethod
		resolved.RechargeBonusTiers = policy.BenefitTiers
		if policy.BenefitMode != rechargePolicyOff {
			resolved.RechargeBonusMode = policy.BenefitMode
		}
	}
	if policy.NoticeMode == rechargePolicyOverride {
		resolved.RechargeBonusNotice = policy.Notice
		effective.NoticeSource = rechargePolicySourceMethod
	} else if policy.BenefitMode != rechargePolicyInherit {
		// The inherited promotional copy describes the inherited benefit.
		resolved.RechargeBonusNotice = ""
		effective.NoticeSource = rechargePolicySourceMethod
	}
	resolved.RechargeBonusTiers = slices.Clone(resolved.RechargeBonusTiers)
	effective.FeeRate = resolved.RechargeFeeRate
	effective.BenefitMode = resolved.RechargeBonusMode
	effective.BenefitTiers = append([]RechargeBonusTier{}, resolved.RechargeBonusTiers...)
	effective.Notice = resolved.RechargeBonusNotice
	if len(resolved.RechargeBonusTiers) == 0 {
		effective.BenefitMode = rechargePolicyOff
	}
	return &resolved, effective, nil
}
