package service

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/paymentorder"
	"github.com/Wei-Shaw/sub2api/ent/paymentproviderinstance"
	"github.com/Wei-Shaw/sub2api/internal/payment"
)

// GetWebhookProvider returns the provider instance that should verify a webhook.
// It resolves the original provider instance from the order whenever possible and
// resolves current database providers for legacy/single-instance scenarios.
func (s *PaymentService) GetWebhookProvider(ctx context.Context, providerKey, outTradeNo string) (payment.Provider, error) {
	providers, err := s.GetWebhookProviders(ctx, providerKey, outTradeNo)
	if err != nil {
		return nil, err
	}
	if len(providers) == 0 {
		return nil, payment.ErrProviderNotFound
	}
	return providers[0], nil
}

// GetWebhookProviders returns provider candidates that can verify the webhook.
// Official WeChat Pay may require multiple candidates because the callback body
// cannot be bound to a merchant before decryption.
func (s *PaymentService) GetWebhookProviders(ctx context.Context, providerKey, outTradeNo string) ([]payment.Provider, error) {
	if outTradeNo != "" {
		order, err := s.entClient.PaymentOrder.Query().Where(paymentorder.OutTradeNo(outTradeNo)).Only(ctx)
		if oid, legacy := parseLegacyPaymentOrderID(outTradeNo, err); legacy {
			order, err = s.entClient.PaymentOrder.Get(ctx, oid)
			if err != nil || order.OutTradeNo != "" {
				return nil, ErrOrderNotFound
			}
		}
		if err != nil {
			if !dbent.IsNotFound(err) {
				return nil, fmt.Errorf("webhook order lookup failed: %w", err)
			}
			if verifiedPaymentProvider(providerKey) {
				return nil, ErrOrderNotFound
			}
		}
		if err == nil {
			b, err := s.classifyPaymentVerification(ctx, order)
			if err != nil {
				return nil, err
			}
			if verifiedPaymentProvider(b.key) || verifiedPaymentProvider(providerKey) {
				if b.key != providerKey {
					return nil, errOriginalPaymentBinding
				}
				p, err := s.originalVerifiedGateway(ctx, order, b)
				if err != nil {
					return nil, err
				}
				return []payment.Provider{p}, nil
			}
			inst := b.instance
			if inst == nil {
				inst, err = s.getOrderProviderInstance(ctx, order)
				if err != nil {
					return nil, fmt.Errorf("load order provider instance: %w", err)
				}
			}
			if inst != nil {
				if verifiedPaymentProvider(inst.ProviderKey) || inst.ProviderKey != providerKey {
					return nil, errOriginalPaymentBinding
				}
				prov, err := s.createProviderFromInstance(ctx, inst)
				if err != nil {
					return nil, err
				}
				return []payment.Provider{prov}, nil
			}
			if psHasPinnedProviderInstance(order) {
				return nil, fmt.Errorf("order %d provider instance is missing", order.ID)
			}
		}
	}

	return s.getWebhookProviderCandidates(ctx, providerKey)
}

func psHasPinnedProviderInstance(order *dbent.PaymentOrder) bool {
	return order != nil && (psOrderProviderSnapshot(order) != nil || (order.ProviderInstanceID != nil && strings.TrimSpace(*order.ProviderInstanceID) != ""))
}

// No process-local registry is consulted: admin and webhook requests may be
// served by different processes. Check ambiguity before constructing providers
// so a bad configuration cannot hide a second merchant.
func (s *PaymentService) getWebhookProviderCandidates(ctx context.Context, providerKey string) ([]payment.Provider, error) {
	providerKey = strings.TrimSpace(providerKey)
	query := s.entClient.PaymentProviderInstance.Query().
		Where(paymentproviderinstance.ProviderKeyEQ(providerKey))
	if providerKey != payment.TypeWxpay {
		query.Where(paymentproviderinstance.EnabledEQ(true))
	}
	instances, err := query.Order(dbent.Asc(paymentproviderinstance.FieldSortOrder)).All(ctx)
	if err != nil {
		return nil, fmt.Errorf("query webhook provider instances: %w", err)
	}
	if len(instances) == 0 {
		return nil, payment.ErrProviderNotFound
	}
	if providerKey != payment.TypeWxpay && len(instances) != 1 {
		return nil, fmt.Errorf("webhook provider fallback is ambiguous for %s", providerKey)
	}

	providers := make([]payment.Provider, 0, len(instances))
	for _, inst := range instances {
		prov, provErr := s.createProviderFromInstance(ctx, inst)
		if provErr != nil {
			slog.Warn("skip webhook provider instance", "provider", providerKey, "instanceID", inst.ID, "error", provErr)
			continue
		}
		if providerKey == payment.TypeWxpay {
			// Encrypted notifications have no order ID until verified. Allow a
			// paused merchant to decrypt its own order, but don't trust the key
			// for a different instance or widen the legacy unbound fallback.
			prov = &wxpayWebhookCandidate{Provider: prov, svc: s, inst: inst}
		}
		providers = append(providers, prov)
	}
	if len(providers) == 0 {
		return nil, payment.ErrProviderNotFound
	}
	return providers, nil
}

// wxpayWebhookCandidate is used only for encrypted callbacks. The wrapped
// adapter still verifies the platform signature and decrypts the payload.
type wxpayWebhookCandidate struct {
	payment.Provider
	svc  *PaymentService
	inst *dbent.PaymentProviderInstance
}

func (p *wxpayWebhookCandidate) VerifyNotification(ctx context.Context, body string, headers map[string]string) (*payment.PaymentNotification, error) {
	n, err := p.Provider.VerifyNotification(ctx, body, headers)
	if err != nil || n == nil || n.Status != payment.NotificationStatusSuccess {
		return n, err
	}
	order, err := p.svc.entClient.PaymentOrder.Query().Where(paymentorder.OutTradeNo(n.OrderID)).Only(ctx)
	if oid, legacy := parseLegacyPaymentOrderID(n.OrderID, err); legacy {
		order, err = p.svc.entClient.PaymentOrder.Get(ctx, oid)
		if err == nil && order.OutTradeNo != "" {
			return nil, errOriginalPaymentBinding
		}
	}
	if dbent.IsNotFound(err) && p.inst.Enabled {
		return n, nil // preserve verified unknown-order handling
	}
	if err != nil {
		return nil, err
	}
	b, err := storedPaymentVerificationBinding(order)
	if err != nil {
		return nil, err
	}
	if b.instanceID == "" {
		if p.inst.Enabled {
			return n, nil // legacy unbound behavior
		}
		return nil, errOriginalPaymentBinding
	}
	if b.instanceID != strconv.FormatInt(p.inst.ID, 10) || (b.key != "" && b.key != payment.TypeWxpay) {
		return nil, errOriginalPaymentBinding
	}
	return n, nil
}
