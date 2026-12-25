package service

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/util/urlvalidator"
	"github.com/tidwall/gjson"
)

const deepSeekToolResponseLimit = 4 << 20

// DeepSeekToolUsage is an immutable, credential-free price and success snapshot.
// It deliberately does not reuse Grok's multiplier-sensitive SearchCount.
//
// Rated Search and Fetch receipts also retain the original per-thousand
// prices. Per-call fields remain available for historical readers. Document and speech
// tools store the configured price unchanged (per 1,000 pages, per hour, per
// 10,000 characters) next to their confirmed units; those fields are omitted
// while zero, so Search/Fetch snapshots keep their original shape.
type DeepSeekToolUsage struct {
	// Nil preserves fixed-price receipts. Unit prices are 1x when a rate is present.
	RateMultiplier              *float64 `json:"rate_multiplier,omitempty"`
	ActualCost                  *float64 `json:"actual_cost,omitempty"`
	SearchPricePer1K            *float64 `json:"search_price_per_1k,omitempty"`
	FetchPricePer1K             *float64 `json:"fetch_price_per_1k,omitempty"`
	SearchCount                 int      `json:"search_count"`
	FetchCount                  int      `json:"fetch_count"`
	SearchPrice                 float64  `json:"search_price_per_call"`
	FetchPrice                  float64  `json:"fetch_price_per_call"`
	OCRPages                    int      `json:"ocr_pages,omitempty"`
	ASRSeconds                  int      `json:"asr_seconds,omitempty"`
	TTSCharacters               int      `json:"tts_characters,omitempty"`
	OCRPricePer1KPages          float64  `json:"ocr_price_per_1k_pages,omitempty"`
	ASRPricePerHour             float64  `json:"asr_price_per_hour,omitempty"`
	TTSPricePer10KChars         float64  `json:"tts_price_per_10k_chars,omitempty"`
	SupplierAccountID           int64    `json:"supplier_account_id,omitempty"`
	SupplierSearchPrice         float64  `json:"supplier_search_price_per_call"`
	SupplierFetchPrice          float64  `json:"supplier_fetch_price_per_call"`
	SupplierOCRPricePer1KPages  float64  `json:"supplier_ocr_price_per_1k_pages,omitempty"`
	SupplierASRPricePerHour     float64  `json:"supplier_asr_price_per_hour,omitempty"`
	SupplierTTSPricePer10KChars float64  `json:"supplier_tts_price_per_10k_chars,omitempty"`
	Standalone                  bool     `json:"standalone,omitempty"`
	SupplierHasQuota            bool     `json:"-"`
	SupplierDailyQuota          bool     `json:"-"`
	SupplierWeeklyQuota         bool     `json:"-"`
}

func (u *DeepSeekToolUsage) Cost() float64 {
	if u == nil {
		return 0
	}
	if u.RateMultiplier == nil {
		return u.BaseCost()
	}
	return u.ratedCost(*u.RateMultiplier)
}

func (u *DeepSeekToolUsage) BaseCost() float64 {
	if u == nil {
		return 0
	}
	if u.RateMultiplier != nil {
		return u.ratedCost(1)
	}
	return QuantizeUsageBillingAmount(float64(u.SearchCount)*u.SearchPrice + float64(u.FetchCount)*u.FetchPrice + u.mediaAmount(u.OCRPricePer1KPages, u.ASRPricePerHour, u.TTSPricePer10KChars))
}

func (u *DeepSeekToolUsage) SupplierCost() float64 {
	if u == nil {
		return 0
	}
	return QuantizeUsageBillingAmount(float64(u.SearchCount)*u.SupplierSearchPrice + float64(u.FetchCount)*u.SupplierFetchPrice + u.mediaAmount(u.SupplierOCRPricePer1KPages, u.SupplierASRPricePerHour, u.SupplierTTSPricePer10KChars))
}

func (u *DeepSeekToolUsage) mediaAmount(ocrPer1K, asrPerHour, ttsPer10K float64) float64 {
	return float64(u.OCRPages)*ocrPer1K/1000 + float64(u.ASRSeconds)*asrPerHour/3600 + float64(u.TTSCharacters)*ttsPer10K/10000
}

