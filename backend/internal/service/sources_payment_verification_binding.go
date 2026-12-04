package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"entgo.io/ent/dialect/sql"
	"entgo.io/ent/dialect/sql/sqljson"

	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/paymentorder"
	"github.com/Wei-Shaw/sub2api/ent/paymentproviderinstance"
	"github.com/Wei-Shaw/sub2api/ent/predicate"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/Wei-Shaw/sub2api/internal/payment/proof"
	"github.com/Wei-Shaw/sub2api/internal/payment/provider"
)

var errOriginalPaymentBinding = errors.New("original payment provider binding requires review")

type paymentVerificationBinding struct {
	key, instanceID, versionID, namespace string
	instance                              *dbent.PaymentProviderInstance
}

// Stored identity comes only from the order and its snapshot. A display method
// or the currently enabled merchant must not establish an EasyPay binding.
func storedPaymentVerificationBinding(o *dbent.PaymentOrder) (b paymentVerificationBinding, err error) {
	if o == nil {
		return b, errOriginalPaymentBinding
	}
	b.key = strings.ToLower(strings.TrimSpace(psStringValue(o.ProviderKey)))
	b.instanceID = strings.TrimSpace(psStringValue(o.ProviderInstanceID))
	if snapshot := psOrderProviderSnapshot(o); snapshot != nil {
		if snapshot.ProviderKey != "" {
			key := strings.ToLower(snapshot.ProviderKey)
			if b.key != "" && b.key != key {
				return b, errOriginalPaymentBinding
			}
			b.key = key
		}
		if snapshot.ProviderInstanceID != "" {
			if b.instanceID != "" && b.instanceID != snapshot.ProviderInstanceID {
				return b, errOriginalPaymentBinding
			}
			b.instanceID = snapshot.ProviderInstanceID
		}
	}
	b.versionID = psSnapshotStringValue(o.ProviderSnapshot["provider_version_id"])
	b.namespace = psSnapshotStringValue(o.ProviderSnapshot["payment_namespace"])
	if (o.ProviderSnapshot["provider_version_id"] != nil || o.ProviderSnapshot["payment_namespace"] != nil) && (b.versionID == "" || b.namespace == "") {
		return b, errOriginalPaymentBinding
	}
	return b, nil
}

func (s *PaymentService) classifyPaymentVerification(ctx context.Context, o *dbent.PaymentOrder) (paymentVerificationBinding, error) {
	b, err := storedPaymentVerificationBinding(o)
	if err != nil {
		return b, err
	}
	if b.instanceID != "" && (b.versionID == "" || b.key == "") {
		id, err := strconv.ParseInt(b.instanceID, 10, 64)
		if err != nil || id <= 0 {
			return b, errOriginalPaymentBinding
		}
		inst, err := s.entClient.PaymentProviderInstance.Get(ctx, id)
		if err != nil {
			if dbent.IsNotFound(err) && verifiedPaymentProvider(b.key) {
				// An existing receipt can still finish local work after removal
				// of an old instance. A fresh verification needs its configuration.
				return b, nil
			}
			if dbent.IsNotFound(err) {
				return b, fmt.Errorf("original provider instance is missing: %w", errOriginalPaymentBinding)
			}
			return b, err
		}
		key := strings.ToLower(strings.TrimSpace(inst.ProviderKey))
		if key == "" || b.key != "" && key != b.key {
			return b, errOriginalPaymentBinding
		}
		b.key, b.instance = key, inst
	}
	if b.versionID != "" && !verifiedPaymentProvider(b.key) {
		return b, errOriginalPaymentBinding
	}
	if strings.HasPrefix(o.OutTradeNo, payment.BEPusdtOrderPrefix) && b.key != payment.TypeBEPusdt {
		return b, errOriginalPaymentBinding
	}
	if b.key != "" {
		return b, nil
	}

	// Multiple aggregators can expose the same visible method. In the absence
	// of a binding, an EasyPay candidate (including a disabled predecessor)
	// prevents the generic provider or administrator retry from guessing.
	_, nativeMethod := payment.BEPusdtNetworkByMethod(o.PaymentType)
	if verifiedPaymentProvider(o.PaymentType) || nativeMethod {
		return b, errOriginalPaymentBinding
	}
	instances, err := s.entClient.PaymentProviderInstance.Query().Where(paymentproviderinstance.ProviderKeyEQ(payment.TypeEasyPay)).All(ctx)
	if err != nil {
		return b, err
	}
	for _, inst := range instances {
		if psLegacyOrderMatchesInstance(o.PaymentType, inst) || payment.InstanceSupportsType(inst.SupportedTypes, o.PaymentType) {
			return b, errOriginalPaymentBinding
		}
	}
	return b, nil
}

