package hub

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
)

const (
	allModelsPath           = "/models?output_modalities=all"
	imageModelsPath         = "/images/models"
	videoModelsPath         = "/videos/models"
	speechModelsPath        = "/audio/speech/models"
	transcriptionModelsPath = "/audio/transcriptions/models"
)

// Disclose a capability only when its exact submission endpoint is present.
// The four media operations additionally require typed, per-model details.
var catalogOperations = [...]struct{ kind, endpoint, details string }{
	{Image, "/api/v1/images", imageModelsPath},
	{Video, "/api/v1/videos", videoModelsPath},
	{Speech, "/api/v1/audio/speech", speechModelsPath},
	{Transcription, "/api/v1/audio/transcriptions", transcriptionModelsPath},
	{Text, "/api/v1/chat/completions", ""},
	{Decisions, "/api/v1/decisions", ""},
	{Embeddings, "/api/v1/embeddings", ""},
	{Rerank, "/api/v1/rerank", ""},
}

// CatalogPaths returns a fixed set of relative, read-only resources. Never
// follow an endpoint or a link supplied in a catalog response.
func CatalogPaths() []string {
	paths := []string{allModelsPath}
	for _, op := range catalogOperations {
		if op.details != "" {
			paths = append(paths, op.details)
		}
	}
	return paths
}

