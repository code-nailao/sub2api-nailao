package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"strconv"
	"time"

	"entgo.io/ent/dialect"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/ent/paymentauditlog"
	"github.com/Wei-Shaw/sub2api/ent/paymentorder"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/Wei-Shaw/sub2api/internal/payment/proof"
	"github.com/Wei-Shaw/sub2api/internal/payment/provider"
	"github.com/Wei-Shaw/sub2api/internal/pkg/servertiming"
	"github.com/shopspring/decimal"
)

const OrderStatusPaymentReview = "PAYMENT_REVIEW"
const paymentVerificationPending = "payment_verification_pending"

// These two adapters provide authoritative exact-money/identity contracts.
// This boundary never treats a callback, redirect, or UI status as payment proof.
func verifiedPaymentProvider(key string) bool {
	return key == payment.TypeBEPusdt || key == payment.TypeEasyPay
}
func verifiedPaymentOrder(o *dbent.PaymentOrder) bool {
	b, err := storedPaymentVerificationBinding(o)
	return err == nil && verifiedPaymentProvider(b.key)
}
func nativeUSDTOrder(o *dbent.PaymentOrder) bool {
	return o != nil && psStringValue(o.ProviderKey) == payment.TypeBEPusdt
}

func (s *PaymentService) pinVerifiedProvider(ctx context.Context, client *dbent.Client, sel *payment.InstanceSelection, snapshot map[string]any) error {
	if sel == nil || !verifiedPaymentProvider(sel.ProviderKey) {
		return nil
	}
	id, err := strconv.ParseInt(sel.InstanceID, 10, 64)
	if err != nil || id <= 0 {
		return fmt.Errorf("payment provider instance required")
	}
	cfg := make(map[string]string, len(sel.Config)+1)
	for k, v := range sel.Config {
		cfg[k] = v
	}
	cfg["paymentMode"] = sel.PaymentMode
	version, ns, err := proof.Pin(ctx, client, id, sel.ProviderKey, cfg)
	if err != nil {
		return err
	}
	snapshot["provider_version_id"], snapshot["payment_namespace"] = strconv.FormatInt(version, 10), ns
	snapshot["notify_url"], snapshot["return_url"] = cfg["notifyUrl"], cfg["returnUrl"]
	if sel.ProviderKey == payment.TypeBEPusdt {
		addresses, err := payment.ParseBEPusdtWalletAddresses(cfg["walletAddresses"])
		if err != nil {
			return err
		}
		snapshot["crypto_requested_addresses"] = addresses
	}
	return nil
}

func verifiedReturnURL(sel *payment.InstanceSelection) (string, error) {
	u, err := url.Parse(sel.Config["returnUrl"])
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return "", fmt.Errorf("configured HTTPS payment return URL required")
	}
	u.Path, u.RawPath, u.RawQuery, u.Fragment = "/payment/result", "", "", ""
	n, err := url.Parse(sel.Config["notifyUrl"])
	if err != nil || n.Scheme != "https" || n.Host == "" || n.User != nil || n.Path != "/api/v1/payment/webhook/"+sel.ProviderKey || n.RawQuery != "" || n.Fragment != "" {
		return "", fmt.Errorf("configured provider notification URL required")
	}
	return u.String(), nil
}

func cryptoSnapshot(o *dbent.PaymentOrder) *payment.CryptoPaymentDetails {
	var result payment.CryptoPaymentDetails
	data, err := json.Marshal(o.ProviderSnapshot["crypto_payment"])
	if err != nil || string(data) == "null" || json.Unmarshal(data, &result) != nil {
		return nil
	}
	return &result
}

