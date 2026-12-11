package portal

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"
)

type intelligenceKeyFailure struct {
	code    string
	status  string // Native Key state that warrants pausing the plan.
	resetAt time.Time
}

// A failed benchmark can wrap errors from the provider or its upstream. Only
// Main's own Key usage endpoint can confirm why this site's credential failed.
func (s *IntelligenceService) readKeyFailure(ctx context.Context, key string) intelligenceKeyFailure {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.baseURL+"/usage?days=1", nil)
	if err != nil {
		return intelligenceKeyFailure{}
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Cache-Control", "no-cache")
	resp, err := s.keyUsageClient.Do(req)
	if err != nil {
		return intelligenceKeyFailure{}
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusUnauthorized {
		return intelligenceKeyFailure{}
	}
	const maxUsageBody = 1 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxUsageBody+1))
	if err != nil || len(data) > maxUsageBody {
		return intelligenceKeyFailure{}
	}
	var usage struct {
		Code      string     `json:"code"`
		Mode      string     `json:"mode"`
		Status    string     `json:"status"`
		ExpiresAt *time.Time `json:"expires_at"`
		Quota     struct {
			Limit float64  `json:"limit"`
			Used  *float64 `json:"used"`
		} `json:"quota"`
		Periods []struct {
			Window  string    `json:"window"`
			Limit   float64   `json:"limit"`
			Used    *float64  `json:"used"`
			ResetAt time.Time `json:"reset_at"`
		} `json:"rate_limits"`
	}
	if json.Unmarshal(data, &usage) != nil {
		return intelligenceKeyFailure{}
	}
	if resp.StatusCode == http.StatusUnauthorized {
		switch usage.Code {
		case "API_KEY_DISABLED":
			return intelligenceKeyFailure{code: "key_disabled", status: "inactive"}
		case "INVALID_API_KEY":
			return intelligenceKeyFailure{code: "key_unavailable", status: "key_unavailable"}
		}
		return intelligenceKeyFailure{}
	}
	if usage.Mode != "quota_limited" {
		return intelligenceKeyFailure{}
	}
	now := s.now()
	if usage.Status == "expired" || usage.Status == "active" && intelligenceKeyExpired(usage.ExpiresAt, now) {
		return intelligenceKeyFailure{code: "key_expired", status: "expired"}
	}
	if usage.Status == "quota_exhausted" || usage.Status == "active" && usage.Quota.Limit > 0 && usage.Quota.Used != nil && *usage.Quota.Used >= usage.Quota.Limit {
		return intelligenceKeyFailure{code: "key_total_limit", status: "quota_exhausted"}
	}
	if usage.Status != "active" {
		return intelligenceKeyFailure{}
	}
	resetAt := now
	for _, period := range usage.Periods {
		if period.Window != "5h" && period.Window != "1d" && period.Window != "7d" {
			continue
		}
		if period.Limit > 0 && period.Used != nil && *period.Used >= period.Limit && period.ResetAt.After(resetAt) {
			resetAt = period.ResetAt
		}
	}
	if resetAt.After(now) {
		return intelligenceKeyFailure{code: "key_period_limit", resetAt: resetAt}
	}
	return intelligenceKeyFailure{}
}
