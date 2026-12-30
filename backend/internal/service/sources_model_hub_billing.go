package service

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/shopspring/decimal"
	hub "sources.local/modelhub"
)

var errHubReceipt = errors.New("unverified model hub receipt")

// HubHold rounds up at the balance scale. Settlement rounds only the final product.
func HubHold(maxCost string, rate float64) (float64, error) {
	if rate != 0 && ValidateGroupRate(rate) != nil {
		return 0, ErrInvalidGroupRate
	}
	return hub.MaxCredits(maxCost, rate)
}

// A pricing read failure must not silently change a personal rate into the group default.
func (m *ModelHub) quoteHub(ctx context.Context, t *HubTask, k *APIKey, a *Account) error {
	if t == nil || k == nil || a == nil || k.IsTeamKey() || k.GroupID == nil ||
		t.UserID != k.UserID || t.KeyID != k.ID || t.GroupID != *k.GroupID || t.AccountID != a.ID ||
		t.Model == "" || len(t.Model) > 100 || a.Type != AccountTypeAPIKey || a.Platform != PlatformOpenAI {
		return ErrHubConflict
	}
	if m.keys == nil || m.keys.groupRepo == nil || m.keys.userGroupRateRepo == nil {
		return ErrBillingServiceUnavailable
	}
	group, err := m.keys.groupRepo.GetByIDLite(ctx, t.GroupID)
	if err != nil {
		return err
	}
	if group == nil || group.ID != t.GroupID || !group.IsActive() || group.SubscriptionType != SubscriptionTypeStandard || group.Platform != PlatformOpenAI {
		return ErrHubConflict
	}
	override, err := m.keys.userGroupRateRepo.GetByUserAndGroup(ctx, t.UserID, t.GroupID)
	if err != nil {
		return err
	}
	rate := group.RateMultiplier
	if override != nil {
		rate = *override
	}
	hold, err := HubHold(t.MaxCost, rate)
	if err != nil {
		return err
	}
	accountRate := a.BillingRateMultiplier()
	if _, err := HubHold(t.MaxCost, accountRate); err != nil {
		return err
	}
	t.Rate, t.Hold, t.AccountRate = rate, hold, accountRate
	t.AccountDefault = a.RateMultiplier == nil || *a.RateMultiplier < 0
	return nil
}

// HubCostMatches prevents a later receipt or manual release from replacing an
// observed fee. A release may omit a previously confirmed zero.
func HubCostMatches(previous, current string) bool {
	if current != "" && !hub.ValidCost(current) {
		return false
	}
	if previous == "" {
		return true
	}
	if !hub.ValidCost(previous) {
		return false
	}
	prior, err := decimal.NewFromString(previous)
	if err != nil {
		return false
	}
	if current == "" {
		return prior.IsZero()
	}
	next, err := decimal.NewFromString(current)
	return err == nil && prior.Equal(next)
}

func hubAmount(cost decimal.Decimal, rate float64) float64 {
	return cost.Mul(decimal.NewFromFloat(rate)).Round(UsageBillingMonetaryScale).InexactFloat64()
}