var (
	errCatalogPage = errors.New("invalid model catalog page")
	catalogID      = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]*/[a-zA-Z0-9][a-zA-Z0-9._:-]*$`)
	catalogNumber  = regexp.MustCompile(`^[0-9]{1,16}(\.[0-9]{1,32})?$`)
	catalogSKU     = regexp.MustCompile(`^(?:video_tokens|(?:long_)?(?:reference_)?duration_seconds|` +
		`input_video_seconds|video_(?:input|output)_seconds|` +
		`cents_per_(?:video_output_second|second_(?:output|reference|video_continuation)|megapixel_second)|` +
		`minimum_cents_per_generation|reference_(?:input_)?images|cents_per_image_input)` +
		`(?:_(?:with_audio|without_audio|with_video_input|[0-9]{1,4}[pk]|low|high|hdr|creative|precise)){0,3}$`)
)

type catalogEntry struct {
	ID           string   `json:"id"`
	Slug         string   `json:"canonical_slug"`
	Parameters   []string `json:"supported_parameters"`
	Name         string   `json:"name"`
	Architecture struct {
		Inputs  []string `json:"input_modalities"`
		Outputs []string `json:"output_modalities"`
	} `json:"architecture"`
	Endpoints []string `json:"endpoints"`
	Context   int      `json:"context_length"`
	Top       struct {
		MaxTokens int `json:"max_completion_tokens"`
	} `json:"top_provider"`
	Pricing map[string]any `json:"pricing"`
}

// ParseCatalog intersects advertised outputs and callable endpoints. A
// successful empty page revokes its models, whereas a malformed or incomplete
// response must never be accepted as a fresh snapshot.
func ParseCatalog(pages map[string][]byte) ([]Model, error) {
	base, err := decodeCatalogPage[catalogEntry](pages[allModelsPath])
	if err != nil {
		return nil, err
	}
	details, err := catalogDetails(pages)
	if err != nil {
		return nil, err
	}
	result := make([]Model, 0, len(base))
	// Embedding receipts may change the case of a model ID. Exclude every
	// spelling that could make attribution ambiguous, even when a conflicting
	// entry would be filtered later for unrelated reasons.
	embeddingIDs := map[string]int{}
	for _, entry := range base {
		if slices.Contains(entry.Architecture.Outputs, Embeddings) && catalogID.MatchString(entry.ID) {
			embeddingIDs[strings.ToLower(entry.ID)]++
		}
	}
	seen := make(map[string]bool, len(base))
	for _, entry := range base {
		if entry.ID == "" || seen[entry.ID] || len(entry.Architecture.Outputs) == 0 ||
			len(entry.Architecture.Inputs) == 0 || entry.Endpoints == nil || len(entry.Pricing) == 0 {
			return nil, errCatalogPage
		}
		seen[entry.ID] = true
		// Rolling aliases and dynamically priced routers cannot be pinned.
		if len(entry.ID) > 100 || !catalogID.MatchString(entry.ID) || strings.Contains(entry.ID, "..") ||
			entry.Pricing["prompt"] == "-1" || entry.Pricing["completion"] == "-1" {
			continue
		}
		slices.Sort(entry.Parameters)
		for _, op := range catalogOperations {
			kind := op.kind
			// A chat route that can also generate media is not text-only.
			if kind == Text && len(entry.Architecture.Outputs) != 1 ||
				kind == Embeddings && embeddingIDs[strings.ToLower(entry.ID)] != 1 {
				continue
			}
			supported := slices.Contains(entry.Endpoints, op.endpoint) ||
				kind == Image && slices.Contains(entry.Endpoints, "/api/v1/images/generations")
			if !supported || !slices.Contains(entry.Architecture.Outputs, kind) {
				continue
			}
			var p Params
			var d catalogDetail
			if index, media := details[kind]; media {
				var ok bool
				d, ok = index[entry.ID]
				if !ok {
					continue
				}
				p, ok = d.parameters(kind)
				if !ok {
					continue
				}
			} else {
				p.Inputs = catalogSubset(entry.Architecture.Inputs, Text, Image)
				if !slices.Contains(p.Inputs, Text) {
					continue
				}
				p.MaxInput = min(max(0, entry.Context), 1000000)
				if kind == Text {
					p.MaxTokens = min(max(0, entry.Top.MaxTokens), 131072)
					p.Stream = true
				}
			}
			if _, ok := reviewParams(kind, p, p); !ok {
				continue
			}
			price, err := catalogPricing(entry, d)
			if err != nil {
				return nil, err
			}
			m := Model{ID: entry.ID, Capability: kind, Available: true, Params: p, Pricing: price}
			if optionName(entry.Name) {
				m.Name = entry.Name
			}
			result = append(result, m)
		}
	}
	return result, nil
}

func catalogDetails(pages map[string][]byte) (map[string]map[string]catalogDetail, error) {
	details := make(map[string]map[string]catalogDetail)
	for _, op := range catalogOperations {
		if op.details == "" {
			continue
		}
		items, err := decodeCatalogPage[catalogDetail](pages[op.details])
		if err != nil {
			return nil, err
		}
		index := make(map[string]catalogDetail, len(items))
		for _, d := range items {
			if _, seen := index[d.ID]; seen || d.ID == "" || len(d.Inputs) == 0 ||
				len(d.Outputs) != 1 || d.Outputs[0].Type != op.kind {
				return nil, errCatalogPage
			}
			index[d.ID] = d
		}
		details[op.kind] = index
	}
	return details, nil
}

func decodeCatalogPage[T any](body []byte) ([]T, error) {
	var page struct {
		Data  []T `json:"data"`
		Error any `json:"error"`
	}
	if !validJSON(body, 16<<20, 1<<19) {
		return nil, errCatalogPage
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if dec.Decode(&page) != nil || page.Error != nil || page.Data == nil || len(page.Data) > 4096 {
		return nil, errCatalogPage
	}
	return page.Data, nil
}

func catalogPriceKey(key string) bool {
	switch key {
	case "prompt", "completion", "request", "image", "image_token", "image_output", "audio", "audio_output",
		"input_cache_read", "input_cache_write", "input_cache_write_1h", "input_audio_cache", "internal_reasoning", "web_search":
		return true
	}
	return len(key) <= 80 && catalogSKU.MatchString(key)
}

func catalogPricing(entry catalogEntry, d catalogDetail) (map[string]string, error) {
	prices := map[string]string{}
	opaque := false
	for _, src := range []map[string]any{entry.Pricing, d.SKUs} {
		for key, value := range src {
			if !catalogPriceKey(key) {
				// An unknown dimension could add a fee. Preserve only that
				// fact so admission falls back to the full reviewed ceiling.
				opaque = true
				continue
			}
			number, ok := value.(string)
			if !ok || !catalogNumber.MatchString(number) {
				return nil, errCatalogPage
			}
			if _, dup := prices[key]; dup {
				return nil, errCatalogPage
			}
			prices[key] = number
		}
	}
	if opaque && prices["video_tokens"] != "" {
		prices["_opaque_video_price"] = "1"
	}
	// Keep opaque tiers and model-specific constraints in the review
	// fingerprint only. Marshaling decoded maps canonicalizes key order.
	data, err := json.Marshal([]any{entry.Slug, entry.Parameters, entry.Pricing, entry.Architecture, entry.Context, entry.Top, d})
	if err != nil {
		return nil, errCatalogPage
	}
	sum := sha256.Sum256(data)
	prices["_digest"] = hex.EncodeToString(sum[:])
	return prices, nil
}

// PublicPricing exposes billing dimensions, never unit costs or private metadata.
func PublicPricing(pricing map[string]string) map[string]string {
	out := make(map[string]string)
	for key, value := range pricing {
		if catalogPriceKey(key) && catalogNumber.MatchString(value) && strings.Trim(value, "0.") != "" {
			out[key] = ""
		}
	}
	return out
}
