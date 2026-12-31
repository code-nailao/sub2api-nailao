package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/google/uuid"
	"github.com/tidwall/gjson"
	"go.uber.org/zap"
)

// Standalone tool endpoints are thin relays: one supplier call per attempt,
// no gateway tool loop. A definitive rejection before anything was relayed
// moves to another tool account; a transport failure after the request was
// sent is never retried, because the supplier may already have done the work.
const (
	deepSeekToolMaxAttempts  = 4
	deepSeekOCRResponseLimit = 64 << 20
	deepSeekToolErrorLimit   = 64 << 10
)

var (
	errDeepSeekToolOutcomeUnknown = errors.New("DeepSeek tool transport failed; operation was not retried")
	errDeepSeekToolIncomplete     = errors.New("incomplete or oversized DeepSeek tool response")
)

// deepSeekToolTimeouts bounds one supplier call; Search and Fetch keep 60 s.
var deepSeekToolTimeouts = map[string]time.Duration{
	DeepSeekToolOCR: 10 * time.Minute,
	DeepSeekToolASR: 5 * time.Minute,
	DeepSeekToolTTS: 15 * time.Minute,
}

func deepSeekToolTimeout(operation string) time.Duration {
	if timeout, ok := deepSeekToolTimeouts[operation]; ok {
		return timeout
	}
	return 60 * time.Second
}

// DeepSeekToolGroupPrice returns the group's configured price for a tool in its
// own unit (per 1,000 calls or pages, per hour, per 10,000 characters); nil
// means the group does not offer the tool.
func DeepSeekToolGroupPrice(group *Group, operation string) *float64 {
	if group == nil {
		return nil
	}
	if group.Platform == PlatformDeepseek && hasToolPricing(group) {
		for _, entry := range group.ModelPricing {
			if entry.BillingMode == deepSeekToolBillingMode && len(entry.Models) == 1 &&
				DeepSeekToolOperationForModelLabel(entry.Models[0]) == operation && deepSeekToolUnit(operation) == entry.ToolUnit {
				return entry.ToolPrice
			}
		}
		return nil // Never resurrect a cleared optional tool from a legacy column.
	}
	cfg := group.DeepSeekTools
	switch operation {
	case DeepSeekToolSearch:
		return group.SearchPricePer1k
	case DeepSeekToolFetch:
		return cfg.FetchPricePer1K
	case DeepSeekToolOCR:
		return cfg.OCRPricePer1KPages
	case DeepSeekToolASR:
		return cfg.ASRPricePerHour
	case DeepSeekToolTTS:
		return cfg.TTSPricePer10KChars
	}
	return nil
}

// setDeepSeekToolUnits records confirmed units of one standalone operation.
func setDeepSeekToolUnits(u *DeepSeekToolUsage, operation string, units int) {
	switch operation {
	case DeepSeekToolSearch:
		u.SearchCount = units
	case DeepSeekToolFetch:
		u.FetchCount = units
	case DeepSeekToolOCR:
		u.OCRPages = units
	case DeepSeekToolASR:
		u.ASRSeconds = units
	case DeepSeekToolTTS:
		u.TTSCharacters = units
	}
}

// deepSeekStandaloneSnapshot adds the operation's own price and supplier cost
// to the Search/Fetch snapshot. Other tools' prices are left out, so a
// Search/Fetch receipt is unchanged.
func deepSeekStandaloneSnapshot(key *APIKey, account *Account, operation string) (*DeepSeekToolUsage, error) {
	u, err := deepSeekToolSnapshot(key, nil)
	if err != nil {
		return nil, err
	}
	price := DeepSeekToolGroupPrice(key.Group, operation)
	if price == nil || !validDeepSeekPrice(*price) {
		return nil, fmt.Errorf("DeepSeek %s is not offered for this group", operation)
	}
	switch operation {
	case DeepSeekToolOCR:
		u.OCRPricePer1KPages = *price
	case DeepSeekToolASR:
		u.ASRPricePerHour = *price
	case DeepSeekToolTTS:
		u.TTSPricePer10KChars = *price
	}
	if account != nil {
		u.setSupplier(account, operation)
	}
	u.Standalone = true
	return u, nil
}

// DeepSeekToolEstimate quotes the default group rate. Admission uses the same
// calculation with the request's frozen override, including an explicit zero.
func DeepSeekToolEstimate(group *Group, req *DeepSeekToolRequest) (float64, bool) {
	var rate *float64
	if group != nil && hasToolPricing(group) {
		rate = &group.RateMultiplier
	}
	return deepSeekToolEstimate(group, req, rate)
}