// HubBilling constructs a native usage claim solely from the locked quote and the
// verified receipt. The ledger can reproduce it under the task row lock. It only
// fills the task's terminal fields after all checks have succeeded.
func HubBilling(t *HubTask, r HubReceipt) (*UsageBillingCommand, *UsageLog, error) {
	if t == nil || !hub.ValidID(t.ID) || len(t.ID) > 54 || t.Fingerprint == "" || t.Model == "" || len(t.Model) > 100 ||
		t.UserID <= 0 || t.KeyID <= 0 || t.GroupID <= 0 || t.AccountID <= 0 ||
		!hub.ValidID(r.ID) || t.UpstreamID != "" && r.ID != t.UpstreamID ||
		r.Model != "" && r.Model != t.Model || r.Cost == "" || !HubCostMatches(t.Cost, r.Cost) ||
		r.InputTokens < 0 || r.InputTokens > math.MaxInt32 || r.OutputTokens < 0 || r.OutputTokens > math.MaxInt32 ||
		r.Outputs < 0 || r.Outputs > math.MaxInt32 || r.ExpiresAt < 0 {
		return nil, nil, errHubReceipt
	}
	switch r.Status {
	case "completed", "failed", "cancelled", "expired":
	default:
		return nil, nil, errHubReceipt
	}

	hold, err := HubHold(t.MaxCost, t.Rate)
	if err != nil || hold != t.Hold {
		return nil, nil, errHubReceipt
	}
	if _, err := HubHold(t.MaxCost, t.AccountRate); err != nil {
		return nil, nil, errHubReceipt
	}
	// Compare the unrounded USD amount even for a free personal rate. A
	// sub-cent overage can disappear when rounding (or multiplying by zero).
	ceiling, _ := decimal.NewFromString(t.MaxCost)
	cost, err := decimal.NewFromString(r.Cost)
	if err != nil || cost.GreaterThan(ceiling) {
		return nil, nil, errHubReceipt
	}
	actual := hubAmount(cost, t.Rate)
	if actual > hold {
		return nil, nil, errHubReceipt
	}

	endpoint := "/v1" + t.Path
	mode := string(BillingModePerRequest)
	log := &UsageLog{
		RequestID: "model-hub:" + t.ID, UserID: t.UserID, APIKeyID: t.KeyID,
		AccountID: t.AccountID, GroupID: evidenceValue(&t.GroupID),
		Model: t.Model, RequestedModel: t.Model, UpstreamResponseModel: optionalTrimmedStringPtr(r.Model),
		UpstreamModelMismatch: upstreamModelMismatch(t.Model, r.Model),
		InboundEndpoint:       &endpoint, UpstreamEndpoint: &endpoint,
		Stream: t.Stream, RequestType: RequestTypeFromLegacy(t.Stream, false),
		BillingType: BillingTypeBalance, BillingMode: &mode,
		RateMultiplier: t.Rate, AccountRateMultiplier: evidenceValue(&t.AccountRate),
		InputTokens: r.InputTokens, OutputTokens: r.OutputTokens,
		TotalCost: cost.InexactFloat64(), ActualCost: actual, CreatedAt: time.Now().UTC(),
	}
	switch t.Capability {
	case hub.Image:
		log.ImageCount, log.MediaType = r.Outputs, optionalTrimmedStringPtr(hub.Image)
		if log.ImageCount > 0 {
			// Usage records require a size tier. The receipt provides no measured
			// dimensions, so record the native default without repricing the job.
			size := ResolveImageBillingSize("", nil)
			log.ImageSize, log.ImageSizeSource = &size.BillingSize, &size.Source
		}
	case hub.Video:
		log.VideoCount, log.MediaType = r.Outputs, optionalTrimmedStringPtr(hub.Video)
	case hub.Speech, hub.Transcription:
		log.MediaType = optionalTrimmedStringPtr("audio")
	case hub.Text, hub.Decisions, hub.Embeddings, hub.Rerank:
	default:
		return nil, nil, errHubReceipt
	}

	e := usageEvidenceFromLog(log, "model_hub")
	e.UpstreamRequestID = evidenceID(r.ID)
	e.PricingAt, e.PricingSource = t.CreatedAt.UTC(), "reservation"
	e.AccountRateSource = "account"
	if t.AccountDefault {
		e.AccountRateSource = "default"
	}
	// Available balance was already reduced by the reservation. HubFinish
	// returns the unused part and applies only the enabled quotas under lock.
	cmd := &UsageBillingCommand{
		RequestID: log.RequestID, RequestPayloadHash: t.Fingerprint, Evidence: e,
		UserID: t.UserID, APIKeyID: t.KeyID, AccountID: t.AccountID, AccountType: AccountTypeAPIKey,
		Model: t.Model, BillingType: BillingTypeBalance, InputTokens: log.InputTokens,
		OutputTokens: log.OutputTokens, ImageCount: log.ImageCount, MediaType: optionalStringValue(log.MediaType),
		APIKeyQuotaCost: actual, APIKeyRateLimitCost: actual, AccountQuotaCost: hubAmount(cost, t.AccountRate),
	}
	cmd.Normalize()
	t.UpstreamID, t.Result, t.Cost, t.Actual = r.ID, r.Status, r.Cost, actual
	t.Outputs, t.ExpiresAt, t.Reason = r.Outputs, r.ExpiresAt, ""
	return cmd, log, nil
}