func validateNativePayment(o *dbent.PaymentOrder, q *payment.CryptoPaymentDetails) error {
	n, ok := payment.BEPusdtNetworkByMethod(o.PaymentType)
	if !ok || q == nil || q.Asset != "USDT" || q.Fiat != "CNY" || q.TradeType != n.TradeType || q.Network != n.Network || o.PaymentTradeNo != "" && q.TradeID != o.PaymentTradeNo {
		return proof.ErrConflict
	}
	if _, ok := n.CanonicalAddress(q.Address); !ok {
		return proof.ErrConflict
	}
	amount, err := decimal.NewFromString(q.FiatAmount)
	if err != nil || !amount.Equal(decimal.NewFromFloat(o.PayAmount)) {
		return proof.ErrConflict
	}
	if fixed := cryptoSnapshot(o); fixed != nil && fixed.ChainAmount != "" {
		if fixed.ChainAmount != q.ChainAmount || fixed.TradeType != q.TradeType || !n.SameAddress(fixed.Address, q.Address) {
			return proof.ErrConflict
		}
	} else {
		requested := psSnapshotStringValue(o.ProviderSnapshot["crypto_requested_address"])
		if requested == "" {
			data, _ := json.Marshal(o.ProviderSnapshot["crypto_requested_addresses"])
			addresses := map[string]string{}
			_ = json.Unmarshal(data, &addresses)
			requested = addresses[o.PaymentType]
		}
		if requested != "" && !n.SameAddress(requested, q.Address) {
			return proof.ErrConflict
		}
	}
	return nil
}

func validateNativeProviderConfig(cfg map[string]string, types []string) error {
	if len(types) == 0 {
		return fmt.Errorf("select explicit USDT networks")
	}
	for _, method := range types {
		if _, ok := payment.BEPusdtNetworkByMethod(method); !ok {
			return fmt.Errorf("unknown USDT network")
		}
	}
	_, err := provider.NewBEPusdt("validate", cfg)
	return err
}

func (s *PaymentService) storeNativePaymentCreation(ctx context.Context, o *dbent.PaymentOrder, result *payment.CreatePaymentResponse) error {
	if result == nil || result.CryptoPayment == nil || result.TradeNo != result.CryptoPayment.TradeID {
		return proof.ErrConflict
	}
	if err := validateNativePayment(o, result.CryptoPayment); err != nil {
		return err
	}
	tx, err := s.entClient.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	query := tx.PaymentOrder.Query().Where(paymentorder.IDEQ(o.ID))
	if paymentAuditDialect(s.entClient) == dialect.Postgres {
		query.ForUpdate()
	}
	fresh, err := query.Only(ctx)
	if err != nil {
		return err
	}
	if fresh.UserID != o.UserID || fresh.OutTradeNo != o.OutTradeNo || fresh.PayAmount != o.PayAmount || fresh.PaymentType != o.PaymentType {
		return proof.ErrConflict
	}
	if err := validateNativePayment(fresh, result.CryptoPayment); err != nil {
		return err
	}
	if fresh.PaidAt != nil || fresh.Status == OrderStatusCompleted {
		return tx.Commit()
	}
	if fresh.Status != OrderStatusPending {
		return fmt.Errorf("native checkout state changed; verify original order")
	}
	snapshot := make(map[string]any, len(fresh.ProviderSnapshot)+1)
	for k, v := range fresh.ProviderSnapshot {
		snapshot[k] = v
	}
	details := *result.CryptoPayment
	details.ExpiresAt = fresh.ExpiresAt
	snapshot["crypto_payment"] = &details
	if _, err = tx.PaymentOrder.UpdateOneID(o.ID).SetProviderSnapshot(snapshot).SetPaymentTradeNo(result.TradeNo).SetPayURL(result.PayURL).Save(ctx); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *PaymentService) paymentEvidence(o *dbent.PaymentOrder, p *verifiedPaymentGateway, q *payment.QueryOrderResponse) (*proof.Receipt, error) {
	if q == nil || q.Status != payment.ProviderStatusPaid || q.TradeNo == "" || q.OrderID != paymentBusinessOrderID(o) || q.Currency != PaymentOrderCurrency(o) {
		return nil, fmt.Errorf("payment has not been authoritatively confirmed")
	}
	amount, err := validateVerifiedPaymentAmount(o, q)
	if err != nil {
		return nil, err
	}
	if p.ProviderKey() == payment.TypeEasyPay {
		if err := validateEasyPayOrderAnswer(o, p, q); err != nil {
			return nil, err
		}
	}
	if err := validateProviderNotificationMetadata(o, p.ProviderKey(), q.Metadata); err != nil {
		return nil, err
	}
	r := &proof.Receipt{OrderID: o.ID, Namespace: p.namespace, TradeID: q.TradeNo, ProviderKey: p.ProviderKey(), PaymentType: o.PaymentType, Currency: q.Currency, Amount: amount.String(), Evidence: map[string]string{"order_id": q.OrderID, "trade_id": q.TradeNo, "currency": q.Currency, "amount": amount.String()}}
	if p.ProviderKey() == payment.TypeBEPusdt {
		if err := validateNativePayment(o, q.CryptoPayment); err != nil {
			return nil, err
		}
		c := q.CryptoPayment
		n, _ := payment.BEPusdtNetworkByMethod(o.PaymentType)
		canonicalHash, ok := n.CanonicalHash(c.TransactionHash)
		if !ok {
			return nil, proof.ErrConflict
		}
		r.ChainIdentity = proof.Digest(c.Network, c.Asset, canonicalHash)
		for k, v := range map[string]string{"network": c.Network, "asset": c.Asset, "chain_amount": c.ChainAmount, "address": c.Address, "transaction_hash": canonicalHash} {
			r.Evidence[k] = v
		}
	}
	return r, nil
}