func deepSeekToolEstimate(group *Group, req *DeepSeekToolRequest, rate *float64) (float64, bool) {
	if req == nil {
		return 0, false
	}
	u, err := deepSeekStandaloneSnapshot(&APIKey{Group: group}, nil, req.Operation)
	if err != nil {
		return 0, false
	}
	u.RateMultiplier = rate
	return u.estimate(req)
}

// Work on a value copy: an estimate is never evidence of billable units.
func (u DeepSeekToolUsage) estimate(req *DeepSeekToolRequest) (float64, bool) {
	if req.EstimateUnits < 0 {
		return 0, false
	}
	setDeepSeekToolUnits(&u, req.Operation, req.EstimateUnits)
	amount := u.Cost()
	return amount, validDeepSeekPrice(amount)
}

// deepSeekToolRejection is an HTTP error answer from the supplier, or a
// request that could not be built, before anything was relayed to the client.
type deepSeekToolRejection struct {
	status  int // 0: never sent
	message string
}

func (e *deepSeekToolRejection) Error() string {
	if e.status == 0 {
		return e.message
	}
	return fmt.Sprintf("DeepSeek tool supplier returned HTTP %d", e.status)
}

// failover reports a refusal that says the supplier did not do the work on this
// account (credentials, balance, rate limit, availability, or an upstream
// without this tool: one account setting enables all five), so another tool
// account may be tried. Fetch 404s are handled separately, never as account
// rejections. Timeouts (408/502/504) leave the outcome unknown.
func (e *deepSeekToolRejection) failover() bool {
	switch e.status {
	case 0, http.StatusUnauthorized, http.StatusPaymentRequired, http.StatusForbidden, http.StatusNotFound, http.StatusMethodNotAllowed,
		http.StatusTooManyRequests, http.StatusInternalServerError, http.StatusServiceUnavailable:
		return true
	}
	return false
}

// inputRejected reports a refusal of the request itself, which another account
// would refuse as well.
func (e *deepSeekToolRejection) inputRejected() bool {
	switch e.status {
	case http.StatusBadRequest, http.StatusRequestEntityTooLarge, http.StatusUnsupportedMediaType, http.StatusUnprocessableEntity:
		return true
	}
	return false
}

// deepSeekToolReply is one supplier answer with HTTP 200.
type deepSeekToolReply struct {
	units         int    // confirmed billable units; 0 is not charged
	body          []byte // JSON to send after settlement (nil once audio streamed)
	contentType   string
	contentLength string // the audio's length, sent only with the audio
	committed     bool   // the status line was written (OCR heartbeat or audio)
	streamed      bool   // the audio itself was written
	clientGone    bool
}

func (r *deepSeekToolReply) commit(w http.ResponseWriter) {
	if r.committed {
		return
	}
	w.Header().Set("Content-Type", r.contentType)
	w.Header().Set("X-Accel-Buffering", "no")
	if r.contentLength != "" {
		w.Header().Set("Content-Length", r.contentLength)
	}
	w.WriteHeader(http.StatusOK)
	r.committed = true
}

// write sends bytes to the client; a vanished client is remembered, not an error.
func (r *deepSeekToolReply) write(w http.ResponseWriter, p []byte) {
	if r.clientGone {
		return
	}
	r.commit(w)
	if _, err := w.Write(p); err != nil {
		r.clientGone = true
		return
	}
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
}

