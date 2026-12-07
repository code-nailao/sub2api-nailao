package service

import (
	"context"
	"fmt"
	"maps"
	"strconv"

	"entgo.io/ent/dialect"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/paymentproviderinstance"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// The local order commit is the acceptance boundary. A pause that wins the
// row update prevents acceptance even if checkout previously selected the
// instance. An already accepted order may finish its single provider request.
// Do not hold this lock during a network call.
func (s *PaymentService) lockCheckoutProvider(ctx context.Context, tx *dbent.Tx, req CreateOrderRequest, sel *payment.InstanceSelection) (*dbent.PaymentProviderInstance, error) {
	unavailable := func() error {
		if req.rechargePricing != nil {
			return rechargeQuoteChanged()
		}
		return infraerrors.ServiceUnavailable("PAYMENT_GATEWAY_ERROR", "method_not_configured")
	}
	if sel == nil {
		return nil, unavailable()
	}
	id, err := strconv.ParseInt(sel.InstanceID, 10, 64)
	if err != nil || id <= 0 {
		return nil, unavailable()
	}
	inst, err := lockPaymentProviderInstance(ctx, tx, id)
	if dbent.IsNotFound(err) {
		return nil, unavailable()
	}
	if err != nil {
		return nil, fmt.Errorf("check checkout provider: %w", err)
	}
	if !inst.Enabled || inst.ProviderKey != sel.ProviderKey || inst.PaymentMode != sel.PaymentMode || inst.SupportedTypes != sel.SupportedTypes {
		return nil, unavailable()
	}
	cfg, err := s.configService.decryptConfig(inst.Config)
	if err != nil {
		return nil, err
	}
	if cfg == nil {
		cfg = make(map[string]string)
	}
	if inst.PaymentMode != "" {
		cfg["paymentMode"] = inst.PaymentMode
	}
	if !maps.Equal(cfg, sel.Config) {
		return nil, unavailable()
	}
	return inst, nil
}

func lockPaymentProviderInstance(ctx context.Context, tx *dbent.Tx, id int64) (*dbent.PaymentProviderInstance, error) {
	q := tx.PaymentProviderInstance.Query().Where(paymentproviderinstance.IDEQ(id))
	if paymentAuditDialect(tx.Client()) == dialect.Postgres {
		q.ForUpdate()
	}
	return q.Only(ctx)
}