// usesMediaTools reports whether any standalone document or speech term is set.
// Search/Fetch-only snapshots keep their original billing fingerprint.
func (u *DeepSeekToolUsage) usesMediaTools() bool {
	return u != nil && (u.OCRPages != 0 || u.ASRSeconds != 0 || u.TTSCharacters != 0 ||
		u.OCRPricePer1KPages != 0 || u.ASRPricePerHour != 0 || u.TTSPricePer10KChars != 0 ||
		u.SupplierOCRPricePer1KPages != 0 || u.SupplierASRPricePerHour != 0 || u.SupplierTTSPricePer10KChars != 0)
}

// BuildDeepSeekToolsURL accepts an account API root or an explicit tools root.
// Custom prefixes and version suffixes are preserved by the existing URL builder.
func BuildDeepSeekToolsURL(base, operation string) (string, error) {
	if !IsDeepSeekToolOperation(operation) {
		return "", errors.New("unsupported DeepSeek tool")
	}
	u, err := url.Parse(strings.TrimSpace(base))
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && u.Scheme != "http") {
		return "", errors.New("invalid DeepSeek tools base URL")
	}
	base = strings.TrimRight(u.String(), "/")
	if strings.HasSuffix(base, "/tools") {
		return base + "/" + operation, nil
	}
	return buildOpenAIEndpointURL(base, "/v1/tools/"+operation), nil
}

// ValidateDeepSeekToolRequest validates the arguments generated by the hosted
// tool loop. Standalone search accepts additional client-supplied options.
func ValidateDeepSeekToolRequest(operation string, body []byte) ([]byte, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil || fields == nil {
		return nil, errors.New("tool request must be a JSON object")
	}
	switch operation {
	case "search":
		for k := range fields {
			if k != "query" && k != "count" {
				return nil, fmt.Errorf("unsupported search field: %s", k)
			}
		}
		query, count, err := validateDeepSeekSearchQuery(fields)
		if err != nil {
			return nil, err
		}
		return json.Marshal(map[string]any{"query": query, "count": count})
	case "fetch":
		for k := range fields {
			if k != "url" {
				return nil, fmt.Errorf("unsupported fetch field: %s", k)
			}
		}
		var target string
		if json.Unmarshal(fields["url"], &target) != nil || len(target) > 8192 {
			return nil, errors.New("invalid fetch URL")
		}
		parsed, err := url.Parse(target)
		if err != nil || parsed.User != nil {
			return nil, errors.New("fetch URL must not contain credentials")
		}
		if _, err := urlvalidator.ValidateHTTPURL(target, true, urlvalidator.ValidationOptions{}); err != nil {
			return nil, errors.New("fetch requires a public HTTP or HTTPS URL")
		}
		return json.Marshal(map[string]string{"url": target})
	}
	return nil, errors.New("unsupported DeepSeek tool")
}

func validateDeepSeekSearchQuery(fields map[string]json.RawMessage) (string, int, error) {
	var query string
	if json.Unmarshal(fields["query"], &query) != nil || strings.TrimSpace(query) == "" || utf8.RuneCountInString(query) > 128 {
		return "", 0, errors.New("query must contain 1 to 128 characters")
	}
	count := 10
	if raw, ok := fields["count"]; ok {
		if string(raw) == "null" || json.Unmarshal(raw, &count) != nil || count < 1 || count > 50 {
			return "", 0, errors.New("count must be an integer from 1 to 50")
		}
	}
	return strings.TrimSpace(query), count, nil
}

func deepSeekToolSucceeded(operation string, status int, body []byte) bool {
	if status != http.StatusOK || !gjson.ValidBytes(body) || gjson.GetBytes(body, "error").Exists() {
		return false
	}
	if operation == "search" {
		r := gjson.GetBytes(body, "results")
		for _, item := range r.Array() {
			if item.IsObject() {
				if _, err := urlvalidator.ValidateHTTPURL(item.Get("url").String(), true, urlvalidator.ValidationOptions{}); err == nil {
					return true
				}
			}
		}
		return false
	}
	return operation == "fetch" && gjson.GetBytes(body, "content").Type == gjson.String && strings.TrimSpace(gjson.GetBytes(body, "content").String()) != ""
}

// checkDeepSeekToolsEnabled is the group gate shared by hosted and standalone tools.
func (s *OpenAIGatewayService) checkDeepSeekToolsEnabled(key *APIKey) error {
	if s.cfg != nil && s.cfg.RunMode == config.RunModeSimple {
		return errors.New("DeepSeek tools require standard billing mode")
	}
	if key == nil || key.IsTeamKey() || key.Group == nil || key.GroupID == nil || !key.Group.DeepSeekTools.Enabled {
		return errors.New("DeepSeek tools are disabled for this group")
	}
	return validateGroupTools(key.Group)
}

