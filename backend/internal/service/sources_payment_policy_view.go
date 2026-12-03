package service

import "context"

type RechargeMethodPolicyView struct {
	EffectiveRechargeMethodPolicy
	DisplayName  string   `json:"display_name,omitempty"`
	Currency     string   `json:"currency"`
	RouteSources []string `json:"route_sources"`
}

type RechargeMethodPoliciesView struct {
	*RechargeMethodPolicies
	VisibleMethods map[string]RechargeMethodPolicyView `json:"visible_methods"`
}

// ViewRechargeMethodPolicies adds display information without exposing payment
// credentials or making the display names part of a policy's identity.
func (s *PaymentConfigService) ViewRechargeMethodPolicies(ctx context.Context, policies *RechargeMethodPolicies) (*RechargeMethodPoliciesView, error) {
	cfg, err := s.GetPaymentConfig(ctx)
	if err != nil {
		return nil, err
	}
	cfg.RechargeMethodPolicies = policies
	limits, err := s.GetAvailableMethodLimits(ctx)
	if err != nil {
		return nil, err
	}
	view := &RechargeMethodPoliciesView{RechargeMethodPolicies: policies, VisibleMethods: make(map[string]RechargeMethodPolicyView)}
	for method, limit := range limits.Methods {
		_, effective, err := ResolveRechargeMethodPolicy(cfg, method)
		if err != nil {
			return nil, err
		}
		currency, sources, err := s.rechargeQuoteRoute(ctx, method)
		if err != nil {
			return nil, err
		}
		view.VisibleMethods[method] = RechargeMethodPolicyView{EffectiveRechargeMethodPolicy: effective, DisplayName: limit.DisplayName, Currency: currency, RouteSources: sources}
	}
	return view, nil
}