type verifiedPaymentGateway struct {
	payment.Provider
	namespace, configuration string
}

func (s *PaymentService) originalVerifiedGateway(ctx context.Context, o *dbent.PaymentOrder, b paymentVerificationBinding) (*verifiedPaymentGateway, error) {
	if !verifiedPaymentProvider(b.key) || b.instanceID == "" {
		return nil, errOriginalPaymentBinding
	}
	var cfg map[string]string
	var err error
	if b.versionID != "" {
		vid, vidErr := strconv.ParseInt(b.versionID, 10, 64)
		iid, iidErr := strconv.ParseInt(b.instanceID, 10, 64)
		if vidErr != nil || iidErr != nil || vid <= 0 || iid <= 0 {
			return nil, errOriginalPaymentBinding
		}
		cfg, err = proof.Resolve(ctx, s.entClient, vid, iid, b.key, b.namespace)
		if errors.Is(err, proof.ErrConflict) {
			return nil, errOriginalPaymentBinding
		}
		if err != nil {
			return nil, fmt.Errorf("original payment configuration is unavailable")
		}
	} else {
		if b.instance == nil || s.loadBalancer == nil {
			return nil, errOriginalPaymentBinding
		}
		cfg, err = s.loadBalancer.GetInstanceConfig(ctx, b.instance.ID)
		if err != nil || cfg == nil {
			return nil, errOriginalPaymentBinding
		}
		cfg["paymentMode"] = b.instance.PaymentMode
	}
	p, err := provider.CreateProvider(b.key, b.instanceID, cfg)
	if err != nil {
		return nil, errOriginalPaymentBinding
	}
	if b.key == payment.TypeEasyPay {
		m, ok := p.(payment.MerchantIdentityProvider)
		if !ok || validateProviderSnapshotMetadata(o, b.key, m.MerchantIdentityMetadata()) != nil {
			return nil, errOriginalPaymentBinding
		}
	}
	encoded, err := json.Marshal(cfg)
	if err != nil {
		return nil, errOriginalPaymentBinding
	}
	return &verifiedPaymentGateway{Provider: p, namespace: proof.Namespace(b.key, cfg), configuration: proof.Digest(b.key, b.instanceID, string(encoded))}, nil
}

func (s *PaymentService) getVerifiedOrderGateway(ctx context.Context, o *dbent.PaymentOrder) (*verifiedPaymentGateway, error) {
	b, err := s.classifyPaymentVerification(ctx, o)
	if err != nil {
		return nil, err
	}
	return s.originalVerifiedGateway(ctx, o, b)
}

// This is only a scan filter. The order and historical configuration are
// rechecked before a gateway call or any payment state change.
func knownVerifiedOrderCandidate() predicate.PaymentOrder {
	return func(s *sql.Selector) {
		instances := sql.Table(paymentproviderinstance.Table)
		verifiedInstances := sql.SelectExpr(sql.Expr("CAST(id AS TEXT)")).From(instances).
			Where(sql.In(instances.C(paymentproviderinstance.FieldProviderKey), payment.TypeEasyPay, payment.TypeBEPusdt))
		// A snapshot may carry the original instance ID when the older column is null.
		known := sql.Or(
			sql.In(s.C(paymentorder.FieldProviderKey), payment.TypeEasyPay, payment.TypeBEPusdt),
			sqljson.ValueEQ(paymentorder.FieldProviderSnapshot, payment.TypeEasyPay, sqljson.Path("provider_key")),
			sqljson.ValueEQ(paymentorder.FieldProviderSnapshot, payment.TypeBEPusdt, sqljson.Path("provider_key")),
			sql.In(s.C(paymentorder.FieldProviderInstanceID), verifiedInstances),
			sql.P(func(b *sql.Builder) {
				b.Join(sqljson.ValuePath(paymentorder.FieldProviderSnapshot, sqljson.Path("provider_instance_id"), sqljson.Unquote(true)))
				b.WriteString(" IN (").Join(verifiedInstances.Clone()).WriteByte(')')
			}),
		)
		// Legacy NULL columns must not make NOT(candidate) evaluate to NULL.
		s.Where(sql.P(func(b *sql.Builder) { b.WriteString("COALESCE(").Join(known).WriteString(", FALSE)") }))
	}
}
