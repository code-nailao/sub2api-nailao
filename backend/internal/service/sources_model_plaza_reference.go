package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// This setting is used only by the model-plaza presentation layer. It must not
// be read by the billing resolver or merged into the billing price catalog.
const SettingKeyModelPlazaReferencePrices = "model_plaza_reference_prices"

const ModelPlazaReferenceMaxBytes = 1 << 20

type ModelPlazaReferencePrices struct {
	Entries  []ModelPlazaReferenceEntry `json:"entries"`
	Revision string                     `json:"revision,omitempty"`
}

type modelPlazaReferenceCAS interface {
	CompareAndSwapModelPlazaReferencePrices(context.Context, *string, string) (bool, error)
}

func modelPlazaReferenceRevision(raw *string) string {
	if raw == nil {
		return fmt.Sprintf("%x", sha256.Sum256([]byte("missing")))
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte("present\x00"+*raw)))
}

// Reference amounts use the declared currency per token, not per million.
type ModelPlazaReferenceAmounts struct {
	InputPrice         *float64 `json:"input_price"`
	OutputPrice        *float64 `json:"output_price"`
	CacheWritePrice    *float64 `json:"cache_write_price"`
	CacheWrite1hPrice  *float64 `json:"cache_write_1h_price"`
	CacheWrite12hPrice *float64 `json:"cache_write_12h_price"`
	CacheReadPrice     *float64 `json:"cache_read_price"`
	ImageInputPrice    *float64 `json:"image_input_price"`
	ImageOutputPrice   *float64 `json:"image_output_price"`
}

type ModelPlazaReferenceInterval struct {
	MinTokens int    `json:"min_tokens"`
	MaxTokens *int   `json:"max_tokens"`
	TierLabel string `json:"tier_label,omitempty"`
	ModelPlazaReferenceAmounts
}

type ModelPlazaReferenceEntry struct {
	Platform   string `json:"platform"`
	Model      string `json:"model"`
	Currency   string `json:"currency"`
	SourceURL  string `json:"source_url,omitempty"`
	Basis      string `json:"basis,omitempty"`
	VerifiedAt string `json:"verified_at,omitempty"`
	ModelPlazaReferenceAmounts
	Intervals []ModelPlazaReferenceInterval `json:"intervals"`
}

