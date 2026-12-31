package service

import (
	"bytes"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// UsageEvidence is an allowlist of facts available at local pricing time.
// Never serialize the full log, account, headers or billing command here.
type UsageEvidence struct {
	ManagedSearch *ManagedSearchEvidence `json:"managed_search,omitempty"`
	StreamUsage   *StreamUsageEvidence   `json:"stream_usage,omitempty"`

	Version           int       `json:"version"`
	Kind              string    `json:"kind"`
	AccountID         int64     `json:"account_id"`
	GroupID           *int64    `json:"group_id,omitempty"`
	ChannelID         *int64    `json:"channel_id,omitempty"`
	ParentAccountID   *int64    `json:"parent_account_id,omitempty"`
	UpstreamRequestID string    `json:"upstream_request_id,omitempty"`
	SentModel         string    `json:"sent_model,omitempty"`
	ResponseModel     string    `json:"response_model,omitempty"`
	BillingMode       string    `json:"billing_mode,omitempty"`
	BillingTier       string    `json:"billing_tier,omitempty"`
	ServiceTier       string    `json:"service_tier,omitempty"`
	ObservedTier      string    `json:"observed_tier,omitempty"`
	FixedTier         string    `json:"fixed_tier,omitempty"`
	PricingAt         time.Time `json:"pricing_at,omitzero"`
	PricingSource     string    `json:"pricing_source,omitempty"`
	UsageCreatedAt    time.Time `json:"usage_created_at,omitzero"`

	// Local amounts only. A configured account rate is not a supplier receipt.
	TotalCost             float64  `json:"total_cost"`
	ActualCost            float64  `json:"actual_cost"`
	InputCost             float64  `json:"input_cost,omitempty"`
	OutputCost            float64  `json:"output_cost,omitempty"`
	CacheReadCost         float64  `json:"cache_read_cost,omitempty"`
	CacheWriteCost        float64  `json:"cache_creation_cost,omitempty"`
	ImageInputCost        float64  `json:"image_input_cost,omitempty"`
	ImageOutputCost       float64  `json:"image_output_cost,omitempty"`
	AccountRateSource     string   `json:"account_rate_source,omitempty"`
	ProbeRateAtPricing    *float64 `json:"probe_rate_at_pricing,omitempty"`
	RateMultiplier        *float64 `json:"rate_multiplier,omitempty"`
	AccountRateMultiplier *float64 `json:"account_rate_multiplier,omitempty"`
	AccountStatsCost      *float64 `json:"account_stats_cost,omitempty"`
	FixedUpstreamCost     *float64 `json:"fixed_upstream_cost,omitempty"`
	LongContext           bool     `json:"long_context,omitempty"`
	FreeFast              bool     `json:"free_fast,omitempty"`
	InputTokens           int      `json:"input_tokens"`
	OutputTokens          int      `json:"output_tokens"`
	CacheReadTokens       int      `json:"cache_read_tokens"`
	CacheWriteTokens      int      `json:"cache_creation_tokens"`
	CacheWrite5m          int      `json:"cache_creation_5m_tokens,omitempty"`
	CacheWrite1h          int      `json:"cache_creation_1h_tokens,omitempty"`
	CacheWrite30m         int      `json:"cache_creation_30m_tokens,omitempty"`
	CacheWrite12h         int      `json:"cache_creation_12h_tokens,omitempty"`
	ImageInputTokens      int      `json:"image_input_tokens,omitempty"`
	ImageCacheTokens      int      `json:"image_cache_read_tokens,omitempty"`
	ImageOutputTokens     int      `json:"image_output_tokens,omitempty"`
	ImageCount            int      `json:"image_count,omitempty"`
	ImageSize             string   `json:"image_size,omitempty"`
	VideoCount            int      `json:"video_count,omitempty"`
	VideoSeconds          *int     `json:"video_duration_seconds,omitempty"`
	VideoResolution       string   `json:"video_resolution,omitempty"`
}

var usageEvidenceLabel = regexp.MustCompile(`^[a-zA-Z0-9._:-][a-zA-Z0-9._:/+-]{0,127}$`)
var usageEvidenceID = regexp.MustCompile(`^[a-zA-Z0-9._:-]{1,128}$`)

func evidenceValue[T any](v *T) *T {
	if v == nil {
		return nil
	}
	copy := *v
	return &copy
}

func evidenceLabel(v string) string {
	if !usageEvidenceLabel.MatchString(v) || strings.Contains(v, "://") || strings.HasPrefix(strings.ToLower(v), "sk-") {
		return ""
	}
	return v
}

func evidenceID(v string) string {
	if !usageEvidenceID.MatchString(v) || (strings.HasPrefix(v, "eyJ") && strings.Count(v, ".") >= 2) {
		return ""
	}
	return evidenceLabel(v)
}

// Respect the existing opt-in. Never forward an arbitrary configured header,
// a connection-level identifier or a truncated/multi-valued request ID.
func evidenceRequestID(a *Account, h http.Header) string {
	name := strings.ToLower(UpstreamRequestIDHeaderName(a))
	switch name {
	case "x-request-id", "request-id", "x-requestid", "x-oneapi-request-id", "x-trace-id", "cf-ray":
	default:
		return ""
	}
	// Forwarders can construct Header maps directly. Inspect every spelling
	// so a canonical entry cannot hide a second noncanonical value.
	id := ""
	for key, values := range h {
		if !strings.EqualFold(name, key) {
			continue
		}
		if id != "" || len(values) != 1 {
			return ""
		}
		id = evidenceID(values[0])
		if id == "" {
			return ""
		}
	}
	if id == "" {
		return ""
	}
	// A credential echoed by an upstream can also be a valid-looking ID.
	for _, key := range []string{"api_key", "access_token", "refresh_token", "id_token", "client_secret"} {
		if credential := strings.TrimSpace(a.GetCredential(key)); credential != "" && strings.Contains(id, credential) {
			return ""
		}
	}
	return id
}

func usageEvidenceFromLog(log *UsageLog, kind string) *UsageEvidence {
	e := &UsageEvidence{
		Version: 1, Kind: kind, AccountID: log.AccountID, GroupID: evidenceValue(log.GroupID), ChannelID: evidenceValue(log.ChannelID),
		SentModel:     evidenceLabel(upstreamSentModel(log.Model, optionalStringValue(log.UpstreamModel))),
		ResponseModel: evidenceLabel(optionalStringValue(log.UpstreamResponseModel)),
		BillingMode:   evidenceLabel(optionalStringValue(log.BillingMode)), BillingTier: evidenceLabel(optionalStringValue(log.BillingTier)),
		ServiceTier: evidenceLabel(optionalStringValue(log.ServiceTier)), UsageCreatedAt: log.CreatedAt.UTC(),
		RateMultiplier: evidenceValue(&log.RateMultiplier), AccountRateMultiplier: evidenceValue(log.AccountRateMultiplier),
		InputCost: log.InputCost, OutputCost: log.OutputCost,
		CacheReadCost: log.CacheReadCost, CacheWriteCost: log.CacheCreationCost,
		ImageInputCost: log.ImageInputCost, ImageOutputCost: log.ImageOutputCost,
		AccountStatsCost: evidenceValue(log.AccountStatsCost), TotalCost: log.TotalCost, ActualCost: log.ActualCost,
		LongContext: log.LongContextBillingApplied,
		InputTokens: log.InputTokens, OutputTokens: log.OutputTokens,
		CacheReadTokens: log.CacheReadTokens, CacheWriteTokens: log.CacheCreationTokens,
		CacheWrite5m: log.CacheCreation5mTokens, CacheWrite1h: log.CacheCreation1hTokens,
		CacheWrite30m: log.CacheCreation30mTokens, CacheWrite12h: log.CacheCreation12hTokens,
		ImageInputTokens: log.ImageInputTokens, ImageOutputTokens: log.ImageOutputTokens,
		ImageCacheTokens: log.ImageSizeBreakdown["image_cache_read_tokens"],
		ImageCount:       log.ImageCount, ImageSize: evidenceLabel(optionalStringValue(log.ImageSize)),
		VideoCount: log.VideoCount, VideoSeconds: evidenceValue(log.VideoDurationSeconds), VideoResolution: evidenceLabel(optionalStringValue(log.VideoResolution)),
	}
	if s := log.BillingSnapshot; s != nil {
		e.FreeFast = s.FreeFastApplied
		e.ObservedTier, e.FixedTier = evidenceLabel(s.ObservedTier), evidenceLabel(s.FixedUpstreamTier)
	}
	return e
}

func gatewayUsageEvidence(log *UsageLog, a *Account, h http.Header, tokens UsageTokens, tier ServiceTierBillingResolution, at time.Time, fallback, aggregate bool) *UsageEvidence {
	e := usageEvidenceFromLog(log, "usage")
	e.ParentAccountID = evidenceValue(a.ParentAccountID)
	if e.AccountRateMultiplier != nil {
		e.AccountRateSource = "account"
		if a.RateMultiplier == nil || *a.RateMultiplier < 0 {
			e.AccountRateSource = "default"
		}
	}
	// Reuse the scheduler's fresh, time-scoped signal only. No probe I/O.
	if !aggregate && e.BillingMode == string(BillingModeToken) && upstreamBillingProbeEnabled(a) {
		if rate, ok := openAIFreshUpstreamBillingRate(a, at); ok {
			e.ProbeRateAtPricing = &rate
		}
	}
	e.PricingAt, e.PricingSource = at.UTC(), "request"
	if fallback {
		e.PricingSource = "record"
	}
	if aggregate {
		e.Kind = "aggregate"
	} else if !log.OpenAIWSMode {
		e.UpstreamRequestID = evidenceRequestID(a, h)
	}
	e.ObservedTier, e.FixedTier = evidenceLabel(tier.Observed), evidenceLabel(tier.FixedUpstreamTier)
	// Preserve normalized upstream buckets before local cache overrides.
	e.InputTokens, e.OutputTokens = tokens.InputTokens, tokens.OutputTokens
	e.CacheReadTokens, e.CacheWriteTokens = tokens.CacheReadTokens, tokens.CacheCreationTokens
	e.CacheWrite5m, e.CacheWrite1h = tokens.CacheCreation5mTokens, tokens.CacheCreation1hTokens
	e.CacheWrite30m, e.CacheWrite12h = tokens.CacheCreation30mTokens, tokens.CacheCreation12hTokens
	e.ImageInputTokens, e.ImageOutputTokens, e.ImageCacheTokens = tokens.ImageInputTokens, tokens.ImageOutputTokens, tokens.ImageCacheReadTokens
	return e
}

func (r *UpstreamRejectionReservation) UsageEvidence(observed UpstreamRejectionBillingEvidence) *UsageEvidence {
	return &UsageEvidence{
		Version: 1, Kind: "rejection", AccountID: r.AccountID, GroupID: evidenceValue(&r.GroupID),
		BillingMode: string(BillingModePerRequest), TotalCost: r.Price, ActualCost: r.Price,
		FixedUpstreamCost: evidenceValue(&r.UpstreamCost), PricingAt: r.CreatedAt.UTC(), PricingSource: "reservation",
		UpstreamRequestID: evidenceID(observed.XRequestID),
		SentModel:         evidenceLabel(upstreamSentModel(r.Model, observed.UpstreamModel)), ResponseModel: evidenceLabel(observed.UpstreamResponseModel),
		InputTokens: observed.InputTokens, OutputTokens: observed.OutputTokens,
		CacheReadTokens: observed.CacheReadTokens, CacheWriteTokens: observed.CacheWriteTokens,
	}
}

// Journal recovery has only the original, locally billed usage buckets.
// Keep checksummed receipts and serialized commands byte-compatible.
func (cmd *UsageBillingCommand) RestoreUsageEvidence(log *UsageLog) {
	if log != nil {
		cmd.Evidence = usageEvidenceFromLog(log, "journal")
	}
}

// Invalid optional evidence must never turn an otherwise valid bill into an error.
func (e *UsageEvidence) JSON() string {
	if e == nil {
		return ""
	}
	if e.ManagedSearch == nil && e.StreamUsage == nil {
		return e.boundedJSON()
	}
	// Validate optional facts independently. Under size pressure keep the
	// original basis first, followed by stream observations and search counts.
	base := *e
	if base.Kind != "usage" || (base.StreamUsage != nil && !base.StreamUsage.safeLabels()) {
		base.StreamUsage = nil
	}
	if base.ManagedSearch != nil {
		if base.Kind == "usage" && base.ManagedSearch.valid() {
			if raw := base.boundedJSON(); raw != "" {
				return raw
			}
		}
		base.ManagedSearch = nil
	}
	if base.StreamUsage != nil {
		if raw := base.boundedJSON(); raw != "" {
			return raw
		}
		base.StreamUsage = nil
	}
	return base.boundedJSON()
}

func (e *UsageEvidence) boundedJSON() string {
	raw, err := json.Marshal(e)
	if err != nil || len(raw) > 4096 || bytes.Contains(raw, []byte(`\u0000`)) {
		return ""
	}
	return string(raw)
}
