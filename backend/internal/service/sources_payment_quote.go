package service

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strconv"
	"time"

	"entgo.io/ent/dialect"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/paymentorder"
	"github.com/Wei-Shaw/sub2api/ent/paymentproviderinstance"
	"github.com/Wei-Shaw/sub2api/ent/setting"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/shopspring/decimal"
)

// QuoteBalanceRecharge is read-only: it neither selects an instance nor calls
// the payment gateway. Creation repeats the calculation before creating an order.
func (s *PaymentService) QuoteBalanceRecharge(ctx context.Context, req CreateOrderRequest) (*RechargePricing, error) {
	cfg, err := s.configService.GetPaymentConfig(ctx)
	if err != nil {
		return nil, err
	}
	if !cfg.Enabled {
		return nil, infraerrors.Forbidden("PAYMENT_DISABLED", "payment system is disabled")
	}
	req.OrderType = payment.OrderTypeBalance
	req.PaymentType = NormalizeVisibleMethod(req.PaymentType)
	if _, err := s.validateOrderInput(ctx, req, cfg); err != nil {
		return nil, err
	}
	user, err := s.userRepo.GetByID(ctx, req.UserID)
	if err != nil {
		return nil, err
	}
	if user.Status != payment.EntityStatusActive {
		return nil, infraerrors.Forbidden("USER_INACTIVE", "user account is disabled")
	}
	currency, sources, err := s.configService.rechargeQuoteRoute(ctx, req.PaymentType)
	if err != nil {
		return nil, err
	}
	return QuoteRechargePricing(cfg, req.Amount, req.PaymentType, currency, sources)
}

// rechargeQuoteRoute uses the same visible-method grouping as checkout. A
// misconfigured candidate must not silently supply a guessed payment currency.
func (s *PaymentConfigService) rechargeQuoteRoute(ctx context.Context, method string) (string, []string, error) {
	method = NormalizeVisibleMethod(method)
	if method == "" || s == nil || s.entClient == nil {
		return "", nil, infraerrors.ServiceUnavailable("PAYMENT_GATEWAY_ERROR", "method_not_configured")
	}
	instances, err := s.entClient.PaymentProviderInstance.Query().Where(paymentproviderinstance.EnabledEQ(true)).All(ctx)
	if err != nil {
		return "", nil, fmt.Errorf("read recharge payment methods: %w", err)
	}
	grouped := s.pcApplyEnabledVisibleMethodInstances(ctx, pcGroupByPaymentType(instances), instances)
	matching := grouped[method]
	if len(matching) == 0 {
		return "", nil, infraerrors.ServiceUnavailable("PAYMENT_GATEWAY_ERROR", "method_not_configured")
	}
	currency := ""
	sources := make([]string, 0, len(matching))
	for _, inst := range matching {
		cfg, err := s.decryptConfig(inst.Config)
		if err != nil {
			return "", nil, infraerrors.ServiceUnavailable("PAYMENT_PROVIDER_MISCONFIGURED", "provider_misconfigured")
		}
		next := paymentProviderConfigCurrency(inst.ProviderKey, cfg)
		if currency != "" && currency != next {
			return "", nil, infraerrors.ServiceUnavailable("PAYMENT_METHOD_CURRENCY_CONFLICT", "payment method has mixed currencies")
		}
		currency = next
		sources = append(sources, inst.ProviderKey)
	}
	return currency, sources, nil
}

func rechargePricingAmounts(p *RechargePricing) (credited, payBase, bonus, fee, payable float64, err error) {
	if p == nil {
		err = fmt.Errorf("recharge pricing unavailable")
		return
	}
	values := []*float64{&credited, &payBase, &bonus, &fee, &payable}
	for i, raw := range []string{p.CreditedAmount, p.PayBase, p.BonusAmount, p.FeeRate, p.PayAmount} {
		*values[i], err = strconv.ParseFloat(raw, 64)
		if err != nil {
			err = fmt.Errorf("invalid server recharge pricing: %w", err)
			return
		}
	}
	return
}

// Re-read policy and the visible route before committing the checkout. Hidden
// instance rotation is allowed only while the confirmed customer quote agrees.
func (s *PaymentService) revalidateRechargeSelection(ctx context.Context, req CreateOrderRequest, sel *payment.InstanceSelection) error {
	cfg, err := s.configService.GetPaymentConfig(ctx)
	if err != nil {
		return err
	}
	return s.revalidateRechargeConfiguration(ctx, s.configService, cfg, req, sel)
}

func (s *PaymentService) revalidateRechargeConfiguration(ctx context.Context, configService *PaymentConfigService, cfg *PaymentConfig, req CreateOrderRequest, sel *payment.InstanceSelection) error {
	if sel == nil || req.rechargePricing == nil {
		return rechargeQuoteChanged()
	}
	if !cfg.Enabled {
		return infraerrors.Forbidden("PAYMENT_DISABLED", "payment system is disabled")
	}
	if _, err := s.validateOrderInput(ctx, req, cfg); err != nil {
		return err
	}
	currency, sources, err := configService.rechargeQuoteRoute(ctx, req.PaymentType)
	if err != nil {
		return err
	}
	matched := false
	for _, source := range sources {
		matched = matched || source == sel.ProviderKey
	}
	if !matched {
		return rechargeQuoteChanged()
	}
	quote, err := QuoteRechargePricing(cfg, req.Amount, req.PaymentType, currency, sources)
	if err != nil {
		return err
	}
	if quote.Fingerprint != req.rechargePricing.Fingerprint {
		return rechargeQuoteChanged()
	}
	return nil
}