func validateVerifiedPaymentAmount(o *dbent.PaymentOrder, q *payment.QueryOrderResponse) (decimal.Decimal, error) {
	amount, err := decimal.NewFromString(q.AmountExact)
	if err != nil || !amount.IsPositive() || !amount.Equal(decimal.NewFromFloat(o.PayAmount)) {
		return decimal.Zero, proof.ErrConflict
	}
	if o.PaymentTradeNo != "" && q.TradeNo != o.PaymentTradeNo {
		return decimal.Zero, proof.ErrConflict
	}
	return amount, nil
}

func validateEasyPayOrderAnswer(o *dbent.PaymentOrder, p *verifiedPaymentGateway, q *payment.QueryOrderResponse) error {
	if _, err := validateVerifiedPaymentAmount(o, q); err != nil {
		return err
	}
	if q.OrderID != paymentBusinessOrderID(o) || q.TradeNo == "" || q.Currency != PaymentOrderCurrency(o) ||
		!easyPayMerchantMatches(p, q.Metadata["pid"]) || !easyPayMethodMatches(o, p, q.PaymentType) {
		return proof.ErrConflict
	}
	return nil
}

func easyPayMerchantMatches(p *verifiedPaymentGateway, pid string) bool {
	m, ok := p.Provider.(payment.MerchantIdentityProvider)
	return ok && pid != "" && m.MerchantIdentityMetadata()["pid"] == pid
}

func easyPayMethodMatches(o *dbent.PaymentOrder, p *verifiedPaymentGateway, method string) bool {
	m, ok := p.Provider.(payment.PaymentMethodMatcher)
	return ok && method != "" && m.MatchesPaymentMethod(o.PaymentType, method)
}

func paymentAuditOnce(ctx context.Context, c *dbent.Client, id int64, action string, detail any) error {
	exists, err := c.PaymentAuditLog.Query().Where(paymentauditlog.OrderIDEQ(fmt.Sprint(id)), paymentauditlog.ActionEQ(action)).Exist(ctx)
	if err != nil || exists {
		return err
	}
	encoded, err := json.Marshal(detail)
	if err != nil {
		return err
	}
	_, err = c.PaymentAuditLog.Create().SetOrderID(fmt.Sprint(id)).SetAction(action).SetOperator("payment-verifier").SetDetail(string(encoded)).Save(ctx)
	return err
}

