package service

import (
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const paymentMethodDisplayNamesField = "methodDisplayNames"
const paymentMethodDisplayNameMaxLength = 60

func parsePaymentMethodDisplayNames(raw string) (map[string]*string, error) {
	var names map[string]*string
	if err := json.Unmarshal([]byte(raw), &names); err != nil || names == nil {
		return nil, infraerrors.BadRequest("VALIDATION_ERROR", "methodDisplayNames must be a JSON object with string values")
	}
	for _, name := range names {
		if name == nil {
			return nil, infraerrors.BadRequest("VALIDATION_ERROR", "methodDisplayNames must be a JSON object with string values")
		}
		if utf8.RuneCountInString(strings.TrimSpace(*name)) > paymentMethodDisplayNameMaxLength {
			return nil, infraerrors.BadRequest("VALIDATION_ERROR", "payment method display name must be at most 60 characters")
		}
	}
	return names, nil
}

func supportsPaymentMethodDisplayName(providerKey, supportedTypes, method string) bool {
	if providerKey == payment.TypeStripe {
		return method == payment.TypeStripe
	}
	return slices.Contains(splitTypes(supportedTypes), method)
}

func validatePaymentMethodDisplayNames(config map[string]string, providerKey, supportedTypes string) error {
	// Only validate submitted names. Older clients may update supported types
	// without resubmitting this field; names for removed methods cannot be shown.
	raw, submitted := config[paymentMethodDisplayNamesField]
	if !submitted {
		return nil
	}
	names, err := parsePaymentMethodDisplayNames(raw)
	if err != nil {
		return err
	}
	for method := range names {
		if !supportsPaymentMethodDisplayName(providerKey, supportedTypes, method) {
			return infraerrors.BadRequest("VALIDATION_ERROR", "methodDisplayNames keys must be supported payment methods for this provider instance")
		}
	}
	return nil
}

func (s *PaymentConfigService) pcAggregateMethodDisplayName(pt string, instances []*dbent.PaymentProviderInstance) string {
	pt = strings.TrimSpace(pt)
	if pt == "" || s == nil {
		return ""
	}
	var explicit, fallback string
	var explicitInstance, fallbackInstance *dbent.PaymentProviderInstance
	for _, inst := range instances {
		if inst == nil || !supportsPaymentMethodDisplayName(inst.ProviderKey, inst.SupportedTypes, pt) {
			continue
		}
		cfg, err := s.decryptConfig(inst.Config)
		if err != nil {
			continue
		}
		if precedesPaymentMethodDisplayName(inst, explicitInstance) {
			if raw, ok := cfg[paymentMethodDisplayNamesField]; ok {
				if names, err := parsePaymentMethodDisplayNames(raw); err == nil && names[pt] != nil {
					if name := strings.TrimSpace(*names[pt]); name != "" {
						explicit, explicitInstance = name, inst
					}
				}
			}
		}
		if inst.ProviderKey == payment.TypeEasyPay && precedesPaymentMethodDisplayName(inst, fallbackInstance) {
			if name := easyPayCustomMethodDisplayName(cfg["customMethods"], pt); name != "" {
				fallback, fallbackInstance = name, inst
			}
		}
	}
	if explicit != "" {
		return explicit
	}
	return fallback
}

func precedesPaymentMethodDisplayName(candidate, selected *dbent.PaymentProviderInstance) bool {
	return selected == nil || candidate.SortOrder < selected.SortOrder ||
		(candidate.SortOrder == selected.SortOrder && candidate.ID < selected.ID)
}

func easyPayCustomMethodDisplayName(raw, methodType string) string {
	var methods []easyPayCustomMethodConfig
	if raw == "" || json.Unmarshal([]byte(raw), &methods) != nil {
		return ""
	}
	for _, method := range methods {
		if strings.TrimSpace(method.Type) == methodType {
			return strings.TrimSpace(method.DisplayName)
		}
	}
	return ""
}