// WriteDeepSeekToolError writes the error shape shared by all tool endpoints.
func WriteDeepSeekToolError(w http.ResponseWriter, status int, typ, message, requestID string, noRetry bool) {
	body := map[string]string{"type": typ, "message": message}
	if requestID != "" {
		body["request_id"] = requestID
	}
	data, _ := json.Marshal(map[string]any{"error": body})
	if noRetry {
		// OpenAI SDKs retry 408, 409, 429 and 5xx on their own.
		w.Header().Set("x-should-retry", "false")
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

// ServeDeepSeekTool runs one validated standalone tool request for key and
// writes the response. meta carries the request details for the usage row.
//
// The estimate is reserved first and released exactly once when this returns,
// after settlement. Only units confirmed by a successful supplier answer are
// charged, at the rate frozen before the first attempt. The returned error is a billing
// admission failure, returned before anything is written, for the caller to map.
func (s *OpenAIGatewayService) ServeDeepSeekTool(ctx context.Context, w http.ResponseWriter, key *APIKey, req *DeepSeekToolRequest, meta OpenAIRecordUsageInput) error {
	if err := s.checkDeepSeekToolsEnabled(key); err != nil {
		WriteDeepSeekToolError(w, http.StatusServiceUnavailable, "deepseek_tool_error", err.Error(), "", false)
		return nil
	}
	quote, err := deepSeekStandaloneSnapshot(key, nil, req.Operation)
	if err != nil {
		WriteDeepSeekToolError(w, http.StatusForbidden, "deepseek_tool_error", err.Error(), "", false)
		return nil
	}
	quote.RateMultiplier = s.deepSeekToolRate(ctx, key)
	meta.deepSeekToolQuote = quote
	estimate, offered := quote.estimate(req)
	if !offered {
		WriteDeepSeekToolError(w, http.StatusForbidden, "deepseek_tool_error", "DeepSeek "+req.Operation+" is not offered for this group", "", false)
		return nil
	}
	if key.User == nil || key.User.Balance < estimate || (key.Quota > 0 && key.Quota-key.QuotaUsed < estimate) {
		WriteDeepSeekToolError(w, http.StatusPaymentRequired, "deepseek_tool_error", "insufficient balance or API key quota for tool operation", "", false)
		return nil
	}
	if s.billingCacheService != nil {
		reservation, err := s.billingCacheService.ReserveFixedCharge(ctx, key.User, key, key.Group, nil, estimate)
		if err != nil {
			return err
		}
		// Released after settlement, or when no supplier answer is billed.
		defer reservation.HandlerDone()
		ctx = WithInflightReservation(ctx, reservation)
	}
	excluded := map[int64]struct{}{}
	var last *deepSeekToolRejection
	for attempt := 0; attempt < deepSeekToolMaxAttempts; attempt++ {
		account, rejection, done, err := s.attemptDeepSeekToolOnNextAccount(ctx, w, key, req, meta, excluded)
		if err != nil {
			if last == nil {
				WriteDeepSeekToolError(w, http.StatusServiceUnavailable, "deepseek_tool_error", err.Error(), "", false)
				return nil
			}
			break
		}
		if done {
			return nil
		}
		// Nothing was relayed or charged; another account may serve the request.
		excluded[account.ID] = struct{}{}
		last = rejection
		logger.L().Warn("deepseek tools: supplier refused, trying another tool account",
			zap.String("operation", req.Operation), zap.Int64("account_id", account.ID), zap.Int("upstream_status", rejection.status))
	}
	status := http.StatusBadGateway
	if last.status == http.StatusTooManyRequests {
		status = http.StatusTooManyRequests
	}
	WriteDeepSeekToolError(w, status, "deepseek_tool_error", last.Error(), "", false)
	return nil
}

// attemptDeepSeekToolOnNextAccount selects an account not yet excluded and
// makes one attempt on it; the account slot is released when it returns.
func (s *OpenAIGatewayService) attemptDeepSeekToolOnNextAccount(ctx context.Context, w http.ResponseWriter, key *APIKey, req *DeepSeekToolRequest, meta OpenAIRecordUsageInput, excluded map[int64]struct{}) (*Account, *deepSeekToolRejection, bool, error) {
	account, release, err := s.selectDeepSeekToolAccount(ctx, key, excluded)
	if err != nil {
		return nil, nil, false, err
	}
	defer release()
	rejection, done := s.attemptDeepSeekTool(ctx, w, key, req, meta, account)
	return account, rejection, done, nil
}

// attemptDeepSeekTool makes one supplier call on account and finishes the
// request, unless the supplier refused in a way another account may not
// (done=false): then nothing was written and nothing is charged.
func (s *OpenAIGatewayService) attemptDeepSeekTool(ctx context.Context, w http.ResponseWriter, key *APIKey, req *DeepSeekToolRequest, meta OpenAIRecordUsageInput, account *Account) (*deepSeekToolRejection, bool) {
	started := time.Now()
	// The customer quote belongs to the request. A retry can change only
	// the supplier and its procurement terms.
	usage := *meta.deepSeekToolQuote
	usage.setSupplier(account, req.Operation)
	result := &OpenAIForwardResult{RequestID: "deepseek-tools:" + uuid.NewString(), Model: "deepseek-tools-" + req.Operation, DeepSeekTools: &usage}
	input := meta
	input.Result, input.APIKey, input.User, input.Account = result, key, key.User, account
	input.UpstreamEndpoint = "/v1/tools/" + req.Operation
	input.RequestPayloadHash = HashUsageRequestPayload(req.Body)
	input.QuotaPlatform = PlatformDeepseek
	// A pending journal entry that is never completed settles as nothing after
	// its deadline, which outlives the longest supplier call.
	window := deepSeekToolTimeout(req.Operation)
	if window < deepSeekRequestTimeout {
		window = deepSeekRequestTimeout
	}
	deadline := time.Now().Add(window + time.Minute)
	if err := s.beginDeepSeekToolUsageUntil(ctx, &input, deadline); err != nil {
		WriteDeepSeekToolError(w, http.StatusServiceUnavailable, "deepseek_tool_error", "tool billing journal unavailable", "", false)
		return nil, true
	}
	w.Header().Set("X-Sources-Request-Id", result.RequestID)
	reply, err := s.relayDeepSeekTool(ctx, w, account, req)
	if err != nil {
		var fetchFailure *deepSeekFetch404
		if errors.As(err, &fetchFailure) {
			WriteDeepSeekToolError(w, fetchFailure.Status, fetchFailure.Type, fetchFailure.Message, "", true)
			return nil, true
		}
		var rejection *deepSeekToolRejection
		if errors.As(err, &rejection) {
			if rejection.failover() {
				return rejection, false
			}
			if rejection.inputRejected() {
				msg := "the tool provider rejected the request"
				if rejection.message != "" {
					msg += ": " + truncateString(rejection.message, 256)
				}
				status := http.StatusBadRequest
				if req.Operation == DeepSeekToolSearch && rejection.status == http.StatusRequestEntityTooLarge {
					status = http.StatusRequestEntityTooLarge
				}
				WriteDeepSeekToolError(w, status, "invalid_request_error", msg, "", false)
				return nil, true
			}
		}
		s.failDeepSeekTool(w, reply, err, result.RequestID)
		return nil, true
	}
	units := reply.units
	if req.MaxUnits > 0 {
		units = min(units, req.MaxUnits)
	}
	setDeepSeekToolUnits(&usage, req.Operation, units)
	result.Duration = time.Since(started)
	// Settle before returning a buffered result. A disconnect cannot cancel
	// accounting for an already completed supplier operation.
	billingCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	if err = s.RecordUsage(billingCtx, &input); err != nil {
		logger.L().Error("deepseek tools: usage settlement pending", zap.String("request_id", result.RequestID), zap.String("operation", req.Operation), zap.Error(err))
		if reply.streamed {
			// The audio is out. Recovery settles the usage only if its checkpoint
			// was saved; if saving failed, nothing is charged for it.
			logger.L().Error("deepseek tools: audio delivered without confirmed billing", zap.String("request_id", result.RequestID), zap.Int("units", reply.units))
			return nil, true
		}
		message := "Tool completed but billing could not be confirmed; do not automatically retry."
		if reply.committed {
			reply.write(w, deepSeekToolErrorBody("tool_billing_pending", message, result.RequestID))
		} else {
			WriteDeepSeekToolError(w, http.StatusUnprocessableEntity, "tool_billing_pending", message, result.RequestID, true)
		}
		return nil, true
	}
	if reply.streamed {
		return nil, true
	}
	if reply.committed {
		reply.write(w, reply.body)
		return nil, true
	}
	w.Header().Set("Content-Type", reply.contentType)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(reply.body)
	return nil, true
}

func deepSeekToolErrorBody(typ, message, requestID string) []byte {
	data, _ := json.Marshal(map[string]any{"error": map[string]string{"type": typ, "message": message, "request_id": requestID}})
	return data
}

// failDeepSeekTool reports a failed or unknown supplier outcome. Nothing is
// charged; the client is told not to replay the paid request automatically.
func (s *OpenAIGatewayService) failDeepSeekTool(w http.ResponseWriter, reply *deepSeekToolReply, err error, requestID string) {
	message := err.Error()
	var rejection *deepSeekToolRejection
	if errors.As(err, &rejection) && rejection.message != "" {
		message += ": " + truncateString(rejection.message, 256)
	}
	switch {
	case reply != nil && reply.streamed:
		// Audio was already sent and cannot be withdrawn; the response ends here.
		logger.L().Warn("deepseek tools: audio stream interrupted", zap.String("request_id", requestID), zap.Error(err))
	case reply != nil && reply.committed:
		reply.write(w, deepSeekToolErrorBody("deepseek_tool_error", message, requestID))
	default:
		// A lost connection, a timeout, or an unreadable success response
		// may follow completed, metered work.
		maybeDone := rejection == nil || rejection.status == http.StatusRequestTimeout ||
			rejection.status == http.StatusBadGateway || rejection.status == http.StatusGatewayTimeout
		WriteDeepSeekToolError(w, http.StatusBadGateway, "deepseek_tool_error", message, requestID, maybeDone)
	}
}

// relayDeepSeekTool makes the supplier call. OCR and ASR keep running after a
// client disconnect so confirmed work is billed; TTS stops with the client.
func (s *OpenAIGatewayService) relayDeepSeekTool(ctx context.Context, w http.ResponseWriter, account *Account, req *DeepSeekToolRequest) (*deepSeekToolReply, error) {
	upstreamCtx := ctx
	if req.Operation == DeepSeekToolOCR || req.Operation == DeepSeekToolASR {
		upstreamCtx = context.WithoutCancel(ctx)
	}
	upstreamCtx, cancel := context.WithTimeout(upstreamCtx, deepSeekToolTimeout(req.Operation))
	defer cancel()
	accept := "application/json"
	if req.Operation == DeepSeekToolTTS {
		accept = "audio/wav, audio/pcm, application/octet-stream, application/json"
	}
	httpReq, proxy, err := s.deepSeekToolEndpoint(upstreamCtx, account, req.Operation, req.ContentType, accept, req.Body)
	if err != nil {
		return nil, &deepSeekToolRejection{message: err.Error()}
	}
	if req.isImageSearch() {
		httpReq.GetBody = nil // never replay a submitted image through the transport
	}
	resp, err := s.httpUpstream.Do(httpReq, proxy, account.ID, account.Concurrency)
	if err != nil {
		return nil, errDeepSeekToolOutcomeUnknown
	}
	defer func() { _ = resp.Body.Close() }()
	if req.Operation == DeepSeekToolFetch && resp.StatusCode == http.StatusNotFound {
		failure := readDeepSeekFetch404(upstreamCtx, resp.Body)
		if req.OnFetch404 != nil {
			req.OnFetch404(resp.StatusCode, failure.targetFailed())
		}
		return nil, failure
	}
	if resp.StatusCode != http.StatusOK {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, deepSeekToolErrorLimit))
		if req.isImageSearch() {
			// A 5xx cannot establish whether the provider processed the image.
			if resp.StatusCode >= http.StatusInternalServerError {
				return nil, errDeepSeekToolOutcomeUnknown
			}
			// Supplier diagnostics can echo signed URLs and raw image bytes.
			return nil, &deepSeekToolRejection{status: resp.StatusCode}
		}
		return nil, &deepSeekToolRejection{status: resp.StatusCode, message: sanitizeUpstreamErrorMessage(extractUpstreamErrorMessage(data))}
	}
	switch req.Operation {
	case DeepSeekToolOCR:
		return relayDeepSeekOCR(w, resp.Body)
	case DeepSeekToolTTS:
		return relayDeepSeekTTS(ctx, upstreamCtx, cancel, w, resp, req.EstimateUnits)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, deepSeekToolResponseLimit+1))
	if err != nil || len(data) > deepSeekToolResponseLimit {
		return nil, errDeepSeekToolIncomplete
	}
	if !gjson.ValidBytes(data) {
		return nil, errors.New("invalid DeepSeek tool response")
	}
	reply := &deepSeekToolReply{body: data, contentType: "application/json"}
	if req.isImageSearch() {
		reply.units, err = deepSeekImageSearchUnits(req.searchType, data)
		if err != nil {
			return nil, err
		}
		return reply, nil
	}
	switch req.Operation {
	case DeepSeekToolASR:
		reply.units = deepSeekASRBillableSeconds(data)
	default:
		if deepSeekToolSucceeded(req.Operation, resp.StatusCode, data) {
			reply.units = 1
		}
	}
	return reply, nil
}

