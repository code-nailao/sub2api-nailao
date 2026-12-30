package hub

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/shopspring/decimal"
)

// Receipt holds settlement evidence only. Public payloads are constructed
// separately, and neither signed URLs nor error bodies are part of a receipt.
type Receipt struct {
	ID           string
	Model        string
	Status       string
	Cost         string
	PollOrigin   string
	ExpiresAt    int64
	Outputs      int
	InputTokens  int
	OutputTokens int
}

var (
	errReceipt       = errors.New("invalid model receipt")
	receiptIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,191}$`)
	// Bound the exponent before expanding it to avoid unbounded allocation.
	receiptNumber = regexp.MustCompile(`^(0|[1-9][0-9]{0,15})(\.[0-9]{1,32})?([Ee][+-]?[0-9]{1,2})?$`)
)

// ValidID permits one unescaped path segment, also safe as a query value.
func ValidID(id string) bool { return receiptIDPattern.MatchString(id) }

// MatchModel permits resolving an alias to a dated snapshot of exactly that
// model. A pinned request cannot be downgraded to an undated alias.
func MatchModel(requested, actual string) bool {
	if requested == "" || strings.TrimSpace(requested) != requested {
		return false
	}
	if requested == actual {
		return true
	}
	base, ok := receiptAlias(actual)
	_, pinned := receiptAlias(requested)
	return ok && !pinned && base == requested
}

// Embedding receipts may use a different case than the catalog, including
// on a generation lookup. The catalog excludes case-colliding embedding IDs.
func receiptModel(requested, actual string, embedding bool) bool {
	if embedding && catalogID.MatchString(requested) && catalogID.MatchString(actual) {
		return MatchModel(strings.ToLower(requested), strings.ToLower(actual))
	}
	return MatchModel(requested, actual)
}

func receiptAlias(model string) (string, bool) {
	for _, layout := range []string{time.DateOnly, "20060102"} {
		i := len(model) - len(layout)
		if i > 1 && model[i-1] == '-' {
			if d, err := time.Parse(layout, model[i:]); err == nil && d.Year() >= 2000 {
				return model[:i-1], true
			}
		}
	}
	return "", false
}

func receiptID(header http.Header, fields map[string]any) string {
	id := ""
	for name, values := range header {
		if strings.EqualFold(name, "X-Generation-Id") {
			if id != "" || len(values) != 1 || !ValidID(values[0]) {
				return ""
			}
			id = values[0]
		}
	}
	for _, name := range []string{"id", "generation_id"} {
		if v, set := fields[name]; set {
			s, ok := v.(string)
			if !ok || !ValidID(s) || id != "" && id != s {
				return ""
			}
			id = s
		}
	}
	return id
}

// ValidCost verifies the bounded, plain decimal representation used for settlement.
func ValidCost(s string) bool { return catalogNumber.MatchString(s) }

func receiptCost(v any) (string, bool) {
	if v == nil {
		return "", true
	}
	var raw string
	switch n := v.(type) {
	case json.Number:
		raw = n.String()
	case string:
		raw = n
	default:
		return "", false
	}
	if !receiptNumber.MatchString(raw) {
		return "", false
	}
	d, err := decimal.NewFromString(raw)
	if err != nil {
		return "", false
	}
	cost := d.String()
	return cost, ValidCost(cost)
}

// Missing usage is not proof of a zero charge. Allow a later lookup by ID.
// Do not use component prices, provider costs or estimates for settlement.
func (r *Receipt) readUsage(top, usage map[string]any, amount string) bool {
	for _, obj := range []map[string]any{top, usage} {
		for _, key := range []string{"is_byok", "byok"} {
			if byok, set := obj[key]; set && byok != false {
				return false
			}
		}
	}
	var ok bool
	r.Cost, ok = receiptCost(usage[amount])
	if !ok {
		return false
	}
	otherAmount := "total_cost"
	if amount == "total_cost" {
		otherAmount = "cost"
	}
	for _, other := range []any{top["cost"], top["total_cost"], usage[otherAmount]} {
		if other != nil {
			if n, valid := receiptCost(other); !valid || n != r.Cost {
				return false
			}
		}
	}
	return true
}

func receiptTokens(usage map[string]any, names ...string) (int, bool) {
	tokens := -1
	for _, name := range names {
		if usage[name] == nil {
			continue
		}
		n, ok := integer(usage[name], 0, math.MaxInt32)
		if !ok || tokens >= 0 && n != tokens {
			return 0, false
		}
		tokens = n
	}
	return max(tokens, 0), true
}

// ParseUsage validates generation identity and settlement evidence for both
// synchronous responses and final stream events. Decode fields with UseNumber.
func ParseUsage(header http.Header, fields map[string]any) (Receipt, error) {
	r := Receipt{ID: receiptID(header, fields)}
	usage, ok := fields["usage"].(map[string]any)
	if r.ID == "" || !ok && fields["usage"] != nil || !r.readUsage(fields, usage, "cost") {
		return Receipt{}, errReceipt
	}
	input, okIn := receiptTokens(usage, "prompt_tokens", "input_tokens")
	output, okOut := receiptTokens(usage, "completion_tokens", "output_tokens")
	total, okTotal := receiptTokens(usage, "total_tokens")
	if !okIn || !okOut || !okTotal || usage["total_tokens"] != nil && int64(total) < int64(input)+int64(output) {
		return Receipt{}, errReceipt
	}
	r.InputTokens, r.OutputTokens = input, output
	return r, nil
}

// Older invoices omit status. If a lifecycle signal is present it must
// agree with the finish reason, cancellation flag and any in-band error.
func generationStatus(body, data map[string]any) (string, bool) {
	status := ""
	merge := func(value any) bool {
		var next string
		switch value {
		case "pending", "queued", "running", "in_progress", "processing":
			next = "running"
		case "completed", "failed", "cancelled", "expired":
			next = value.(string)
		default:
			return false
		}
		if status != "" && status != next {
			return false
		}
		status = next
		return true
	}
	for _, fields := range []map[string]any{body, data} {
		if value, set := fields["status"]; set && !merge(value) {
			return "", false
		}
	}
	if reason := data["finish_reason"]; reason != nil {
		switch reason {
		case "complete":
			if data["api_type"] != Image {
				return "", false
			}
			reason = "completed"
		case "stop", "length", "tool_calls":
			reason = "completed"
		case "error", "content_filter":
			reason = "failed"
		}
		if !merge(reason) {
			return "", false
		}
	}
	if data["error"] != nil && !merge("failed") {
		return "", false
	}
	if v := data["cancelled"]; v != nil {
		cancelled, ok := v.(bool)
		if !ok || cancelled && !merge("cancelled") || !cancelled && status == "cancelled" {
			return "", false
		}
	}
	if status == "" {
		status = "completed"
	}
	return status, true
}

func generationReceipt(header http.Header, body map[string]any, model string) (Receipt, error) {
	data, _ := body["data"].(map[string]any)
	base := Receipt{ID: receiptID(header, data)}
	actual, _ := data["model"].(string)
	r := base
	if body["error"] != nil || data["id"] == nil || data["is_byok"] != false ||
		r.ID == "" || !receiptModel(model, actual, data["api_type"] == Embeddings) ||
		!r.readUsage(body, data, "total_cost") {
		return base, errReceipt
	}
	status, ok := generationStatus(body, data)
	if !ok {
		return base, errReceipt
	}
	r.Model, r.Status = model, status
	if status == "running" {
		// An in-progress cost is provisional and must not be pinned by the worker.
		r.Cost = ""
		return r, nil
	}
	// Native counts and tokenizer estimates need not agree.
	tokens := func(key string) (int, bool) {
		if data["native_"+key] != nil {
			key = "native_" + key
		}
		return receiptTokens(data, key)
	}
	input, okIn := tokens("tokens_prompt")
	output, okOut := tokens("tokens_completion")
	if !okIn || !okOut {
		return base, errReceipt
	}
	r.InputTokens, r.OutputTokens = input, output
	return r, nil
}

// ParseResponse returns a private receipt and, only for completed synchronous
// operations, a public JSON result. On error a verified ID may still be useful
// for review. Never settle using the other fields of a rejected response.
func ParseResponse(path, model string, status int, header http.Header, body []byte) (Receipt, []byte, error) {
	// Only batches of embeddings may need 128 * 16384 vector elements.
	maxTokens := 256 << 10
	if path == "/embeddings" {
		maxTokens = 3 << 20
	}
	if model == "" || (status != http.StatusOK && status != http.StatusAccepted) || !validJSON(body, 128<<20, maxTokens) {
		return Receipt{}, nil, errReceipt
	}
	var fields map[string]any
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if dec.Decode(&fields) != nil || fields == nil {
		return Receipt{}, nil, errReceipt
	}
	if path == "/generation" && status == http.StatusOK {
		r, err := generationReceipt(header, fields, model)
		return r, nil, err
	}
	r, err := ParseUsage(header, fields)
	base := Receipt{ID: r.ID}
	if err != nil {
		return base, nil, err
	}
	r.Model = model
	job, expected := responseJobPath(path)
	// Native jobs, transcriptions and images may omit the model.
	echoOptional := job != "" || path == "/images/generations" || path == "/images" || path == "/audio/transcriptions"
	if raw, set := fields["model"]; set || !echoOptional {
		actual, _ := raw.(string)
		if !receiptModel(model, actual, path == "/embeddings") {
			return base, nil, errReceipt
		}
	}
	if job != "" {
		if !r.readJob(job, expected, status, fields) {
			return base, nil, errReceipt
		}
		return r, nil, nil
	}
	if status != http.StatusOK || (Capability(path) == "" && path != "/images") || path == "/audio/speech" {
		return base, nil, errReceipt
	}
	switch fields["status"] {
	case nil, "completed", "failed":
	default:
		return base, nil, errReceipt
	}
	if responseFailed(fields) {
		r.Status = "failed"
		return r, nil, nil
	}
	r.Status = "completed"
	var public map[string]any
	switch path {
	case "/images", "/images/generations":
		public, r.Outputs, err = responseImages(fields)
	default:
		public = publicResponse(path, model, fields)
		if path == "/rerank" && r.InputTokens == 0 {
			usage, _ := fields["usage"].(map[string]any)
			r.InputTokens, _ = receiptTokens(usage, "total_tokens")
		}
	}
	if err != nil || public == nil {
		return base, nil, errReceipt
	}
	result, err := json.Marshal(public)
	if err != nil {
		return base, nil, errReceipt
	}
	return r, result, nil
}
