package service

import (
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/requestmodel"
	"github.com/tidwall/gjson"
)

// probeReceiptDigest only supports the explicitly configured request-ID
// protocol. Do not keep a response header, a client ID, or an arbitrary
// configured response value. A duplicate or malformed header cannot be used
// as a join key, even when the numeric meter is otherwise complete.
func probeReceiptDigest(a *Account, headers http.Header, authToken string) []byte {
	const header = "X-Oneapi-Request-Id"
	if a == nil || !a.IsOpenAIApiKey() || a.IsShadow() ||
		!strings.EqualFold(UpstreamRequestIDHeaderName(a), header) {
		return nil
	}
	var id string
	for name, values := range headers {
		if !strings.EqualFold(name, header) {
			continue
		}
		if id != "" || len(values) != 1 || len(values[0]) == 0 || len(values[0]) > 64 {
			return nil
		}
		id = values[0]
	}
	if id == "" || (authToken != "" && strings.Contains(id, authToken)) {
		return nil
	}
	for _, ch := range id {
		allowed := ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' ||
			ch == '.' || ch == '_' || ch == ':' || ch == '-'
		if !allowed {
			return nil
		}
	}
	lower := strings.ToLower(id)
	if strings.HasPrefix(lower, "sk-") || strings.HasPrefix(lower, "bearer") || strings.HasPrefix(lower, "eyj") {
		return nil
	}
	digest := sha256.Sum256([]byte(id))
	return digest[:]
}

// ProbeUsage keeps the reported input inclusive of cache reads and writes.
// Missing cache counters are independent of an explicitly reported zero.
type ProbeUsage struct {
	InputTokens      int64  `json:"input_tokens"`
	OutputTokens     int64  `json:"output_tokens"`
	TotalTokens      int64  `json:"total_tokens"`
	CacheReadTokens  *int64 `json:"cache_read_tokens,omitempty"`
	CacheWriteTokens *int64 `json:"cache_write_tokens,omitempty"`
}

func (u *ProbeUsage) valid() bool {
	if u == nil || u.InputTokens < 0 || u.OutputTokens < 0 ||
		u.TotalTokens < u.InputTokens || u.TotalTokens-u.InputTokens != u.OutputTokens {
		return false
	}
	return probeTokenSplitFits(u.InputTokens, u.CacheReadTokens, u.CacheWriteTokens)
}

// Disjoint counters may be partial. Subtract each from the remaining total
// instead of adding counts that could overflow int64.
func probeTokenSplitFits(remaining int64, counts ...*int64) bool {
	for _, n := range counts {
		if n != nil {
			if *n < 0 || *n > remaining {
				return false
			}
			remaining -= *n
		}
	}
	return true
}

// Consume known fields so leftovers cannot silently change the counter semantics.
// Parse the original number, avoiding both float rounding and JSON coercion.
func takeProbeCount(fields map[string]gjson.Result, dst **int64, aliases ...string) bool {
	for _, name := range aliases {
		v, ok := fields[name]
		if !ok {
			continue
		}
		delete(fields, name)
		if v.Type != gjson.Number || v.Raw == "" || len(v.Raw) > 19 || v.Raw[0] == '-' {
			return false
		}
		n, err := strconv.ParseInt(v.Raw, 10, 64)
		if err != nil || (*dst != nil && **dst != n) {
			return false
		}
		*dst = &n
	}
	return true
}

func (u *ProbeUsage) takeCache(fields map[string]gjson.Result) bool {
	return takeProbeCount(fields, &u.CacheReadTokens, "cached_tokens", "cache_read_input_tokens", "cache_read_tokens") &&
		takeProbeCount(fields, &u.CacheWriteTokens, "cache_creation_input_tokens", "cache_write_input_tokens",
			"cache_creation_tokens", "cache_write_tokens")
}

// parseProbeUsage receives only the usage object. The stream reader owns
// terminal status, identity and grading. Never infer totals from partial frames.
func parseProbeUsage(raw gjson.Result, chat bool) *ProbeUsage {
	// Only the root and at most four detail objects can be present. Bound
	// work before duplicate-key scanning, including in unknown fields.
	if len(raw.Raw) > 4096 || !raw.IsObject() || strings.Contains(raw.Raw, "[") || strings.Count(raw.Raw, "{") > 5 {
		return nil
	}
	body := []byte(raw.Raw)
	if !json.Valid(body) {
		return nil
	}
	if _, duplicate := requestmodel.ConflictingField("", body); duplicate {
		return nil
	}
	fields := raw.Map()
	in, out := "input_tokens", "output_tokens"
	if chat {
		in, out = "prompt_tokens", "completion_tokens"
	}
	if !fields[in].Exists() || !fields[out].Exists() || !fields["total_tokens"].Exists() {
		return nil
	}

	var u ProbeUsage
	var input, output, total, miss *int64
	if !takeProbeCount(fields, &input, "input_tokens", "prompt_tokens") ||
		!takeProbeCount(fields, &output, "output_tokens", "completion_tokens") ||
		!takeProbeCount(fields, &total, "total_tokens") ||
		!takeProbeCount(fields, &u.CacheReadTokens, "prompt_cache_hit_tokens") ||
		!takeProbeCount(fields, &miss, "prompt_cache_miss_tokens") || !u.takeCache(fields) {
		return nil
	}
	u.InputTokens, u.OutputTokens, u.TotalTokens = *input, *output, *total

	var reasoning, accepted, rejected *int64
	for name, detail := range fields {
		if !detail.IsObject() {
			return nil
		}
		parts := detail.Map()
		switch name {
		case "input_tokens_details", "prompt_tokens_details":
			if !u.takeCache(parts) {
				return nil
			}
		case "output_tokens_details", "completion_tokens_details":
			if !takeProbeCount(parts, &reasoning, "reasoning_tokens") ||
				!takeProbeCount(parts, &accepted, "accepted_prediction_tokens") ||
				!takeProbeCount(parts, &rejected, "rejected_prediction_tokens") {
				return nil
			}
		default:
			return nil
		}
		// Text probes may carry explicit zeroes for other modalities.
		var media *int64
		if !takeProbeCount(parts, &media, "audio_tokens", "image_tokens") ||
			(media != nil && *media != 0) || len(parts) != 0 {
			return nil
		}
	}
	if !u.valid() {
		return nil
	}
	// A reported miss count can disprove a split, never supply a missing hit count.
	if miss != nil && (*miss > u.InputTokens ||
		(u.CacheReadTokens != nil && *miss != u.InputTokens-*u.CacheReadTokens) ||
		(u.CacheWriteTokens != nil && *u.CacheWriteTokens > *miss)) {
		return nil
	}
	if reasoning != nil && *reasoning > u.OutputTokens {
		return nil
	}
	if !probeTokenSplitFits(u.OutputTokens, accepted, rejected) {
		return nil
	}
	return &u
}