// recordPaymentEvidence is the only durable payment-confirmation boundary.
// It does not call fulfillment: recovery may need to repair a receipt first.
func (s *PaymentService) recordPaymentEvidence(ctx context.Context, o *dbent.PaymentOrder, p *verifiedPaymentGateway, q *payment.QueryOrderResponse, approved bool) error {
	r, err := s.paymentEvidence(o, p, q)
	if err != nil {
		return err
	}
	tx, err := s.entClient.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	query := tx.PaymentOrder.Query().Where(paymentorder.IDEQ(o.ID))
	if paymentAuditDialect(s.entClient) == dialect.Postgres {
		query.ForUpdate()
	}
	fresh, err := query.Only(ctx)
	if err != nil {
		return err
	}
	if fresh.UserID != o.UserID || fresh.OutTradeNo != o.OutTradeNo || fresh.PayAmount != o.PayAmount || fresh.Amount != o.Amount || fresh.PaymentType != o.PaymentType ||
		fresh.PaymentTradeNo != o.PaymentTradeNo && fresh.PaymentTradeNo != q.TradeNo ||
		psStringValue(fresh.ProviderKey) != psStringValue(o.ProviderKey) && (psStringValue(o.ProviderKey) != "" || psStringValue(fresh.ProviderKey) != r.ProviderKey) ||
		psStringValue(fresh.ProviderInstanceID) != psStringValue(o.ProviderInstanceID) || !reflect.DeepEqual(fresh.ProviderSnapshot, o.ProviderSnapshot) {
		return proof.ErrConflict
	}
	if psIsRefundStatus(fresh.Status) {
		return fmt.Errorf("refund-related order requires reconciliation")
	}
	if fresh.Status == OrderStatusCompleted {
		return tx.Commit()
	}
	if err := proof.Save(ctx, tx.Client(), r); err != nil {
		return err
	}
	if fresh.PaymentTradeNo == "" || psStringValue(fresh.ProviderKey) == "" {
		update := tx.PaymentOrder.UpdateOneID(o.ID).SetPaymentTradeNo(q.TradeNo)
		// Repair a missing provider column only after strict verification of
		// an original order binding, in the receipt transaction.
		if psStringValue(fresh.ProviderKey) == "" {
			update.SetProviderKey(r.ProviderKey)
		}
		if _, err = update.Save(ctx); err != nil {
			return err
		}
	}
	if !approved && (fresh.Status == OrderStatusPaymentReview || fresh.PaidAt == nil && time.Now().After(fresh.ExpiresAt.Add(paymentGraceMinutes*time.Minute))) {
		_, err = tx.PaymentOrder.UpdateOneID(o.ID).SetStatus(OrderStatusPaymentReview).SetFailedReason("PAYMENT_REQUIRES_REVIEW").Save(ctx)
		if err != nil {
			return err
		}
		if err := paymentAuditOnce(ctx, tx.Client(), o.ID, "PAYMENT_VERIFIED_REVIEW", r.Evidence); err != nil {
			return err
		}
		return tx.Commit()
	}
	if fresh.Status != OrderStatusRecharging {
		b := tx.PaymentOrder.UpdateOneID(o.ID).SetStatus(OrderStatusPaid).SetPaymentTradeNo(q.TradeNo).ClearFailedAt().ClearFailedReason()
		if fresh.PaidAt == nil {
			b.SetPaidAt(time.Now())
		}
		if _, err = b.Save(ctx); err != nil {
			return err
		}
	}
	if err := paymentAuditOnce(ctx, tx.Client(), o.ID, "ORDER_PAID", r.Evidence); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *PaymentService) acceptPaymentEvidence(ctx context.Context, o *dbent.PaymentOrder, p *verifiedPaymentGateway, q *payment.QueryOrderResponse, approved bool) error {
	if err := s.recordPaymentEvidence(ctx, o, p, q, approved); err != nil {
		return err
	}
	fresh, err := s.entClient.PaymentOrder.Get(ctx, o.ID)
	if err != nil {
		return err
	}
	if fresh.Status == OrderStatusPaymentReview || fresh.Status == OrderStatusCompleted {
		return nil
	}
	return s.executeFulfillment(ctx, fresh.ID)
}

