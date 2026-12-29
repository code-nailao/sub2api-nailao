package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/mail"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
	"github.com/google/uuid"
)

var ErrWalletRegistryConflict = infraerrors.Conflict("wallet_settings_changed", "Wallet settings changed; reload before saving")
var ErrWalletProfileNotFound = infraerrors.NotFound("wallet_profile_not_found", "Wallet not found")
var ErrWalletMemberLinked = infraerrors.Conflict("wallet_member_linked", "A selected channel belongs to another wallet")
var ErrWalletRebind = infraerrors.Conflict("wallet_rebind_required", "Channel identity changed; confirm wallet membership again")
var ErrWalletSetup = infraerrors.BadRequest("wallet_settings_invalid", "Check the wallet, verified query channel, threshold and recipients")
var ErrWalletBridge = infraerrors.New(503, "wallet_bridge_unavailable", "Wallet source synchronization is not ready")

type WalletManager struct {
	Repo           WalletRegistryRepository
	Reader         *AccountWalletReader
	Accounts       AccountRepository
	Settings       SettingRepository
	Mail           WalletEmailSender
	Samples        AccountWalletSamplesRepository
	IdentitySecret string
}

func WalletBridgeToken(secret string) string {
	if len(secret) < 32 {
		return ""
	}
	h := hmac.New(sha256.New, []byte(secret))
	_, _ = h.Write([]byte("sources-wallet-snapshot-bridge/v1"))
	return hex.EncodeToString(h.Sum(nil))
}

// Kept byte-compatible with the previously deployed Portal binding marker.
func SourcesBalanceMarker(a *Account, secret string) string {
	endpoints := map[string]string{}
	if values, ok := a.Credentials["api_base_urls"].(map[string]any); ok {
		for protocol, v := range values {
			if endpoint, ok := v.(string); ok {
				endpoints[protocol] = strings.TrimSpace(endpoint)
			}
		}
	}
	material, _ := json.Marshal([]any{"sources-balance-identity/v1", a.ID, a.CreatedAt.UTC().UnixNano(), a.Platform, a.Type, strings.TrimSpace(a.GetCredential("base_url")), a.GetCredential("api_key"), strings.TrimSpace(a.GetCredential("account_mode")), a.GetAPIProtocol(), endpoints})
	h := hmac.New(sha256.New, []byte(secret))
	_, _ = h.Write(material)
	return "v1:" + hex.EncodeToString(h.Sum(nil))
}

func (m *WalletManager) DefaultRecipients(ctx context.Context) []string {
	if m.Settings == nil {
		return []string{}
	}
	raw, err := m.Settings.GetValue(ctx, SettingKeyAccountQuotaNotifyEmails)
	if err != nil {
		return []string{}
	}
	return filterVerifiedEmails(ParseNotifyEmails(raw))
}

func (m *WalletManager) accounts(ctx context.Context, ids []int64) (map[int64]*Account, error) {
	rows, err := m.Accounts.GetByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	result := map[int64]*Account{}
	for _, a := range rows {
		if a != nil {
			result[a.ID] = a
		}
	}
	return result, nil
}

