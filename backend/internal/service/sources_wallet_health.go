package service

import (
	"math/big"
	"slices"

	"github.com/Wei-Shaw/sub2api/internal/pkg/openai"
)

// A model is proposed only for abnormal channels. The actual route and the
// operator's one-turn consent are checked again at dispatch time.
func healthRetestModel(a *Account) string {
	if a == nil || !a.Schedulable || (a.Status != StatusError && (!a.IsActive() || a.IsSchedulable())) ||
		!a.IsOpenAIApiKey() || a.IsShadow() || a.IsSyntheticUITest() {
		return ""
	}
	if a.IsModelSupported(openai.DefaultTestModel) {
		return openai.DefaultTestModel
	}
	var names []string
	for model := range a.GetModelMapping() {
		if capabilityModelAllowed(model) && a.IsModelSupported(model) && !isOpenAIImageModel(lastOpenAIModelSegment(model)) {
			names = append(names, model)
		}
	}
	slices.Sort(names)
	if len(names) == 0 {
		return ""
	}
	return names[0]
}

// Newest first. A fall of at least half the previous balance and at least
// eight times every preceding interval's pace needs fresh evidence. Never
// fold a large correction into an otherwise flat consumption estimate.
func walletSuddenDrop(s []walletRateObservation) bool {
	if s[1].amount.Sign() <= 0 {
		return false
	}
	drop := new(big.Rat).Sub(s[1].amount, s[0].amount)
	if new(big.Rat).Mul(drop, big.NewRat(2, 1)).Cmp(s[1].amount) < 0 {
		return false
	}
	elapsed := s[0].at.Sub(s[1].at)
	for i := 2; i < len(s); i++ {
		prior := new(big.Rat).Sub(s[i].amount, s[i-1].amount)
		if prior.Sign() < 0 {
			return false
		}
		scaled := new(big.Rat).Mul(prior, big.NewRat(int64(8*elapsed), int64(s[i-1].at.Sub(s[i].at))))
		if drop.Cmp(scaled) < 0 {
			return false
		}
	}
	return true
}