var errDeepSeekToolAccountUnavailable = errors.New("DeepSeek tool account unavailable")

// deepSeekToolAccount picks the supplier for a hosted tool call: the pinned
// account when the group pins one, otherwise the model account itself, which
// must supply tools (judged on its stored row, not the copy it was scheduled
// with). Hosted calls never borrow another account; when the model account has
// no tools, the tools are unavailable and the caller's fallback applies.
func (s *OpenAIGatewayService) deepSeekToolAccount(ctx context.Context, key *APIKey, modelAccount *Account) (*Account, func(), error) {
	if err := s.checkDeepSeekToolsEnabled(key); err != nil {
		return nil, nil, err
	}
	pin := key.Group.DeepSeekTools.AccountID
	if modelAccount != nil && (pin == nil || *pin == modelAccount.ID) {
		// The model request already holds this account's slot.
		fresh, err := s.reloadDeepSeekToolAccount(ctx, key, modelAccount.ID, modelAccount)
		if err != nil {
			return nil, nil, err
		}
		return fresh, func() {}, nil
	}
	return s.selectDeepSeekToolAccount(ctx, key, nil)
}

// deepSeekToolCapable is the static part of the tool account rule; group
// membership and schedulability are checked by validateDeepSeekToolAccount.
func deepSeekToolCapable(account *Account) bool {
	return account != nil && account.Platform == PlatformDeepseek && account.Type == AccountTypeAPIKey && account.Extra["deepseek_tools_enabled"] == true
}

// Reload on every operation: moving an account out of the group or disabling
// it takes effect before another paid tool is sent.
func (s *OpenAIGatewayService) reloadDeepSeekToolAccount(ctx context.Context, key *APIKey, id int64, fallback *Account) (*Account, error) {
	account := fallback
	if s.accountRepo != nil {
		var err error
		if account, err = s.accountRepo.GetByID(ctx, id); err != nil {
			return nil, errDeepSeekToolAccountUnavailable
		}
	}
	if validateDeepSeekToolAccount(key, account) != nil {
		return nil, errors.New("DeepSeek tool account is disabled, exhausted, or outside this group")
	}
	return account, nil
}

// selectDeepSeekToolAccount chooses among the group's schedulable DeepSeek
// API-key accounts that supply tools, through the ordinary scheduler, never one
// in excluded. A pinned account_id overrides the choice. The returned release
// frees the account slot.
func (s *OpenAIGatewayService) selectDeepSeekToolAccount(ctx context.Context, key *APIKey, excluded map[int64]struct{}) (*Account, func(), error) {
	ctx = withoutTextGenerationStream(ctx)
	if pin := key.Group.DeepSeekTools.AccountID; pin != nil {
		if _, skip := excluded[*pin]; skip {
			return nil, nil, errDeepSeekToolAccountUnavailable
		}
		account, err := s.reloadDeepSeekToolAccount(ctx, key, *pin, nil)
		if err != nil {
			return nil, nil, err
		}
		release, err := s.acquireDeepSeekToolSlot(ctx, account)
		if err != nil {
			return nil, nil, err
		}
		return account, release, nil
	}
	// Fixed per-unit tool prices are outside the token profit gate.
	ctx = WithOpenAIProfitControlSuppressed(ctx)
	accounts, err := s.listSchedulableAccounts(ctx, key.GroupID, PlatformDeepseek)
	if err != nil {
		return nil, nil, errDeepSeekToolAccountUnavailable
	}
	skip := make(map[int64]struct{}, len(accounts)+len(excluded))
	for id := range excluded {
		skip[id] = struct{}{}
	}
	// The scheduler snapshot lists a metadata projection without the tool
	// setting, so each candidate is judged on its full account record.
	candidates := 0
	for i := range accounts {
		if _, done := skip[accounts[i].ID]; done {
			continue
		}
		if full, err := s.getSchedulableAccount(ctx, accounts[i].ID); err == nil && deepSeekToolCapable(full) {
			candidates++
		} else {
			skip[accounts[i].ID] = struct{}{}
		}
	}
	busy := false
	for ; candidates > 0; candidates-- {
		selection, _, err := s.SelectAccountWithSchedulerForCapability(ctx, key.GroupID, "", "", "", skip, OpenAIUpstreamTransportHTTPSSE, "", false, false, false, PlatformDeepseek)
		if err != nil || selection == nil || selection.Account == nil {
			break
		}
		id := selection.Account.ID
		skip[id] = struct{}{}
		release := selection.ReleaseFunc
		if !selection.Acquired {
			// Tool calls do not queue behind model traffic; try another account.
			if release, err = s.acquireDeepSeekToolSlot(ctx, selection.Account); err != nil {
				busy = true
				continue
			}
		}
		if release == nil {
			release = func() {}
		}
		account, err := s.reloadDeepSeekToolAccount(ctx, key, id, selection.Account)
		if err != nil {
			release()
			continue
		}
		return account, release, nil
	}
	if busy {
		return nil, nil, errors.New("DeepSeek tool account is busy")
	}
	return nil, nil, errDeepSeekToolAccountUnavailable
}

