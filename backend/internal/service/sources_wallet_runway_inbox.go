package service

import (
	"context"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/sourcesforecast"
)

// One current notice per verified wallet. An administrator's read receipt
// references the channel, tier and issue time. No email recipient is needed.
type walletRunwayNotice struct {
	AccountID int64     `json:"account_id"`
	Tier      int       `json:"tier"`
	LastTier  int       `json:"last_tier,omitempty"`
	Sent      int64     `json:"sent"`
	Seen      time.Time `json:"seen"`
	Unit      string    `json:"unit"`
	Remaining string    `json:"remaining"`
	RetryAt   int64     `json:"retry_at,omitempty"`
}

// Keep the disarmed tier even after its estimate ceases to be usable.
// A repeated reading of the same tier must not generate another event.
func (n *walletRunwayNotice) hide() {
	if n.LastTier == 0 {
		n.LastTier = n.Tier
	}
	n.Tier = 0
}

func (m *WalletManager) hideRunway(ctx context.Context, w ManagedWallet) {
	if w.Runway == nil || w.Runway.Tier == 0 {
		return
	}
	_ = m.Repo.ChangeMetadata(ctx, func(registry *WalletRegistry) error {
		latest, ok := registry.Profiles[w.ID]
		if ok && latest.Revision == w.Revision && latest.Runway != nil && latest.Runway.Seen.Equal(w.Runway.Seen) {
			latest.Runway.hide()
			registry.Profiles[w.ID] = latest
		}
		return nil
	})
}

func (m *WalletManager) updateRunwayInbox(ctx context.Context, state WalletRegistry, w ManagedWallet, obs walletObservation, now time.Time) {
	v := obs.Value
	ids := walletMembers(state, w.ID)
	retry := w.Runway != nil && v.CheckedAt != nil && v.CheckedAt.Equal(w.Runway.Seen) && w.Runway.RetryAt > 0 && now.Unix() >= w.Runway.RetryAt
	if !w.RunwayInbox {
		return
	}
	if !obs.Valid || v.Querying || v.CheckedAt == nil || len(ids) == 0 || len(ids) != len(obs.Names) {
		m.hideRunway(ctx, w)
		return
	}
	owner := w.RepresentativeID
	if w.Provider == "new" {
		owner = ids[0]
	}
	b := &WalletOverviewBalance{Remaining: v.Remaining, Unit: v.Unit, Status: v.Status, Stale: v.Stale, CheckedAt: v.CheckedAt, Error: v.Error,
		sampleAccountID: owner, sampleIdentity: state.Members[owner].Identity}
	if w.Provider == "new" {
		source := state.Sources[w.SourceID]
		if source.LastBalance == nil || source.LastBalance.AccountID != source.AccountID || source.AccountID <= 0 || source.DeletionRevision > 0 {
			m.hideRunway(ctx, w)
			return
		}
		b.sampleIdentity = portalWalletSampleIdentity(source, state.Members[owner].Identity)
		b.balanceAccountID = source.AccountID
	}
	amount, ok := walletFreshAmount(b, now)
	if !ok || b.sampleIdentity == "" {
		m.hideRunway(ctx, w)
		return
	}
	if !v.CheckedAt.After(w.UpdatedAt) || w.Runway != nil && !retry && !v.CheckedAt.After(w.Runway.Seen) {
		return
	}
	// Invalidate stale warnings before reading possibly delayed history. Seen
	// prevents repeated scans. Allow one delayed read if a sample arrives late.
	notice := walletRunwayNotice{}
	if w.Runway != nil {
		notice = *w.Runway
	}
	previous, had := boundedWalletDecimal(notice.Remaining)
	refill := had && amount.Cmp(previous) > 0
	notice.RetryAt = 0
	previousTier := notice.Tier
	notice.hide()
	if notice.Unit != v.Unit || notice.AccountID != owner || refill {
		notice.LastTier = 0
	}
	notice.Seen, notice.AccountID, notice.Unit, notice.Remaining = *v.CheckedAt, owner, v.Unit, v.Remaining
	defer func() {
		_ = m.Repo.ChangeMetadata(ctx, func(current *WalletRegistry) error {
			latest, ok := current.Profiles[w.ID]
			if !ok || !latest.RunwayInbox || latest.Revision != w.Revision {
				return nil
			}
			if prior := latest.Runway; prior != nil && !notice.Seen.After(prior.Seen) {
				if !retry || !notice.Seen.Equal(prior.Seen) || prior.RetryAt != w.Runway.RetryAt {
					return nil
				}
			}
			latest.Runway = &notice
			current.Profiles[w.ID] = latest
			return nil
		})
	}()
	if refill || m.Samples == nil || amount.Sign() <= 0 {
		return
	}
	history, done := context.WithTimeout(ctx, 2*time.Second)
	defer done()
	// Do not poll the same lagging history on every wallet tick.
	samples, err := m.Samples.Since(history, []int64{owner}, now.Add(-24*time.Hour))
	if err != nil {
		if !retry {
			notice.RetryAt = now.Add(time.Minute).Unix()
		}
		return
	}
	rate, d := assessWalletRate(b, walletOverviewInput{Now: now, Samples: map[int64][]WalletBalanceSample{owner: samples}})
	if len(samples) == 0 || d != nil || rate.exact == nil || rate.exact.Sign() <= 0 {
		if !retry && (len(samples) == 0 || d != nil && d.Reason == "snapshot_mismatch") {
			notice.RetryAt = now.Add(time.Minute).Unix()
		}
		if d != nil && d.Reason == "recharged" {
			notice.LastTier = 0
		}
		return
	}
	tier := sourcesforecast.RunwayTier(amount, rate.exact)
	if tier > 0 && (notice.LastTier == 0 || tier < notice.LastTier) {
		notice.Tier, notice.LastTier, notice.Sent = tier, tier, now.Unix()
	} else if tier > 0 && tier == previousTier {
		notice.Tier = tier
	}
}
