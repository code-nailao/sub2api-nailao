package service

import (
	"bytes"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"
)

const walletDailyTimezone = "Asia/Shanghai"

// Recent civil days use UTC+8 even on minimal images without a zoneinfo database.
var walletDailyLocation = time.FixedZone(walletDailyTimezone, 8*60*60)

// WalletDailyUsage describes one upstream key, never the entire wallet.
// Usable is derived at read time, after checking current wallet membership.
type WalletDailyUsage struct {
	Scope             string           `json:"scope"`
	Usable            bool             `json:"usable"`
	Unit              string           `json:"unit"`
	Timezone          string           `json:"timezone"`
	TimezoneConfirmed bool             `json:"timezone_confirmed"`
	Days              []WalletUsageDay `json:"days"`
}

type WalletUsageDay struct {
	Date       string `json:"date"`
	ActualCost string `json:"actual_cost"`
}

// A different endpoint, alternate authentication mode or protocol-specific
// route may observe a different billing identity even with the same key text.
func walletBusinessKey(a *Account) string {
	key, ok := a.Credentials["api_key"].(string)
	if !ok || !validWalletQueryKey(key) || accountWalletKeyCiphertext(a) != "" ||
		accountWalletCustomURL(a) != "" || len(a.GetHeaderOverrides()) != 0 || a.IsAdaptiveAPIProtocol() {
		return ""
	}
	for _, field := range []string{openAIAuthModeCredentialKey, openAIAuthModeLegacyCredentialKey} {
		if mode := a.GetCredential(field); mode != "" && mode != "apikey" {
			return ""
		}
	}
	return key
}

func walletDailyScope(a *Account, req *http.Request) string {
	if accountWalletKeyCiphertext(a) != "" {
		return "query_key"
	}
	if key := walletBusinessKey(a); key != "" && req.Header.Get("Authorization") == "Bearer "+key {
		return "business_key"
	}
	return "unverified"
}

// Decode independently of the balance contract. An absent or malformed optional
// series cannot turn a successful balance query into a failure.
func parseWalletDailyUsage(raw []byte, started time.Time, scope string) *WalletDailyUsage {
	var envelope struct {
		Timezone string          `json:"daily_usage_timezone"`
		Days     json.RawMessage `json:"daily_usage"`
	}
	if json.Unmarshal(raw, &envelope) != nil || len(envelope.Days) == 0 ||
		(envelope.Timezone != "" && envelope.Timezone != walletDailyTimezone) {
		return nil
	}
	// Enforce the requested limit before allocating an upstream-sized slice.
	decoder := json.NewDecoder(bytes.NewReader(envelope.Days))
	if token, err := decoder.Token(); err != nil || token != json.Delim('[') {
		return nil
	}
	// The native response has no daily timezone. A requested range alone
	// cannot certify which timezone the upstream used for its daily buckets.
	usage := &WalletDailyUsage{Scope: scope, Unit: "USD", Timezone: walletDailyTimezone, TimezoneConfirmed: true}
	local := started.In(walletDailyLocation)
	today := local.Format(time.DateOnly)
	first := local.AddDate(0, 0, -8).Format(time.DateOnly)
	seen := make(map[string]bool)
	for decoder.More() {
		var day struct {
			Date       string      `json:"date"`
			ActualCost json.Number `json:"actual_cost"`
			Unit       string      `json:"unit"`
			Timezone   string      `json:"timezone"`
		}
		if len(seen) >= 9 || decoder.Decode(&day) != nil {
			return nil
		}
		if _, err := time.Parse(time.DateOnly, day.Date); err != nil || seen[day.Date] ||
			(day.Unit != "" && day.Unit != usage.Unit) || (day.Timezone != "" && day.Timezone != usage.Timezone) {
			return nil
		}
		seen[day.Date] = true
		// Cut off at request start so a response crossing midnight cannot
		// upgrade the previous day's partial bucket into a closed day.
		if day.Date < first || day.Date >= today {
			continue
		}
		cost, ok := exactWalletAmount(day.ActualCost)
		if !ok || strings.HasPrefix(cost, "-") {
			return nil
		}
		if day.Timezone == "" && envelope.Timezone == "" {
			usage.TimezoneConfirmed = false
		}
		usage.Days = append(usage.Days, WalletUsageDay{Date: day.Date, ActualCost: cost})
	}
	if len(usage.Days) == 0 {
		return nil
	}
	slices.SortFunc(usage.Days, func(a, b WalletUsageDay) int { return strings.Compare(a.Date, b.Date) })
	return usage
}

// Count registered members as well as displayed ones. A hidden member or a
// reused business key must not turn a representative's usage into a total.
type walletDailyCoverage struct {
	members map[string]int
	keys    map[string]int
}

func dailyCoverage(accounts []Account, registry WalletRegistry) *walletDailyCoverage {
	counts := &walletDailyCoverage{members: make(map[string]int), keys: make(map[string]int)}
	for _, m := range registry.Members {
		counts.members[m.WalletID]++
	}
	for i := range accounts {
		if key := accounts[i].GetCredential("api_key"); key != "" {
			counts.keys[key]++
		}
	}
	return counts
}

func (c *walletDailyCoverage) project(row *WalletOverviewRow, members []*Account, in walletOverviewInput, snapshots map[int64]AccountWalletSnapshot) *WalletDailyUsage {
	b := row.Balance
	if _, ok := walletFreshAmount(b, in.Now); !ok || b.Source != "automatic" || b.Unit != "USD" || row.Kind == "candidate" {
		return nil
	}
	// sampleAccountID is set only after the balance reader verifies the
	// snapshot identity and (for managed wallets) all live bindings.
	snap := snapshots[b.sampleAccountID]
	stored := snap.Value.DailyUsage
	if stored == nil || stored.Unit != b.Unit || stored.Timezone != walletDailyTimezone ||
		len(stored.Days) == 0 || len(stored.Days) > 8 {
		return nil
	}
	// Treat damaged optional snapshot data as missing, never as free-form text.
	local := b.CheckedAt.In(walletDailyLocation)
	today := local.Format(time.DateOnly)
	first := local.AddDate(0, 0, -8).Format(time.DateOnly)
	previous := ""
	for _, day := range stored.Days {
		if _, err := time.Parse(time.DateOnly, day.Date); err != nil || day.Date <= previous || day.Date < first || day.Date >= today {
			return nil
		}
		if cost, ok := boundedWalletDecimal(day.ActualCost); !ok || cost.Sign() < 0 {
			return nil
		}
		previous = day.Date
	}
	usage := *stored
	usage.Usable = false
	a := members[0]
	key := walletBusinessKey(a)
	switch {
	case row.Kind == "wallet" && (len(members) != 1 || c.members[row.WalletID] != 1):
		usage.Scope = "shared"
	case accountWalletKeyCiphertext(a) != "":
		usage.Scope = "query_key"
	case usage.Scope != "business_key" || key == "" || c.keys[key] != 1 ||
		in.Registry.Members[a.ID].WalletID != row.WalletID:
		usage.Scope = "unverified"
	default:
		usage.Usable = usage.TimezoneConfirmed
	}
	return &usage
}