func (s *PaymentService) confirmVerifiedNotification(ctx context.Context, o *dbent.PaymentOrder, b paymentVerificationBinding, tradeNo string, metadata map[string]string, signer *verifiedPaymentGateway) error {
	if o.Status == OrderStatusCompleted || o.Status == OrderStatusRefunded {
		return nil
	}
	p, err := s.originalVerifiedGateway(ctx, o, b)
	if err != nil {
		return err
	}
	if signer != nil && p.configuration != signer.configuration {
		return errOriginalPaymentBinding
	}
	if p.ProviderKey() == payment.TypeEasyPay {
		amount, err := decimal.NewFromString(metadata["amount_exact"])
		if err != nil || !amount.IsPositive() || !amount.Equal(decimal.NewFromFloat(o.PayAmount)) ||
			tradeNo == "" || o.PaymentTradeNo != "" && tradeNo != o.PaymentTradeNo || metadata["currency"] != PaymentOrderCurrency(o) ||
			!easyPayMerchantMatches(p, metadata["pid"]) || !easyPayMethodMatches(o, p, metadata["payment_type"]) {
			return proof.ErrConflict
		}
		// A committed receipt can resume local work without a second lookup.
		r, err := proof.Load(ctx, s.entClient, o.ID)
		if err == nil {
			if r.Namespace != p.namespace || r.TradeID != tradeNo || !matchesVerifiedPaymentReceipt(o, b, r) {
				return proof.ErrConflict
			}
			if o.Status == OrderStatusPaymentReview {
				return nil
			}
			return s.executeFulfillment(ctx, o.ID)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	ref := paymentOrderQueryReference(o, p)
	if p.ProviderKey() == payment.TypeBEPusdt && o.PaymentTradeNo == "" {
		ref = tradeNo
	}
	if ref == "" {
		return payment.ErrPaymentOutcomeUnknown
	}
	q, err := queryVerifiedPayment(ctx, p, ref)
	if err != nil {
		return err
	}
	if q == nil || q.TradeNo != tradeNo || metadata["payment_type"] != "" && metadata["payment_type"] != q.PaymentType {
		return proof.ErrConflict
	}
	return s.acceptPaymentEvidence(ctx, o, p, q, false)
}

func (s *PaymentService) requirePaymentReceipt(ctx context.Context, o *dbent.PaymentOrder) error {
	b, err := s.classifyPaymentVerification(ctx, o)
	if err != nil {
		return err
	}
	if !verifiedPaymentProvider(b.key) {
		return nil
	}
	r, err := proof.Load(ctx, s.entClient, o.ID)
	if errors.Is(err, sql.ErrNoRows) {
		// Old PAID/FAILED/RECHARGING rows are not proof. Query the immutable
		// provider identity, verify it, then repair the receipt transactionally.
		p, e := s.originalVerifiedGateway(ctx, o, b)
		if e != nil {
			return e
		}
		ref := paymentOrderQueryReference(o, p)
		if ref == "" || p.ProviderKey() == payment.TypeBEPusdt && o.PaymentTradeNo == "" {
			return payment.ErrPaymentOutcomeUnknown
		}
		q, e := queryVerifiedPayment(ctx, p, ref)
		if e != nil {
			return e
		}
		if e = s.recordPaymentEvidence(ctx, o, p, q, false); e != nil {
			return e
		}
		fresh, e := s.entClient.PaymentOrder.Get(ctx, o.ID)
		if e != nil {
			return e
		}
		if fresh.Status == OrderStatusPaymentReview {
			return fmt.Errorf("payment requires administrator review")
		}
		*o = *fresh
		r, err = proof.Load(ctx, s.entClient, o.ID)
	}
	if err != nil {
		return fmt.Errorf("verified payment receipt required: %w", err)
	}
	if !matchesVerifiedPaymentReceipt(o, b, r) {
		return proof.ErrConflict
	}
	return nil
}

func matchesVerifiedPaymentReceipt(o *dbent.PaymentOrder, b paymentVerificationBinding, r *proof.Receipt) bool {
	return r != nil && r.ProviderKey == b.key && r.Namespace != "" && (b.namespace == "" || r.Namespace == b.namespace) &&
		r.TradeID != "" && r.TradeID == o.PaymentTradeNo && r.PaymentType == o.PaymentType && r.Currency == PaymentOrderCurrency(o) &&
		r.Amount == decimal.NewFromFloat(o.PayAmount).String() && r.Evidence["order_id"] == paymentBusinessOrderID(o)
}

func queryVerifiedPayment(ctx context.Context, p *verifiedPaymentGateway, ref string) (*payment.QueryOrderResponse, error) {
	finishProviderCall := servertiming.ObserveDependency(ctx, "payment")
	defer finishProviderCall()
	return p.QueryOrder(ctx, ref)
}

func (s *PaymentService) completeVerifiedOrder(ctx context.Context, o *dbent.PaymentOrder, lease *paymentFulfillmentLease, action string) error {
	if lease == nil {
		return fmt.Errorf("payment fulfillment lease required")
	}
	tx, err := s.entClient.Tx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	n, err := tx.PaymentOrder.Update().Where(paymentorder.IDEQ(o.ID), paymentorder.StatusEQ(OrderStatusRecharging), paymentorder.UpdatedAtEQ(lease.version)).SetStatus(OrderStatusCompleted).SetCompletedAt(time.Now()).Save(ctx)
	if err != nil {
		return err
	}
	if n != 1 {
		return fmt.Errorf("payment fulfillment lease changed")
	}
	if err := paymentAuditOnce(ctx, tx.Client(), o.ID, action, map[string]any{"creditedAmount": o.Amount, "payAmount": o.PayAmount}); err != nil {
		return err
	}
	if err := queuePaymentPostCommit(ctx, tx.Client(), o, action); err != nil {
		return err
	}
	return tx.Commit()
}

// Reconciliation is bounded and owned by the upstream payment worker. Unknown
// submissions are never POSTed again, and PAID/FAILED work requires a receipt.
func (s *PaymentService) reconcileVerifiedPaymentOrders(ctx context.Context) (int, error) {
	if err := s.reviewExpiredUnknownNativeOrders(ctx); err != nil {
		return 0, err
	}
	orders, err := s.entClient.PaymentOrder.Query().Where(
		knownVerifiedOrderCandidate(), paymentorder.PaidAtIsNil(),
		paymentorder.StatusIn(OrderStatusPending, OrderStatusFailed, OrderStatusExpired, OrderStatusCancelled),
		paymentorder.CreatedAtGTE(time.Now().Add(-7*24*time.Hour)),
	).Order(dbent.Asc(paymentorder.FieldUpdatedAt)).Limit(20).All(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, o := range orders {
		if ctx.Err() != nil {
			break
		}
		r, e := proof.Load(ctx, s.entClient, o.ID)
		if e == nil && r != nil {
			if o.Status != OrderStatusPaymentReview && s.executeFulfillment(ctx, o.ID) == nil {
				n++
			}
			continue
		}
		if e != nil && !errors.Is(e, sql.ErrNoRows) {
			return n, e
		}
		b, err := s.classifyPaymentVerification(ctx, o)
		if err == nil && verifiedPaymentProvider(b.key) && s.checkVerifiedPayment(ctx, o, b, false) == checkPaidResultAlreadyPaid {
			n++
		}
		// Rotate unconfirmed work without touching a claimed fulfillment lease.
		_, _ = s.entClient.PaymentOrder.Update().Where(paymentorder.IDEQ(o.ID), paymentorder.UpdatedAtEQ(o.UpdatedAt), paymentorder.PaidAtIsNil(), paymentorder.StatusEQ(o.Status)).SetUpdatedAt(time.Now()).Save(ctx)
	}
	return n, nil
}

func (s *PaymentService) checkVerifiedPayment(ctx context.Context, o *dbent.PaymentOrder, b paymentVerificationBinding, cancel bool) string {
	p, err := s.originalVerifiedGateway(ctx, o, b)
	if err != nil {
		return paymentVerificationPending
	}
	ref := paymentOrderQueryReference(o, p)
	if ref == "" {
		return paymentVerificationPending
	}
	q, err := queryVerifiedPayment(ctx, p, ref)
	if err != nil || q == nil {
		return paymentVerificationPending
	}
	if q.Status == payment.ProviderStatusPaid {
		if s.acceptPaymentEvidence(ctx, o, p, q, false) != nil {
			return paymentVerificationPending
		}
		return checkPaidResultAlreadyPaid
	}
	if p.ProviderKey() == payment.TypeEasyPay {
		if q.Status != payment.ProviderStatusPending || validateEasyPayOrderAnswer(o, p, q) != nil {
			return paymentVerificationPending
		}
		return ""
	}
	if p.ProviderKey() == payment.TypeBEPusdt {
		if q.OrderID != paymentBusinessOrderID(o) || validateNativePayment(o, q.CryptoPayment) != nil || q.Status == payment.ProviderStatusConfirming {
			return paymentVerificationPending
		}
		if cancel && q.Status == payment.ProviderStatusPending {
			cp, ok := p.Provider.(payment.CancelableProvider)
			if !ok || cp.CancelPayment(ctx, ref) != nil {
				return paymentVerificationPending
			}
			after, err := queryVerifiedPayment(ctx, p, ref)
			if err != nil || after == nil || after.OrderID != q.OrderID {
				return paymentVerificationPending
			}
			if after.Status == payment.ProviderStatusPaid {
				if s.acceptPaymentEvidence(ctx, o, p, after, false) != nil {
					return paymentVerificationPending
				}
				return checkPaidResultAlreadyPaid
			}
			if validateNativePayment(o, after.CryptoPayment) != nil || (after.Status != "cancelled" && after.Status != "expired" && after.Status != payment.ProviderStatusFailed) {
				return paymentVerificationPending
			}
			return ""
		}
		if q.Status == payment.ProviderStatusPending && cancel {
			return paymentVerificationPending
		}
	}
	return ""
}

// The business reference is random for modern orders; only genuinely empty
// legacy rows use the old numeric alias. Never accept an alias for a modern row.
func paymentBusinessOrderID(o *dbent.PaymentOrder) string {
	if o.OutTradeNo != "" {
		return o.OutTradeNo
	}
	return orderIDPrefix + strconv.FormatInt(o.ID, 10)
}

// ReconcileNativePayment binds an unknown creation outcome using authoritative
// gateway data. The administrator supplies only a reference, never an amount.
// Paid results still go through the same evidence transaction and review gate.
func (s *PaymentService) ReconcileNativePayment(ctx context.Context, id int64, tradeID string) error {
	o, err := s.entClient.PaymentOrder.Get(ctx, id)
	if err != nil {
		return err
	}
	if !nativeUSDTOrder(o) || psIsRefundStatus(o.Status) {
		return proof.ErrConflict
	}
	if o.PaymentTradeNo != "" && o.PaymentTradeNo != tradeID {
		return proof.ErrConflict
	}
	p, err := s.getVerifiedOrderGateway(ctx, o)
	if err != nil {
		return err
	}
	q, err := queryVerifiedPayment(ctx, p, tradeID)
	if err != nil {
		return err
	}
	if q == nil || q.OrderID != paymentBusinessOrderID(o) || q.TradeNo != tradeID {
		return proof.ErrConflict
	}
	if err = validateNativePayment(o, q.CryptoPayment); err != nil {
		return err
	}
	if q.Status == payment.ProviderStatusPaid {
		return s.acceptPaymentEvidence(ctx, o, p, q, false)
	}
	if q.Status != payment.ProviderStatusPending || o.Status != OrderStatusPending {
		return payment.ErrPaymentOutcomeUnknown
	}
	if err = s.storeNativePaymentCreation(ctx, o, &payment.CreatePaymentResponse{TradeNo: q.TradeNo, PayURL: q.PayURL, CryptoPayment: q.CryptoPayment}); err != nil {
		return err
	}
	s.writeAuditLog(ctx, id, "USDT_ADMIN_RECONCILED", "admin", map[string]any{"trade_id": tradeID, "gateway_status": q.Status})
	return nil
}

// A missing gateway trade ID cannot prove payment or cancellation. Preserve the
// original order for investigation, without occupying normal pending slots forever.
func (s *PaymentService) reviewExpiredUnknownNativeOrders(ctx context.Context) error {
	rows, err := s.entClient.PaymentOrder.Query().Where(paymentorder.ProviderKeyEQ(payment.TypeBEPusdt), paymentorder.StatusEQ(OrderStatusPending), paymentorder.PaidAtIsNil(), paymentorder.PaymentTradeNoEQ(""), paymentorder.ExpiresAtLT(time.Now())).Order(dbent.Asc(paymentorder.FieldID)).Limit(20).All(ctx)
	if err != nil {
		return err
	}
	for _, o := range rows {
		tx, err := s.entClient.Tx(ctx)
		if err != nil {
			return err
		}
		n, err := tx.PaymentOrder.Update().Where(paymentorder.IDEQ(o.ID), paymentorder.StatusEQ(OrderStatusPending), paymentorder.PaidAtIsNil(), paymentorder.PaymentTradeNoEQ("")).SetStatus(OrderStatusPaymentReview).SetFailedReason("PAYMENT_CREATION_OUTCOME_UNKNOWN").Save(ctx)
		if err == nil && n > 0 {
			err = paymentAuditOnce(ctx, tx.Client(), o.ID, "PAYMENT_CREATION_REVIEW", map[string]string{"reason": "expired without gateway trade reference; no new payment submitted"})
		}
		if err == nil {
			err = tx.Commit()
		} else {
			_ = tx.Rollback()
		}
		if err != nil {
			return err
		}
	}
	return nil
}
