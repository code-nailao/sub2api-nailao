// Package sourcesforecast projects the runway of committed balance charges.
// It never changes account balances or initiates an upstream request.
package sourcesforecast

import (
	"math"
	"math/big"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

type Preferences struct {
	Enabled   bool    `json:"enabled"`
	Type      string  `json:"threshold_type"`
	Threshold float64 `json:"threshold"`
}

func (p Preferences) Valid() bool {
	_, fraction, _ := strings.Cut(strconv.FormatFloat(p.Threshold, 'f', -1, 64), ".")
	return len(fraction) <= 8 && !math.IsNaN(p.Threshold) && !math.IsInf(p.Threshold, 0) && p.Threshold >= 0 &&
		((p.Type == "fixed" && p.Threshold < 1e12) || (p.Type == "percentage" && p.Threshold > 0 && p.Threshold <= 100))
}

type Forecast struct {
	Preferences
	Balance   float64   `json:"balance"`
	Total     float64   `json:"total_recharged"`
	Effective *float64  `json:"effective_threshold"`
	Status    string    `json:"status"`
	Short     float64   `json:"rate_10m"`
	Long      float64   `json:"rate_60m"`
	Minutes   *float64  `json:"minutes"`
	Tier      int       `json:"tier"`
	Coverage  int       `json:"coverage_minutes"`
	AsOf      time.Time `json:"as_of"`
	low       bool
}

// Reserved inbox code below the most urgent forecast tier.
const exhausted = 1

// Compare before converting to display precision, including fractional
// percentages and exact wallet rates whose denominators do not divide 10.
func RunwayTier(amount, perHour *big.Rat) int {
	if amount == nil || perHour == nil || amount.Sign() < 0 || perHour.Sign() <= 0 {
		return 0
	}
	minutes := new(big.Rat).Mul(amount, big.NewRat(60, 1))
	for _, tier := range [...]int64{5, 10, 20, 30, 60} {
		if minutes.Cmp(new(big.Rat).Mul(perHour, big.NewRat(tier, 1))) <= 0 {
			return int(tier)
		}
	}
	return 0
}

type reading struct {
	balance, frozen, total, threshold, net decimal.Decimal
	observedTotal                          decimal.Decimal
	debitAt                                time.Time
	order                                  debitOrder
	cacheDown                              bool
}

func (f *Forecast) project(r reading, amounts [60]int64, available bool) {
	settled := r.balance.Add(r.frozen)
	f.Balance = r.balance.InexactFloat64()
	f.Total = r.total.InexactFloat64()
	f.Threshold = r.threshold.InexactFloat64()
	threshold := r.threshold
	if f.Type == "percentage" {
		threshold = r.total.Mul(threshold).Shift(-2)
	}
	if threshold.IsPositive() {
		v := threshold.InexactFloat64()
		f.Effective = &v
		f.low = settled.LessThanOrEqual(threshold)
	}
	if !settled.IsPositive() {
		f.Status = "exhausted"
		f.low = true
		return
	}
	// Holds can change spendable funds without settling any cost.
	if r.frozen.IsPositive() {
		f.Status = "reserved"
		return
	}
	if !available {
		f.Status = "unavailable"
		return
	}
	if f.Coverage < 60 {
		f.Status = "incomplete"
		return
	}
	active := 0
	var short, long decimal.Decimal
	for i, v := range amounts {
		if v <= 0 {
			continue
		}
		active++
		value := decimal.New(v, -8)
		long = long.Add(value)
		if i < 10 {
			short = short.Add(value)
		}
	}
	f.Short = short.Shift(-1).InexactFloat64()
	f.Long = long.Div(decimal.NewFromInt(60)).InexactFloat64()
	switch {
	case active == 0 || short.IsZero():
		f.Status = "idle"
	case active < 3:
		f.Status = "insufficient"
	default:
		// Both windows expressed per hour. Only the final display uses float64.
		hourly := decimal.Min(short.Mul(decimal.NewFromInt(6)), long.Mul(decimal.NewFromInt(2))).Add(long).Mul(decimal.New(5, -1))
		f.Tier = RunwayTier(r.balance.Rat(), hourly.Rat())
		m, _ := new(big.Rat).Quo(r.balance.Mul(decimal.NewFromInt(60)).Rat(), hourly.Rat()).Float64()
		f.Minutes = &m
		f.Status = "ready"
	}
}

type alarm struct {
	Tier     int
	Low, ETA time.Time
}

// A strictly more urgent tier is never subject to the amount cooldown.
// The same or a less urgent tier remains disarmed until a confirmed refill.
func (a *alarm) evaluate(f Forecast) (int, bool) {
	if f.Status == "exhausted" {
		if a.Tier == exhausted {
			return 0, false
		}
		a.Tier, a.ETA = exhausted, f.AsOf
		return exhausted, true
	}
	low := f.low && f.AsOf.Sub(a.Low) >= 30*time.Minute
	eta := f.Tier > 0 && (a.Tier == 0 || f.Tier < a.Tier)
	if low {
		a.Low = f.AsOf
	}
	if eta {
		a.Tier = f.Tier
		a.ETA = f.AsOf
		return f.Tier, true
	}
	return 0, low
}