func walletMembers(state WalletRegistry, id string) []int64 {
	if id == "" {
		return []int64{}
	}
	ids := []int64{}
	for accountID, member := range state.Members {
		if member.WalletID == id {
			ids = append(ids, accountID)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

func (m *WalletManager) Resolve(ctx context.Context, a *Account) (*Account, *ManagedWallet, error) {
	state, err := m.Repo.Read(ctx)
	if err != nil {
		return nil, nil, err
	}
	member := state.Members[a.ID]
	if member.WalletID == "" {
		return a, nil, nil
	}
	wallet, ok := state.Profiles[member.WalletID]
	if !ok || member.Identity != AccountWalletIdentity(a) {
		return nil, nil, ErrWalletRebind
	}
	if wallet.Provider == "new" {
		return nil, &wallet, nil
	}
	rows, err := m.accounts(ctx, []int64{wallet.RepresentativeID})
	if err != nil {
		return nil, nil, err
	}
	rep := rows[wallet.RepresentativeID]
	if rep == nil || !walletAccountSupported(rep) || state.Members[rep.ID].WalletID != wallet.ID || state.Members[rep.ID].Identity != AccountWalletIdentity(rep) {
		return nil, nil, ErrWalletRebind
	}
	return rep, &wallet, nil
}

func (m *WalletManager) Scope(ctx context.Context, a *Account) (string, error) {
	target, w, err := m.Resolve(ctx, a)
	if err != nil {
		return "", err
	}
	if w == nil {
		return AccountWalletIdentity(a), nil
	}
	scope := w.ID + ":" + strconv.FormatInt(w.Revision, 10) + ":" + AccountWalletIdentity(a)
	if target != nil {
		scope += ":" + AccountWalletIdentity(target)
	}
	return scope, nil
}

func (m *WalletManager) IsQueryChannel(ctx context.Context, a *Account) bool {
	target, w, err := m.Resolve(ctx, a)
	return err == nil && (w == nil || w.Provider == "sub" && target != nil && target.ID == a.ID)
}

func (m *WalletManager) ExternalBalance(ctx context.Context, wallet ManagedWallet) AccountWallet {
	state, err := m.Repo.Read(ctx)
	if err != nil {
		return walletFailure("wallet_snapshot_unavailable")
	}
	source, ok := state.Sources[wallet.SourceID]
	if !ok {
		return walletFailure("source_not_found")
	}
	value := AccountWallet{Status: source.Status, Error: source.Error, LastAttemptAt: &source.LastCheckedAt, NextCheckAt: &source.NextCheckAt, QueryURL: source.Origin}
	if source.Status == "ok" || source.Status == "low" {
		value.Status = "ready"
	}
	if b := source.LastBalance; b != nil {
		value.Remaining, value.Unit, value.CheckedAt = b.Remaining, b.Unit, &b.CheckedAt
		value.AutoRefresh = true
		value.Stale = value.Status != "ready" || time.Since(b.CheckedAt) > 12*time.Minute
	}
	if time.Since(state.PortalSeenAt) > 2*time.Minute {
		value.Status = "error"
		value.Error = "wallet_bridge_unavailable"
		value.Stale = true
	}
	return value
}

func (m *WalletManager) decorate(ctx context.Context, value AccountWallet, wallet *ManagedWallet) AccountWallet {
	if wallet == nil {
		return value
	}
	if wallet.Alert.Enabled {
		if comparison, valid := walletAmountComparison(value, wallet.Alert, time.Now()); valid && comparison <= 0 {
			value.Status = "low"
		}
	}
	value.WalletID, value.WalletName, value.Provider, value.RepresentativeID = wallet.ID, wallet.Name, wallet.Provider, wallet.RepresentativeID
	if wallet.Provider == "new" {
		value.SourceID = wallet.SourceID
	}
	if state, err := m.Repo.Read(ctx); err == nil {
		value.SharedCount = len(walletMembers(state, wallet.ID))
	}
	return value
}

func (m *WalletManager) View(ctx context.Context, accountID int64) (WalletSettingsView, error) {
	state, err := m.Repo.Read(ctx)
	if err != nil {
		return WalletSettingsView{}, err
	}
	rows, err := m.accounts(ctx, []int64{accountID})
	if err != nil {
		return WalletSettingsView{}, err
	}
	a := rows[accountID]
	if a == nil || !walletAccountSupported(a) {
		return WalletSettingsView{}, ErrWalletUnsupported
	}
	w := state.Profiles[state.Members[accountID].WalletID]
	if w.ID == "" {
		w = ManagedWallet{Name: a.Name, Provider: "sub", RepresentativeID: a.ID, Alert: WalletAlertRule{UseDefaultRecipients: true, Recipients: []string{}}}
	}
	view := WalletSettingsView{Wallet: w, Members: []WalletCandidate{}, Candidates: []WalletCandidate{}, Wallets: []ManagedWallet{}, DefaultRecipients: m.DefaultRecipients(ctx), Deliveries: []WalletDelivery{}, BridgeReady: state.PortalImported}
	view.Balance = m.Reader.Read(ctx, a, false)
	memberIDs := walletMembers(state, w.ID)
	memberAccounts, err := m.accounts(ctx, memberIDs)
	if err != nil {
		return view, err
	}
	seenAccounts := map[int64]bool{}
	selectableWallets := map[string]bool{}
	addCandidate := func(candidate *Account) {
		if candidate == nil || seenAccounts[candidate.ID] {
			return
		}
		seenAccounts[candidate.ID] = true
		if !walletAccountSupported(candidate) {
			return
		}
		member := state.Members[candidate.ID]
		item := WalletCandidate{Platform: candidate.Platform, ID: candidate.ID, Name: candidate.Name, WalletID: member.WalletID}
		if member.WalletID != "" {
			selectableWallets[member.WalletID] = true
		}
		if member.WalletID == w.ID && w.ID != "" {
			hydrated := memberAccounts[candidate.ID]
			item.NeedsConfirmation = hydrated == nil || member.Identity != AccountWalletIdentity(hydrated)
		}
		if u, e := url.Parse(accountWalletCallURL(candidate)); e == nil {
			item.Site = u.Host
		}
		if candidate.ID == w.RepresentativeID {
			item.Verified = view.Balance.CheckedAt != nil && view.Balance.Status == "ready"
		}
		view.Candidates = append(view.Candidates, item)
		if member.WalletID == w.ID && w.ID != "" || w.ID == "" && candidate.ID == accountID {
			view.Members = append(view.Members, item)
		}
	}
	// The native repository bounds each page to 1000. Search stays local to the
	// displayed candidates; no credential is returned in the management DTO.
	const candidatePageSize, candidatePageLimit = 1000, 10
	truncated := false
	for page := 1; page <= candidatePageLimit; page++ {
		candidates, result, err := m.Accounts.List(ctx, pagination.PaginationParams{Page: page, PageSize: candidatePageSize, SortBy: "id", SortOrder: "asc"})
		if err != nil {
			return view, err
		}
		for i := range candidates {
			addCandidate(&candidates[i])
		}
		if result == nil || page >= result.Pages {
			break
		}
		truncated = page == candidatePageLimit
	}
	if truncated {
		// Keep the open wallet's full live membership. For any other wallet
		// not seen in the scan, the drawer needs one candidate to open it.
		addCandidate(a)
		for _, id := range memberIDs {
			addCandidate(memberAccounts[id])
		}
		var unseenMembers []int64
		for id, member := range state.Members {
			if _, exists := state.Profiles[member.WalletID]; exists && member.WalletID != w.ID && !selectableWallets[member.WalletID] && !seenAccounts[id] {
				unseenMembers = append(unseenMembers, id)
			}
		}
		sort.Slice(unseenMembers, func(i, j int) bool { return unseenMembers[i] < unseenMembers[j] })
		for len(unseenMembers) > 0 {
			n := min(candidatePageSize, len(unseenMembers))
			batch := unseenMembers[:n]
			unseenMembers = unseenMembers[n:]
			hydrated, err := m.accounts(ctx, batch)
			if err != nil {
				return view, err
			}
			for _, id := range batch {
				if !selectableWallets[state.Members[id].WalletID] {
					addCandidate(hydrated[id])
				}
			}
		}
	}
	for _, p := range state.Profiles {
		if selectableWallets[p.ID] {
			view.Wallets = append(view.Wallets, p)
		}
	}
	sort.Slice(view.Wallets, func(i, j int) bool { return view.Wallets[i].Name < view.Wallets[j].Name })
	for _, delivery := range state.Deliveries {
		if delivery.WalletID == w.ID {
			delivery.HTML = ""
			view.Deliveries = append(view.Deliveries, delivery)
		}
	}
	sort.Slice(view.Deliveries, func(i, j int) bool { return view.Deliveries[i].CreatedAt.After(view.Deliveries[j].CreatedAt) })
	if len(view.Deliveries) > 20 {
		view.Deliveries = view.Deliveries[:20]
	}
	return view, nil
}

func normalizeWalletRule(rule WalletAlertRule) (WalletAlertRule, error) {
	rule.Threshold = strings.TrimSpace(rule.Threshold)
	rule.Unit = strings.TrimSpace(rule.Unit)
	if rule.RepeatHours != 0 && rule.RepeatHours != 6 && rule.RepeatHours != 12 && rule.RepeatHours != 24 {
		return rule, ErrWalletSetup
	}
	if rule.Enabled {
		n, ok := exactWalletAmount(json.Number(rule.Threshold))
		if !ok || strings.HasPrefix(n, "-") || len(rule.Unit) == 0 || len(rule.Unit) > 16 {
			return rule, ErrWalletSetup
		}
		rule.Threshold = n
	}
	if len(rule.Recipients) > 10 {
		return rule, ErrWalletSetup
	}
	clean := []string{}
	seen := map[string]bool{}
	for _, raw := range rule.Recipients {
		raw = strings.TrimSpace(raw)
		address, err := mail.ParseAddress(raw)
		if err != nil || address.Address != raw || len(raw) > 254 {
			return rule, ErrWalletSetup
		}
		key := strings.ToLower(raw)
		if !seen[key] {
			seen[key] = true
			clean = append(clean, raw)
		}
	}
	rule.Recipients = clean
	return rule, nil
}

const maxWalletNameRunes = 160

func validWalletProfileName(name string) bool {
	return name != "" && len(name) <= maxWalletNameRunes*utf8.UTFMax && utf8.ValidString(name) && utf8.RuneCountInString(name) <= maxWalletNameRunes
}

// RenameProfile compares the exact current name under the registry lock. It
// does not require a live member, an upstream query or a Portal sync.
func (m *WalletManager) RenameProfile(ctx context.Context, id, name, expectedName string, adminID int64) (string, error) {
	id, name = strings.TrimSpace(id), strings.TrimSpace(name)
	if id == "" || len(id) > 128 || !utf8.ValidString(id) || !validWalletProfileName(name) || len(expectedName) > maxWalletNameRunes*utf8.UTFMax || !utf8.ValidString(expectedName) {
		return "", ErrWalletSetup
	}
	err := m.Repo.ChangeMetadata(ctx, func(state *WalletRegistry) error {
		profile, exists := state.Profiles[id]
		if !exists {
			return ErrWalletProfileNotFound
		}
		if profile.Name != expectedName {
			return ErrWalletRegistryConflict
		}
		if profile.Name != name {
			profile.Name = name
			profile.UpdatedBy = adminID
			profile.UpdatedAt = time.Now().UTC()
			state.Profiles[id] = profile
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return name, nil
}

var ErrWalletCleanupReferenced = infraerrors.Conflict("wallet_cleanup_referenced", "The wallet still has a source, a live channel, or an unverified historical reference")
var ErrWalletCleanupActivity = infraerrors.Conflict("wallet_cleanup_activity", "The wallet has a running query or an unfinished notification")
var ErrWalletCleanupBusy = infraerrors.Conflict("wallet_cleanup_busy", "The wallet or its channels are being updated; retry after rechecking")

type walletProfileCleanupRepository interface {
	CleanupHistoricalProfile(context.Context, WalletProfileCleanupInput) error
}

// CleanupHistoricalProfile uses the repository's atomic registry and account
// checks. A filtered account lookup cannot prove an account is soft-deleted.
func (m *WalletManager) CleanupHistoricalProfile(ctx context.Context, in WalletProfileCleanupInput) error {
	if in.ID == "" || in.ID != strings.TrimSpace(in.ID) || len(in.ID) > 128 || !utf8.ValidString(in.ID) ||
		in.Revision <= 0 || in.ExpectedName == nil || len(*in.ExpectedName) > maxWalletNameRunes*utf8.UTFMax || !utf8.ValidString(*in.ExpectedName) ||
		in.MemberRevisions == nil || len(in.MemberRevisions) > 1000 {
		return ErrWalletSetup
	}
	for id, revision := range in.MemberRevisions {
		if id <= 0 || revision < 0 {
			return ErrWalletSetup
		}
	}
	repo, ok := m.Repo.(walletProfileCleanupRepository)
	if !ok {
		return infraerrors.New(503, "wallet_cleanup_unavailable", "Historical wallet cleanup unavailable")
	}
	return repo.CleanupHistoricalProfile(ctx, in)
}

func (m *WalletManager) Save(ctx context.Context, accountID, adminID int64, in WalletSettingsInput) (ManagedWallet, error) {
	var zero ManagedWallet
	in.Name = strings.TrimSpace(in.Name)
	if !validWalletProfileName(in.Name) || len(in.Members) == 0 || len(in.Members) > 1000 || (in.Provider != "sub" && in.Provider != "new") {
		return zero, ErrWalletSetup
	}
	rule, err := normalizeWalletRule(in.Alert)
	if err != nil {
		return zero, err
	}
	in.Alert = rule
	seen := map[int64]bool{}
	for _, id := range in.Members {
		if id <= 0 || seen[id] {
			return zero, ErrWalletSetup
		}
		seen[id] = true
	}
	if !seen[accountID] {
		return zero, ErrWalletSetup
	}
	accounts, err := m.accounts(ctx, in.Members)
	if err != nil {
		return zero, err
	}
	if len(accounts) != len(in.Members) {
		return zero, ErrWalletSetup
	}
	for _, a := range accounts {
		if !walletAccountSupported(a) {
			return zero, ErrWalletUnsupported
		}
	}
	if in.Provider == "sub" && !seen[in.RepresentativeID] {
		return zero, ErrWalletSetup
	}
	if in.Alert.Enabled && len(in.Alert.Recipients) == 0 && (!in.Alert.UseDefaultRecipients || len(m.DefaultRecipients(ctx)) == 0) {
		return zero, infraerrors.BadRequest("wallet_recipients_required", "Choose a notification recipient")
	}
	var verified AccountWallet
	if in.Provider == "sub" {
		verified = m.Reader.readRaw(ctx, accounts[in.RepresentativeID], false)
	}
	newProfile := in.ID == ""
	if in.Provider == "new" && in.ID != "" && in.ID != "new:"+in.SourceID {
		return zero, ErrWalletSetup
	}
	if in.ID == "" {
		if in.Provider == "new" {
			in.ID = "new:" + in.SourceID
		} else {
			in.ID = "sub:" + uuid.NewString()
		}
	}
	err = m.Repo.Change(ctx, func(state *WalletRegistry) error {
		if !state.PortalImported {
			return ErrWalletBridge
		}
		old, found := state.Profiles[in.ID]
		if found && old.Revision != in.Revision || !found && (in.Revision != 0 || !newProfile) {
			return ErrWalletRegistryConflict
		}
		if found {
			// Clients which do not send an original name may leave the name
			// unchanged, but cannot overwrite a separate metadata rename.
			expected := in.Name
			if in.ExpectedName != nil {
				expected = *in.ExpectedName
			}
			if expected != old.Name {
				return ErrWalletRegistryConflict
			}
		}
		if found && (old.Provider != in.Provider || old.SourceID != in.SourceID) {
			return ErrWalletSetup
		}

		topologyChanged := !found || old.RepresentativeID != in.RepresentativeID
		identityChanged := false
		for id, member := range state.Members {
			if member.WalletID == in.ID && !seen[id] {
				topologyChanged = true
			}
		}
		for id, a := range accounts {
			member := state.Members[id]
			if member.WalletID != "" && member.WalletID != in.ID {
				return ErrWalletMemberLinked
			}
			if member.WalletID != in.ID {
				topologyChanged = true
			}
			if member.WalletID == in.ID && member.Identity != AccountWalletIdentity(a) {
				identityChanged = true
			}
		}
		rebindRequested := identityChanged && in.ConfirmShared
		updateMembership := topologyChanged || rebindRequested
		runway := old.RunwayInbox
		if in.RunwayInbox != nil {
			runway = *in.RunwayInbox
		}
		if identityChanged && !rebindRequested && (in.Alert.Enabled || runway) {
			return ErrWalletRebind
		}
		if updateMembership && len(in.Members) > 1 && !in.ConfirmShared {
			return infraerrors.BadRequest("wallet_shared_confirmation_required", "Confirm that these channels share one wallet")
		}
		needsFresh := !found || updateMembership || (runway && !old.RunwayInbox) || (in.Alert.Enabled &&
			(!old.Alert.Enabled || old.Alert.Threshold != in.Alert.Threshold || old.Alert.Unit != in.Alert.Unit))
		if in.Provider == "new" {
			source, ok := state.Sources[in.SourceID]
			if ok && source.DeletionRevision > 0 {
				return ErrWalletSourceDeleting
			}
			if ok && source.LastBalance != nil {
				status := "ready"
				if source.Status != "ok" && source.Status != "low" {
					status = "error"
				}
				verified = AccountWallet{Status: status, Remaining: source.LastBalance.Remaining, Unit: source.LastBalance.Unit, CheckedAt: &source.LastBalance.CheckedAt}
			}
			if needsFresh && time.Since(state.PortalSeenAt) > 2*time.Minute {
				return ErrWalletBridge
			}
		}
		if needsFresh {
			if verified.Status != "ready" || verified.CheckedAt == nil || verified.Stale || time.Since(*verified.CheckedAt) > 12*time.Minute {
				return ErrWalletNotVerified
			}
			if in.Alert.Enabled && in.Alert.Unit != verified.Unit {
				return infraerrors.BadRequest("wallet_unit_changed", "Alert unit must match the verified wallet")
			}
		}
		if !found && len(state.Profiles) >= 1000 {
			return ErrWalletSetup
		}
		if updateMembership {
			for id, member := range state.Members {
				if member.WalletID == in.ID && !seen[id] {
					state.Members[id] = WalletMember{Revision: member.Revision + 1}
				}
			}
			for id, a := range accounts {
				member := state.Members[id]
				state.Members[id] = WalletMember{WalletID: in.ID, Identity: AccountWalletIdentity(a), Revision: member.Revision + 1}
			}
		}
		zero = ManagedWallet{ID: in.ID, Revision: old.Revision + 1, Name: in.Name, Provider: in.Provider, RepresentativeID: in.RepresentativeID, SourceID: in.SourceID, Alert: in.Alert, UpdatedBy: adminID, UpdatedAt: time.Now().UTC()}
		zero.RunwayInbox = runway
		if runway && old.RunwayInbox && !updateMembership && old.RepresentativeID == in.RepresentativeID {
			zero.Runway = old.Runway
		}
		oldRule, _ := json.Marshal(old.Alert)
		newRule, _ := json.Marshal(in.Alert)
		// Changing only the inbox preference must not cancel or orphan
		// pending, retrying or already claimed mail for the same rule.
		if found && !updateMembership && old.Name == in.Name && old.Provider == in.Provider &&
			old.SourceID == in.SourceID && old.RunwayInbox != runway && string(oldRule) == string(newRule) {
			zero.Alarm = old.Alarm
			for key, delivery := range state.Deliveries {
				if delivery.WalletID == old.ID && delivery.WalletRevision == old.Revision &&
					(delivery.Status == "pending" || delivery.Status == "retry" || delivery.Status == "sending") {
					delivery.WalletRevision = zero.Revision
					state.Deliveries[key] = delivery
				}
			}
			state.Profiles[in.ID] = zero
			return nil
		}
		if found && old.RepresentativeID == in.RepresentativeID && string(oldRule) == string(newRule) {
			zero.Alarm = old.Alarm
		}
		// A configuration revision must wait for a subsequent successful sample;
		// neither cached low amounts nor stale delivery jobs can trigger mail.
		if verified.CheckedAt != nil {
			zero.Alarm.LastSuccess = *verified.CheckedAt
		}
		for id, d := range state.Deliveries {
			if d.WalletID == in.ID && (d.Status == "pending" || d.Status == "retry") {
				d.Status = "cancelled"
				if zero.Alarm.Low {
					zero.Alarm.LastQueued = time.Time{}
				}
				d.UpdatedAt = time.Now().UTC()
				state.Deliveries[id] = d
			}
		}
		state.Profiles[in.ID] = zero
		return nil
	})
	return zero, err
}

func (m *WalletManager) Unlink(ctx context.Context, accountID int64, walletID string, revision int64) error {
	if walletID == "" || revision <= 0 {
		return ErrWalletSetup
	}
	err := m.Repo.Change(ctx, func(state *WalletRegistry) error {
		member := state.Members[accountID]
		wallet := state.Profiles[member.WalletID]
		if member.WalletID != walletID || wallet.Revision != revision {
			return ErrWalletRegistryConflict
		}
		if wallet.Provider == "sub" && wallet.RepresentativeID == accountID && len(walletMembers(*state, walletID)) > 1 {
			return infraerrors.BadRequest("wallet_representative_required", "Choose another query channel first")
		}
		state.Members[accountID] = WalletMember{Revision: member.Revision + 1}
		wallet.Revision++
		wallet.Runway = nil
		if len(walletMembers(*state, walletID)) == 0 {
			wallet.Alert.Enabled = false
			wallet.RunwayInbox = false
		}
		for id, d := range state.Deliveries {
			if d.WalletID == walletID && (d.Status == "pending" || d.Status == "retry") {
				d.Status = "cancelled"
				state.Deliveries[id] = d
				if wallet.Alarm.Low {
					wallet.Alarm.LastQueued = time.Time{}
				}
			}
		}
		wallet.UpdatedAt = time.Now().UTC()
		state.Profiles[walletID] = wallet
		return nil
	})
	return err
}

func (m *WalletManager) SyncPortal(ctx context.Context, in PortalWalletSync) error {
	if len(in.Sources) > 1000 || len(in.Bindings) > 10000 || time.Since(in.GeneratedAt) > 2*time.Minute || time.Until(in.GeneratedAt) > time.Minute {
		return ErrWalletSetup
	}
	ids := []int64{}
	for _, b := range in.Bindings {
		if b.AccountID > 0 && b.SourceID != "" {
			ids = append(ids, b.AccountID)
		}
	}
	accounts, err := m.accounts(ctx, ids)
	if err != nil {
		return err
	}
	if m.Samples != nil && len(in.Sources) > 0 {
		// The incoming bindings are only used for the one-time legacy import.
		// For subsequent samples, load the Main accounts from canonical links.
		// A lookup failure may skip history, but must not block source sync.
		if state, readErr := m.Repo.Read(ctx); readErr == nil && in.GeneratedAt.After(state.PortalSeenAt) {
			updated := map[string]bool{}
			for _, source := range in.Sources {
				if portalBalanceAdvanced(state.Sources[source.ID], source) {
					updated[source.ID] = true
				}
			}
			var memberIDs []int64
			for id, member := range state.Members {
				profile := state.Profiles[member.WalletID]
				if profile.Provider == "new" && updated[profile.SourceID] && accounts[id] == nil {
					memberIDs = append(memberIDs, id)
				}
			}
			if len(memberIDs) > 0 {
				if members, lookupErr := m.accounts(ctx, memberIDs); lookupErr == nil {
					for id, account := range members {
						accounts[id] = account
					}
				}
			}
		}
	}
	var samples []WalletBalanceSample
	err = m.Repo.Change(ctx, func(state *WalletRegistry) error {
		samples = samples[:0]
		if !in.GeneratedAt.After(state.PortalSeenAt) {
			return nil
		}
		sources := map[string]PortalWalletSource{}
		for _, source := range in.Sources {
			if source.ID == "" || len(source.ID) > 80 || source.Revision <= 0 || len(source.Name) > 160 || len(source.Error) > 128 || sources[source.ID].ID != "" {
				return ErrWalletSetup
			}
			if id := source.BalanceConversionID; id != "" {
				if source.LastBalance == nil || len(id) != 2*sha256.Size {
					return ErrWalletSetup
				}
				if _, err := hex.DecodeString(id); err != nil {
					return ErrWalletSetup
				}
				source.BalanceConversionID = strings.ToLower(id)
			}
			if b := source.LastBalance; b != nil {
				if _, ok := exactWalletAmount(json.Number(b.Remaining)); !ok || b.AccountID <= 0 || b.AccountID != source.AccountID || b.Unit == "" || len(b.Unit) > 16 || b.CheckedAt.After(time.Now().Add(time.Minute)) {
					return ErrWalletSetup
				}
			}
			sources[source.ID] = mergePortalWalletSource(state.Sources[source.ID], source)
		}
		previousSources := state.Sources
		state.Sources = sources
		state.PortalSeenAt = in.GeneratedAt
		if !state.PortalImported {
			for _, b := range in.Bindings {
				a, source := accounts[b.AccountID], sources[b.SourceID]
				if a == nil || source.ID == "" || !walletAccountSupported(a) {
					continue
				}
				id := "new:" + source.ID
				if _, ok := state.Profiles[id]; !ok {
					state.Profiles[id] = ManagedWallet{ID: id, Revision: 1, Name: source.Name, Provider: "new", SourceID: source.ID, Alert: WalletAlertRule{Threshold: source.Threshold, Unit: source.ThresholdUnit, UseDefaultRecipients: true, Recipients: []string{}}, UpdatedAt: time.Now().UTC()}
				}
				identity := "rebind_required"
				if hmac.Equal([]byte(b.Marker), []byte(SourcesBalanceMarker(a, m.IdentitySecret))) {
					identity = AccountWalletIdentity(a)
				}
				if state.Members[a.ID].WalletID == "" {
					state.Members[a.ID] = WalletMember{WalletID: id, Identity: identity, Revision: b.Revision}
				}
			}
			state.PortalImported = true
		}
		if m.Samples != nil {
			owners := map[string]int64{}
			for id, account := range accounts {
				member := state.Members[id]
				profile := state.Profiles[member.WalletID]
				if profile.Provider != "new" || !portalBalanceAdvanced(previousSources[profile.SourceID], sources[profile.SourceID]) ||
					!walletAccountSupported(account) || member.Identity != AccountWalletIdentity(account) {
					continue
				}
				if owner := owners[member.WalletID]; owner == 0 || id < owner {
					owners[member.WalletID] = id
				}
			}
			for walletID, id := range owners {
				source := sources[state.Profiles[walletID].SourceID]
				samples = append(samples, WalletBalanceSample{
					AccountID: id, CheckedAt: source.LastBalance.CheckedAt.UTC(),
					Identity: portalWalletSampleIdentity(source, state.Members[id].Identity), Remaining: source.LastBalance.Remaining,
					Unit: source.LastBalance.Unit, BalanceAccountID: source.LastBalance.AccountID,
				})
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	// Display-only history; a storage failure must not turn a successful balance
	// sync into an error the Portal retries.
	for _, sample := range samples {
		_ = m.Samples.Record(ctx, sample)
	}
	return nil
}

func portalBalanceAdvanced(previous, source PortalWalletSource) bool {
	return source.LastBalance != nil && source.BalanceConversionID != "" && source.Revision >= previous.Revision &&
		(previous.LastBalance == nil || source.LastBalance.CheckedAt.After(previous.LastBalance.CheckedAt))
}

// Use the same history only while the source, channel and effective conversion
// are unchanged. Legacy snapshots can still display balances but lack provenance.
func portalWalletSampleIdentity(source PortalWalletSource, memberIdentity string) string {
	if source.BalanceConversionID == "" {
		return ""
	}
	material, _ := json.Marshal([]string{"portal-wallet-sample/v2", source.ID, source.Origin, memberIdentity, source.BalanceConversionID})
	sum := sha256.Sum256(material)
	return hex.EncodeToString(sum[:])
}

func walletRegistryError(err error) bool {
	return errors.Is(err, ErrWalletRebind) || errors.Is(err, ErrWalletRegistryConflict)
}