func (s *OpenAIGatewayService) acquireDeepSeekToolSlot(ctx context.Context, account *Account) (func(), error) {
	if s.concurrencyService == nil {
		return func() {}, nil
	}
	slot, err := s.concurrencyService.AcquireAccountSlot(ctx, account.ID, account.Concurrency)
	if err != nil || slot == nil || !slot.Acquired {
		return nil, errors.New("DeepSeek tool account is busy")
	}
	if slot.ReleaseFunc == nil {
		return func() {}, nil
	}
	return slot.ReleaseFunc, nil
}

// deepSeekToolSnapshot freezes the sale prices before supplier selection.
// A standalone quote has no supplier until an attempt takes an account slot.
func deepSeekToolSnapshot(key *APIKey, account *Account) (*DeepSeekToolUsage, error) {
	if key == nil || key.Group == nil {
		return nil, errors.New("missing DeepSeek tool group")
	}
	search := DeepSeekToolGroupPrice(key.Group, DeepSeekToolSearch)
	fetch := DeepSeekToolGroupPrice(key.Group, DeepSeekToolFetch)
	if search == nil || fetch == nil || !validDeepSeekPrice(*search) || !validDeepSeekPrice(*fetch) {
		return nil, errors.New("configure both DeepSeek Search and Fetch prices before enabling tools")
	}
	u := &DeepSeekToolUsage{}
	if hasToolPricing(key.Group) {
		u.SearchPricePer1K, u.FetchPricePer1K = cloneGroupValuePointer(search), cloneGroupValuePointer(fetch)
		u.SearchPrice, u.FetchPrice = toolPerCall(*search), toolPerCall(*fetch)
	} else {
		u.SearchPrice, u.FetchPrice = *search/1000, *fetch/1000
	}
	if account != nil {
		u.setSupplier(account, "")
	}
	return u, nil
}

func (u *DeepSeekToolUsage) setSupplier(account *Account, operation string) {
	u.SupplierAccountID = account.ID
	u.SupplierSearchPrice = deepSeekSupplierCost(account, "deepseek_search_cost_per_call")
	u.SupplierFetchPrice = deepSeekSupplierCost(account, "deepseek_fetch_cost_per_call")
	u.SupplierHasQuota = account.HasAnyQuotaLimit()
	u.SupplierDailyQuota = account.GetQuotaDailyLimit() > 0
	u.SupplierWeeklyQuota = account.GetQuotaWeeklyLimit() > 0
	switch operation {
	case DeepSeekToolOCR:
		u.SupplierOCRPricePer1KPages = deepSeekSupplierCost(account, "deepseek_ocr_cost_per_1k_pages")
	case DeepSeekToolASR:
		u.SupplierASRPricePerHour = deepSeekSupplierCost(account, "deepseek_asr_cost_per_hour")
	case DeepSeekToolTTS:
		u.SupplierTTSPricePer10KChars = deepSeekSupplierCost(account, "deepseek_tts_cost_per_10k_chars")
	}
}