// Explicit release is restricted to a confirmed non-charge. A completed
// request with a verified zero cost still has a usage claim.
func hubRelease(t *HubTask, r HubReceipt) error {
	if !HubCostMatches(t.Cost, r.Cost) || !HubCostMatches("0", r.Cost) {
		return errHubReceipt
	}
	if r.Model != "" && r.Model != t.Model || r.ID != "" && (!hub.ValidID(r.ID) || t.UpstreamID != "" && t.UpstreamID != r.ID) {
		return errHubReceipt
	}
	switch r.Status {
	case "":
		r.Status = "failed"
	case "failed", "cancelled", "expired":
	default:
		return errHubReceipt
	}
	if r.ID != "" {
		t.UpstreamID = r.ID
	}
	t.Result, t.Cost, t.Actual, t.Outputs = r.Status, r.Cost, 0, 0
	return nil
}

func (m *ModelHub) finish(ctx context.Context, t *HubTask, r HubReceipt, release bool) error {
	if t == nil || m.ledger == nil {
		return ErrHubConflict
	}
	final := *t
	var cmd *UsageBillingCommand
	var log *UsageLog
	var err error
	state := "settled"
	if release {
		state = "released"
		err = hubRelease(&final, r)
	} else {
		cmd, log, err = HubBilling(&final, r)
	}
	if err != nil {
		return err
	}
	billingCtx, cancel := detachedBillingContext(ctx)
	defer cancel()
	first, err := m.ledger.HubFinish(billingCtx, &final, cmd, log, release)
	if err != nil {
		return err
	}
	if !first {
		saved, err := m.ledger.HubGet(billingCtx, t.ID)
		if err != nil {
			return err
		}
		if saved == nil || saved.State != state || saved.Result != final.Result || saved.UpstreamID != final.UpstreamID ||
			!HubCostMatches(saved.Cost, final.Cost) || saved.Actual != final.Actual {
			return ErrHubConflict
		}
		*t = *saved
		return nil
	}
	final.State = state
	*t = final
	m.afterHubReserve(ctx, t)
	if !release && m.gateway != nil && m.gateway.deferredService != nil {
		m.afterHubUsage(ctx, t, log)
	}
	return nil
}

// Invalidate on reservation, release and capture. Never replay a committed
// transaction or enqueue a second balance/key increment on a cache failure.
func (m *ModelHub) afterHubReserve(ctx context.Context, t *HubTask) {
	cacheCtx, cancel := detachedBillingContext(ctx)
	defer cancel()
	if m.cache != nil {
		_ = m.cache.InvalidateUserBalance(cacheCtx, t.UserID)
		_ = m.cache.InvalidateAPIKeyRateLimit(cacheCtx, t.KeyID)
	}
	if m.keys != nil && m.keys.apiKeyRepo != nil {
		m.keys.InvalidateAuthCacheByUserID(cacheCtx, t.UserID)
	}
}

func (m *ModelHub) afterHubUsage(ctx context.Context, t *HubTask, log *UsageLog) {
	postCtx, cancel := detachedBillingContext(ctx)
	defer cancel()
	deps := m.gateway.billingDeps()
	deps.cfg = m.gateway.cfg
	p := &postUsageBillingParams{
		Cost: &CostBreakdown{TotalCost: log.TotalCost, ActualCost: log.ActualCost},
		User: &User{ID: t.UserID}, APIKey: &APIKey{ID: t.KeyID, GroupID: log.GroupID},
		Account:  &Account{ID: t.AccountID, Type: AccountTypeAPIKey},
		Platform: PlatformOpenAI, AccountRateMultiplier: t.AccountRate, BalanceAlreadyReserved: true,
		DeductionKey: balanceNotifyDeductionKey(t.KeyID, log.RequestID),
	}
	// Current entities are optional notification targets only. Their pricing
	// and availability can never affect the committed charge.
	if deps.balanceNotifyService != nil && t.Settlement != nil {
		if t.Settlement.NewBalance != nil && deps.userRepo != nil {
			if user, err := deps.userRepo.GetByID(postCtx, t.UserID); err == nil && user != nil {
				p.User = user
			}
		}
		if t.Settlement.QuotaState != nil && deps.accountRepo != nil {
			if account, err := deps.accountRepo.GetByID(postCtx, t.AccountID); err == nil && account != nil {
				p.Account = account
			}
		}
	}
	finalizePostUsageBilling(postCtx, p, deps, t.Settlement)
}