// relayDeepSeekOCR forwards the whitespace the supplier sends while it works,
// so the client connection stays alive, and buffers the JSON result for
// settlement before it is sent.
func relayDeepSeekOCR(w http.ResponseWriter, body io.Reader) (*deepSeekToolReply, error) {
	reply := &deepSeekToolReply{contentType: "application/json"}
	buf := make([]byte, 32<<10)
	var data []byte
	for {
		n, err := body.Read(buf)
		chunk := buf[:n]
		if len(data) == 0 && n > 0 {
			i := 0
			for i < n && (chunk[i] == ' ' || chunk[i] == '\n' || chunk[i] == '\r' || chunk[i] == '\t') {
				i++
			}
			if i > 0 {
				reply.write(w, chunk[:i])
			}
			chunk = chunk[i:]
		}
		if len(data)+len(chunk) > deepSeekOCRResponseLimit {
			return reply, errDeepSeekToolIncomplete
		}
		data = append(data, chunk...)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return reply, errDeepSeekToolIncomplete
		}
	}
	if !gjson.ValidBytes(data) {
		return reply, errors.New("invalid DeepSeek tool response")
	}
	reply.body = data
	reply.units = deepSeekOCRBillablePages(data)
	return reply, nil
}

// deepSeekOCRBillablePages is page_count of a result with at least one page;
// an error envelope or an empty result is not charged.
func deepSeekOCRBillablePages(data []byte) int {
	if gjson.GetBytes(data, "error").Exists() {
		return 0
	}
	count, pages := gjson.GetBytes(data, "page_count"), gjson.GetBytes(data, "pages")
	if count.Type != gjson.Number || count.Int() < 1 || float64(count.Int()) != count.Float() || !pages.IsArray() || len(pages.Array()) == 0 {
		return 0
	}
	// The supplier accepts at most this many pages; never charge more.
	return int(min(count.Int(), deepSeekOCRMaxPages))
}