// deepSeekToolEndpoint builds one supplier request. Only the account's own base
// URL (or its tools override), API key and proxy are used.
func (s *OpenAIGatewayService) deepSeekToolEndpoint(ctx context.Context, account *Account, operation, contentType, accept string, body []byte) (*http.Request, string, error) {
	base := account.GetBaseURL()
	if override, ok := account.Extra["deepseek_tools_base_url"].(string); ok && strings.TrimSpace(override) != "" {
		base = override
	}
	target, err := BuildDeepSeekToolsURL(base, operation)
	if err != nil {
		return nil, "", err
	}
	if _, err = s.validateUpstreamBaseURL(target); err != nil {
		return nil, "", err
	}
	token := strings.TrimSpace(account.GetOpenAIProtocolAPIKey())
	if token == "" {
		return nil, "", errors.New("DeepSeek tool account has no API key")
	}
	req, err := http.NewRequestWithContext(WithHTTPUpstreamRedirectsDisabled(WithHTTPUpstreamProfile(ctx, HTTPUpstreamProfileOpenAI)), http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return nil, "", err
	}
	if operation == DeepSeekToolFetch {
		// A transport retry must not replay a submitted Fetch below the gateway.
		req.GetBody = nil
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("Accept", accept)
	proxy := ""
	if account.ProxyID != nil && account.Proxy != nil {
		proxy = account.Proxy.URL()
	}
	return req, proxy, nil
}

// A Fetch 404 ends the attempt regardless of the envelope. Only a complete,
// unambiguous target failure says anything about the URL. Never store upstream
// strings in the error used by the public endpoint and model continuation.
type deepSeekFetch404 struct {
	Status  int    `json:"status"`
	Type    string `json:"type"`
	Message string `json:"message"`
}

func (e *deepSeekFetch404) Error() string { return e.Message }

func (e *deepSeekFetch404) targetFailed() bool { return e.Type == "not_found_error" }

func readDeepSeekFetch404(ctx context.Context, body io.Reader) *deepSeekFetch404 {
	unknown := &deepSeekFetch404{http.StatusNotFound, "deepseek_tool_error", "Fetch returned HTTP 404. The outcome is unknown."}
	// A transport pre-read can return valid JSON and an error together. The
	// buffered bytes cannot overrule an unknown dispatch outcome.
	if PersonalDispatchBlocked(ctx) {
		return unknown
	}
	data, err := io.ReadAll(io.LimitReader(body, deepSeekToolErrorLimit+1))
	if err != nil || len(data) > deepSeekToolErrorLimit || !utf8.Valid(data) ||
		(bytes.HasPrefix(bytes.TrimSpace(data), []byte("{")) && !json.Valid(data)) {
		return unknown
	}
	if verifiedRejectionBody(http.StatusNotFound, data) == http.StatusNotFound {
		detail := gjson.GetBytes(data, "error")
		if detail.Get("type").Str == "not_found_error" && strings.TrimSpace(detail.Get("message").Str) == "failed to fetch URL" {
			return &deepSeekFetch404{http.StatusNotFound, "not_found_error", "failed to fetch URL"}
		}
	}
	return &deepSeekFetch404{http.StatusNotFound, "deepseek_tool_error", "Fetch returned HTTP 404."}
}

// ExecuteDeepSeekTool does one supplier operation, never retries it, and never
// bills. The standalone handler and hosted loop settle through RecordUsage.
func (s *OpenAIGatewayService) ExecuteDeepSeekTool(ctx context.Context, account *Account, operation string, body []byte) ([]byte, bool, error) {
	normalized, err := ValidateDeepSeekToolRequest(operation, body)
	if err != nil {
		return nil, false, err
	}
	toolCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	req, proxy, err := s.deepSeekToolEndpoint(toolCtx, account, operation, "application/json", "application/json", normalized)
	if err != nil {
		return nil, false, err
	}
	resp, err := s.httpUpstream.Do(req, proxy, account.ID, account.Concurrency)
	if err != nil {
		return nil, false, errors.New("DeepSeek tool transport failed; operation was not retried")
	}
	defer func() { _ = resp.Body.Close() }()
	if operation == DeepSeekToolFetch && resp.StatusCode == http.StatusNotFound {
		return nil, false, readDeepSeekFetch404(toolCtx, resp.Body)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, deepSeekToolResponseLimit+1))
	if err != nil || len(data) > deepSeekToolResponseLimit {
		return nil, false, errors.New("incomplete or oversized DeepSeek tool response")
	}
	if resp.StatusCode != http.StatusOK {
		return nil, false, fmt.Errorf("DeepSeek tool supplier returned HTTP %d", resp.StatusCode)
	}
	if !gjson.ValidBytes(data) {
		return nil, false, errors.New("invalid DeepSeek tool response")
	}
	return data, deepSeekToolSucceeded(operation, resp.StatusCode, data), nil
}

func validateDeepSeekToolAccount(key *APIKey, account *Account) error {
	if !deepSeekToolCapable(account) || !account.IsSchedulable() || !slices.Contains(account.GroupIDs, *key.GroupID) {
		return errors.New("DeepSeek tool account is disabled, exhausted, or outside this group")
	}
	return nil
}
