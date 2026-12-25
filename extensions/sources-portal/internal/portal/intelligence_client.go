package portal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"time"
)

type intelligenceSubmission struct {
	Benchmark string `json:"benchmark"`
	BaseURL   string `json:"base_url"`
	APIKey    string `json:"api_key"`
	Model     string `json:"model"`
	Effort    string `json:"reasoning_effort"`
}

type intelligenceRemoteResult struct {
	failureCode string
	Model       string    `json:"model"`
	ID          string    `json:"id"`
	Benchmark   string    `json:"benchmark"`
	Status      string    `json:"status"`
	Phase       string    `json:"phase"`
	ExpiresAt   time.Time `json:"expires_at"`
	Candy       struct {
		Status       string `json:"status"`
		Answer       string `json:"answer"`
		DurationMS   *int64 `json:"duration_ms"`
		InputTokens  *int64 `json:"input_tokens"`
		OutputTokens *int64 `json:"output_tokens"`
	} `json:"candy"`
	Result struct {
		HTML         string `json:"html"`
		DurationMS   *int64 `json:"duration_ms"`
		InputTokens  *int64 `json:"input_tokens"`
		OutputTokens *int64 `json:"output_tokens"`
	} `json:"result"`
	Assessment struct {
		Quality string `json:"quality"`
		Label   string `json:"label"`
	} `json:"assessment"`
}

func (out intelligenceRemoteResult) mismatch(run IntelligenceRun) string {
	if out.Model != "" && out.Model != run.Model {
		return "model_mismatch"
	}
	if out.Benchmark != "" && out.Benchmark != run.Benchmark {
		return "response_uncertain"
	}
	return ""
}

// Only surface a short local diagnostic. Never trust free text, expose remote
// messages or infer that a native key should be disabled from these codes.
func intelligenceFailureCode(raw []byte) string {
	var body struct {
		Code  string `json:"code"`
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &body) == nil {
		for _, code := range []string{body.Code, body.Error.Code} {
			switch code {
			case "invalid_model", "unsupported_model", "model_not_found", "model_unavailable":
				return "model_unavailable"
			case "model_access_denied", "model_not_allowed", "permission_denied":
				return "test_access_denied"
			}
		}
	}
	return "test_failed"
}

type intelligenceRemoteError struct {
	Code       string
	Definitive bool
	RetryAfter time.Duration
}

func (e *intelligenceRemoteError) Error() string { return e.Code }

type intelligenceProvider interface {
	Submit(context.Context, intelligenceSubmission, string) (intelligenceRemoteResult, error)
	Poll(context.Context, string) (intelligenceRemoteResult, error)
}

type intelligenceHTTPProvider struct {
	client *http.Client
	origin string
}

var intelligenceRemoteID = regexp.MustCompile(`^[A-Za-z0-9_-]{8,200}$`)

// errIntelligenceProviderOrigin is returned when the detection service origin
// is missing or not a fixed public HTTPS origin. There is no built-in default:
// the operator chooses the service, so the code carries no third-party address.
var errIntelligenceProviderOrigin = errors.New("intelligence_provider_origin_required")

func newIntelligenceProvider(rawOrigin string) (intelligenceProvider, error) {
	origin, err := CanonicalOrigin(rawOrigin)
	if err != nil {
		return nil, errIntelligenceProviderOrigin
	}
	client := PublicClient()
	client.Timeout = 20 * time.Second
	return &intelligenceHTTPProvider{client: client, origin: origin}, nil
}

func (p *intelligenceHTTPProvider) Submit(ctx context.Context, in intelligenceSubmission, operation string) (intelligenceRemoteResult, error) {
	raw, err := json.Marshal(in)
	if err != nil {
		return intelligenceRemoteResult{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.origin+"/api/v1/tests", bytes.NewReader(raw))
	if err != nil {
		return intelligenceRemoteResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", operation)
	// The remote idempotency store is in-memory and scoped to client IP. A lost
	// response cannot safely be replayed after their restart, even with this key.
	req.GetBody = nil
	return p.do(req, true)
}

func (p *intelligenceHTTPProvider) Poll(ctx context.Context, id string) (intelligenceRemoteResult, error) {
	if !intelligenceRemoteID.MatchString(id) {
		return intelligenceRemoteResult{}, &intelligenceRemoteError{Code: "task_unavailable", Definitive: true}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.origin+"/api/v1/tests/"+url.PathEscape(id), nil)
	if err != nil {
		return intelligenceRemoteResult{}, err
	}
	return p.do(req, false)
}

func (p *intelligenceHTTPProvider) do(req *http.Request, submitting bool) (intelligenceRemoteResult, error) {
	var out intelligenceRemoteResult
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Sources-Intelligence-Monitor/1")
	client := *p.client
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	response, err := client.Do(req)
	if err != nil {
		return out, &intelligenceRemoteError{Code: "request_uncertain"}
	}
	defer func() { _ = response.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(response.Body, (8<<20)+1))
	if err != nil || len(raw) > 8<<20 {
		return out, &intelligenceRemoteError{Code: "response_uncertain"}
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		code := intelligenceFailureCode(raw)
		if response.StatusCode == 404 && !submitting {
			code = "task_unavailable"
		} else if response.StatusCode == 401 || response.StatusCode == 403 {
			code = "test_access_denied"
		} else if response.StatusCode == 429 || response.StatusCode == 503 {
			code = "test_service_busy"
		}
		delay := 30 * time.Second
		if seconds, err := strconv.Atoi(response.Header.Get("Retry-After")); err == nil && seconds > 0 && seconds <= 300 {
			delay = time.Duration(seconds) * time.Second
		}
		// 5xx and redirects may occur after acceptance. Never call a rejected or
		// indeterminate submission again automatically.
		// A timeout can arrive after the receiver has read the entire POST.
		definitive := response.StatusCode >= 400 && response.StatusCode < 500 && response.StatusCode != http.StatusRequestTimeout
		return out, &intelligenceRemoteError{Code: code, Definitive: definitive, RetryAfter: delay}
	}
	if json.Unmarshal(raw, &out) != nil || !intelligenceRemoteID.MatchString(out.ID) || len(out.Result.HTML) > 2<<20 || len(out.Candy.Answer) > 512<<10 {
		return out, &intelligenceRemoteError{Code: "response_uncertain"}
	}
	switch out.Status {
	case "failed":
		out.failureCode = intelligenceFailureCode(raw)
	case "queued", "running", "succeeded", "cancelled":
	default:
		return out, &intelligenceRemoteError{Code: "response_uncertain"}
	}
	return out, nil
}

func intelligenceErrorCode(err error) (string, bool, time.Duration) {
	var remote *intelligenceRemoteError
	if errors.As(err, &remote) {
		return remote.Code, remote.Definitive, remote.RetryAfter
	}
	return "request_uncertain", false, 30 * time.Second
}