// Hold the selected instance through order creation so concurrent checkouts
// cannot both consume its remaining daily capacity. Legacy subscription orders
// retain their existing flow.
func (s *PaymentService) validateRechargeCapacity(ctx context.Context, tx *dbent.Tx, req CreateOrderRequest, sel *payment.InstanceSelection, payAmount float64) error {
	if req.rechargePricing == nil {
		return nil
	}
	if sel == nil {
		return rechargeQuoteChanged()
	}
	id, err := strconv.ParseInt(sel.InstanceID, 10, 64)
	if err != nil || id <= 0 {
		return rechargeQuoteChanged()
	}
	query := tx.PaymentProviderInstance.Query().Where(paymentproviderinstance.IDEQ(id))
	if paymentAuditDialect(s.entClient) == dialect.Postgres {
		query.ForUpdate()
	}
	inst, err := query.Only(ctx)
	if err != nil {
		return err
	}
	if !inst.Enabled || inst.ProviderKey != sel.ProviderKey || inst.PaymentMode != sel.PaymentMode || inst.SupportedTypes != sel.SupportedTypes {
		return rechargeQuoteChanged()
	}
	cfg, err := s.configService.decryptConfig(inst.Config)
	if err != nil {
		return err
	}
	if cfg == nil {
		cfg = make(map[string]string)
	}
	if inst.PaymentMode != "" {
		cfg["paymentMode"] = inst.PaymentMode
	}
	if !maps.Equal(cfg, sel.Config) {
		return rechargeQuoteChanged()
	}
	if inst.Limits == "" {
		return nil
	}
	var limits payment.InstanceLimits
	if err := json.Unmarshal([]byte(inst.Limits), &limits); err != nil {
		return infraerrors.ServiceUnavailable("PAYMENT_PROVIDER_MISCONFIGURED", "invalid payment limits")
	}
	cl, ok := limits[req.PaymentType]
	if !ok && (req.PaymentType == payment.TypeAlipay || req.PaymentType == payment.TypeWxpay) {
		cl = limits[req.PaymentType+"_direct"]
	}
	if (cl.SingleMin > 0 && payAmount < cl.SingleMin) || (cl.SingleMax > 0 && payAmount > cl.SingleMax) {
		return infraerrors.TooManyRequests("NO_AVAILABLE_INSTANCE", "no_available_instance")
	}
	if cl.DailyLimit <= 0 {
		return nil
	}
	orders, err := tx.PaymentOrder.Query().Where(
		paymentorder.ProviderInstanceIDEQ(sel.InstanceID),
		paymentorder.StatusIn(OrderStatusPending, OrderStatusPaid, OrderStatusCompleted, OrderStatusRecharging),
		paymentorder.CreatedAtGTE(payment.DailyUsageStart(time.Now())),
	).All(ctx)
	if err != nil {
		return err
	}
	used := decimal.NewFromFloat(payAmount)
	for _, order := range orders {
		used = used.Add(decimal.NewFromFloat(order.PayAmount))
	}
	if used.GreaterThan(decimal.NewFromFloat(cl.DailyLimit)) {
		return infraerrors.TooManyRequests("NO_AVAILABLE_INSTANCE", "no_available_instance")
	}
	return nil
}

// Recharge creation holds this short database boundary only while freezing the
// order. SHARE also covers keys and provider rows which do not exist yet. NOWAIT
// avoids lock inversion with admin writers; contention asks the user to refresh
// before any gateway call rather than replaying a paid request.
func (s *PaymentService) lockRechargeConfiguration(ctx context.Context, tx *dbent.Tx, req CreateOrderRequest, sel *payment.InstanceSelection) (*PaymentConfig, error) {
	if paymentAuditDialect(s.entClient) == dialect.Postgres {
		if _, err := tx.Client().ExecContext(ctx, "LOCK TABLE settings, payment_provider_instances IN SHARE MODE NOWAIT"); err != nil {
			return nil, rechargeQuoteChanged()
		}
	}
	cfgSvc := *s.configService
	cfgSvc.entClient = tx.Client()
	cfgSvc.settingRepo = &rechargeTransactionSettings{client: tx.Client()}
	cfg, err := cfgSvc.GetPaymentConfig(ctx)
	if err != nil {
		return nil, err
	}
	if err := s.revalidateRechargeConfiguration(ctx, &cfgSvc, cfg, req, sel); err != nil {
		return nil, err
	}
	return cfg, nil
}

// Only settings reads are used by checkout. Embedding the existing interface
// keeps unrelated setting writes out of this transaction adapter.
type rechargeTransactionSettings struct {
	SettingRepository
	client *dbent.Client
}

func (r *rechargeTransactionSettings) GetMultiple(ctx context.Context, keys []string) (map[string]string, error) {
	rows, err := r.client.Setting.Query().Where(setting.KeyIn(keys...)).All(ctx)
	if err != nil {
		return nil, err
	}
	values := make(map[string]string, len(rows))
	for _, row := range rows {
		values[row.Key] = row.Value
	}
	return values, nil
}
func (r *rechargeTransactionSettings) GetValue(ctx context.Context, key string) (string, error) {
	values, err := r.GetMultiple(ctx, []string{key})
	if err != nil {
		return "", err
	}
	value, ok := values[key]
	if !ok {
		return "", ErrSettingNotFound
	}
	return value, nil
}