var referencePlatformID = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,49}$`)
var referenceModelID = regexp.MustCompile(`^[a-z0-9][a-z0-9._:/-]{0,255}$`)

func referenceConfigError(message string) error {
	return infraerrors.BadRequest("INVALID_MODEL_PLAZA_REFERENCE_PRICES", message)
}

func validateReferenceAmounts(p ModelPlazaReferenceAmounts) (bool, error) {
	anyPrice := false
	for _, value := range []*float64{p.InputPrice, p.OutputPrice, p.CacheWritePrice,
		p.CacheWrite1hPrice, p.CacheWrite12hPrice, p.CacheReadPrice, p.ImageInputPrice, p.ImageOutputPrice} {
		if value == nil {
			continue
		}
		anyPrice = true
		if math.IsNaN(*value) || math.IsInf(*value, 0) || *value < 0 || math.IsInf(*value*1_000_000, 0) {
			return false, referenceConfigError("reference prices must be finite nonnegative numbers")
		}
	}
	return anyPrice, nil
}

// NormalizeModelPlazaReferencePrices validates a complete replacement. It does
// not mutate the caller's object; zero and null price fields stay distinct.
func NormalizeModelPlazaReferencePrices(in *ModelPlazaReferencePrices) (*ModelPlazaReferencePrices, error) {
	if in == nil || in.Entries == nil {
		return nil, referenceConfigError("entries is required; use an empty array to clear references")
	}
	if len(in.Entries) > 1000 {
		return nil, referenceConfigError("at most 1000 reference entries are allowed")
	}
	out := &ModelPlazaReferencePrices{Entries: make([]ModelPlazaReferenceEntry, len(in.Entries))}
	seen := make(map[string]bool, len(in.Entries))
	for i, entry := range in.Entries {
		entry.Platform = strings.ToLower(strings.TrimSpace(entry.Platform))
		entry.Model = strings.ToLower(strings.TrimSpace(entry.Model))
		entry.Currency = strings.ToUpper(strings.TrimSpace(entry.Currency))
		entry.SourceURL = strings.TrimSpace(entry.SourceURL)
		entry.Basis = strings.TrimSpace(entry.Basis)
		entry.VerifiedAt = strings.TrimSpace(entry.VerifiedAt)
		if !referencePlatformID.MatchString(entry.Platform) || !referenceModelID.MatchString(entry.Model) {
			return nil, referenceConfigError(fmt.Sprintf("entry %d requires an exact platform and model ID without wildcards", i+1))
		}
		key := entry.Platform + "\x00" + entry.Model
		if seen[key] {
			return nil, referenceConfigError(fmt.Sprintf("entry %d duplicates a platform and model", i+1))
		}
		seen[key] = true
		if entry.Currency != "CNY" && entry.Currency != "USD" {
			return nil, referenceConfigError("reference currency must be CNY or USD")
		}
		if len(entry.SourceURL) > 2048 || len(entry.Basis) > 2000 || len(entry.VerifiedAt) > 40 {
			return nil, referenceConfigError("reference metadata exceeds its length limit")
		}
		if entry.SourceURL != "" {
			u, err := url.Parse(entry.SourceURL)
			if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
				return nil, referenceConfigError("source_url must be a public HTTPS URL without credentials, query or fragment")
			}
		}
		if entry.VerifiedAt != "" {
			if _, err := time.Parse(time.DateOnly, entry.VerifiedAt); err != nil {
				if _, err := time.Parse(time.RFC3339, entry.VerifiedAt); err != nil {
					return nil, referenceConfigError("verified_at must be an ISO date or RFC3339 timestamp")
				}
			}
		}
		anyPrice, err := validateReferenceAmounts(entry.ModelPlazaReferenceAmounts)
		if err != nil {
			return nil, err
		}
		if len(entry.Intervals) > 32 {
			return nil, referenceConfigError("at most 32 reference intervals are allowed")
		}
		entry.Intervals = append([]ModelPlazaReferenceInterval{}, entry.Intervals...)
		for j, interval := range entry.Intervals {
			if interval.MinTokens < 0 || (interval.MaxTokens != nil && *interval.MaxTokens <= interval.MinTokens) || len(interval.TierLabel) > 128 {
				return nil, referenceConfigError("invalid reference interval bounds or label")
			}
			if j == 0 && interval.MinTokens != 0 {
				return nil, referenceConfigError("reference intervals must begin at zero")
			}
			if j > 0 {
				prev := entry.Intervals[j-1]
				if prev.MaxTokens == nil || *prev.MaxTokens != interval.MinTokens {
					return nil, referenceConfigError("reference intervals must be ordered and contiguous")
				}
			}
			hasPrice, err := validateReferenceAmounts(interval.ModelPlazaReferenceAmounts)
			if err != nil {
				return nil, err
			}
			anyPrice = anyPrice || hasPrice
		}
		if !anyPrice {
			return nil, referenceConfigError("each reference entry must include at least one price")
		}
		out.Entries[i] = entry
	}
	return out, nil
}

// GetModelPlazaReferencePrices deliberately does not fall back after a storage
// or parse error: silently serving a different currency would be misleading.
func (s *SettingService) GetModelPlazaReferencePrices(ctx context.Context) (*ModelPlazaReferencePrices, error) {
	if s == nil || s.settingRepo == nil {
		return nil, fmt.Errorf("model plaza reference settings unavailable")
	}
	values, err := s.settingRepo.GetMultiple(ctx, []string{SettingKeyModelPlazaReferencePrices})
	if err != nil {
		return nil, fmt.Errorf("read model plaza reference prices: %w", err)
	}
	stored, exists := values[SettingKeyModelPlazaReferencePrices]
	var original *string
	if exists {
		original = &stored
	}
	revision := modelPlazaReferenceRevision(original)
	raw := strings.TrimSpace(stored)
	if raw == "" {
		return &ModelPlazaReferencePrices{Entries: []ModelPlazaReferenceEntry{}, Revision: revision}, nil
	}
	if len(raw) > ModelPlazaReferenceMaxBytes {
		return nil, fmt.Errorf("stored model plaza reference prices exceed size limit")
	}
	var settings ModelPlazaReferencePrices
	if err := json.Unmarshal([]byte(raw), &settings); err != nil {
		return nil, fmt.Errorf("invalid stored model plaza reference prices")
	}
	normalized, err := NormalizeModelPlazaReferencePrices(&settings)
	if err != nil {
		return nil, fmt.Errorf("invalid stored model plaza reference prices")
	}
	normalized.Revision = revision
	return normalized, nil
}

// SetModelPlazaReferencePrices writes one validated document atomically. It
// leaves every unrelated setting and the billing catalog untouched.
func (s *SettingService) SetModelPlazaReferencePrices(ctx context.Context, settings *ModelPlazaReferencePrices) (*ModelPlazaReferencePrices, error) {
	normalized, err := NormalizeModelPlazaReferencePrices(settings)
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(normalized)
	if err != nil {
		return nil, fmt.Errorf("encode model plaza reference prices: %w", err)
	}
	if len(data) > ModelPlazaReferenceMaxBytes {
		return nil, referenceConfigError("reference prices exceed size limit")
	}
	if settings.Revision == "" {
		return nil, referenceConfigError("revision is required; reload the reference prices before saving")
	}
	values, err := s.settingRepo.GetMultiple(ctx, []string{SettingKeyModelPlazaReferencePrices})
	if err != nil {
		return nil, fmt.Errorf("read model plaza reference prices before saving: %w", err)
	}
	var original *string
	if raw, exists := values[SettingKeyModelPlazaReferencePrices]; exists {
		original = &raw
	}
	if settings.Revision != modelPlazaReferenceRevision(original) {
		return nil, infraerrors.Conflict("MODEL_PLAZA_REFERENCE_CONFLICT", "reference prices changed; reload before saving")
	}
	cas, ok := s.settingRepo.(modelPlazaReferenceCAS)
	if !ok {
		return nil, fmt.Errorf("model plaza reference atomic updates unavailable")
	}
	saved, err := cas.CompareAndSwapModelPlazaReferencePrices(ctx, original, string(data))
	if err != nil {
		return nil, fmt.Errorf("save model plaza reference prices: %w", err)
	}
	if !saved {
		return nil, infraerrors.Conflict("MODEL_PLAZA_REFERENCE_CONFLICT", "reference prices changed; reload before saving")
	}
	encoded := string(data)
	normalized.Revision = modelPlazaReferenceRevision(&encoded)
	return normalized, nil
}