// deepSeekASRBillableSeconds is duration_ms rounded up to whole seconds for a
// recognition result. Audio is charged by its length, so silence (an empty
// text) is charged as well; a result without a text string is not a result.
// The duration the client's file declared is not trusted here; the request's
// size-derived bound caps an absurd answer.
func deepSeekASRBillableSeconds(data []byte) int {
	if gjson.GetBytes(data, "error").Exists() {
		return 0
	}
	text, duration := gjson.GetBytes(data, "text"), gjson.GetBytes(data, "duration_ms")
	if text.Type != gjson.String || duration.Type != gjson.Number || duration.Float() <= 0 || math.IsInf(duration.Float(), 0) {
		return 0
	}
	return int(min(math.Ceil(duration.Float()/1000), math.MaxInt32))
}

// relayDeepSeekTTS streams the audio through. The request's billable
// characters are charged once the supplier has started sending audio and the
// stream ended, the client left, or the gateway's own deadline ended it (a
// client that reads slowly must not get the audio for free). A JSON answer, an
// empty answer or an audio stream the supplier cuts short is not charged.
func relayDeepSeekTTS(ctx, upstreamCtx context.Context, cancel context.CancelFunc, w http.ResponseWriter, resp *http.Response, characters int) (*deepSeekToolReply, error) {
	contentType := strings.TrimSpace(resp.Header.Get("Content-Type"))
	mediaType, _, _ := mime.ParseMediaType(contentType)
	if mediaType == "application/json" || strings.HasSuffix(mediaType, "+json") || strings.HasPrefix(mediaType, "text/") {
		data, err := io.ReadAll(io.LimitReader(resp.Body, deepSeekToolErrorLimit+1))
		if err != nil || len(data) > deepSeekToolErrorLimit {
			return nil, errDeepSeekToolIncomplete
		}
		if !gjson.ValidBytes(data) {
			return nil, errors.New("invalid DeepSeek tool response")
		}
		return &deepSeekToolReply{body: data, contentType: "application/json"}, nil
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	reply := &deepSeekToolReply{contentType: contentType, contentLength: resp.Header.Get("Content-Length")}
	buf := make([]byte, 32<<10)
	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			reply.streamed = true
			reply.write(w, buf[:n])
			if reply.clientGone {
				cancel()
				break
			}
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			if ctx.Err() != nil {
				reply.clientGone = true
				break
			}
			if reply.streamed && errors.Is(upstreamCtx.Err(), context.DeadlineExceeded) {
				logger.L().Warn("deepseek tools: tts stream reached the gateway deadline; the input is charged")
				break
			}
			return reply, errors.New("DeepSeek TTS audio was interrupted by the provider")
		}
	}
	if !reply.streamed {
		return nil, errors.New("DeepSeek TTS returned no audio")
	}
	reply.units = characters
	return reply, nil
}
