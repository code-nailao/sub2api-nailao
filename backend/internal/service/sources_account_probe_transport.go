package service

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// AccountProbeObservation contains no upstream diagnostics. Output is populated
// only after an unambiguous completion; never grade a prefix of a failed stream.
type AccountProbeObservation struct {
	Usage        *ProbeUsage
	Format       string
	Model        string
	Output       string
	FirstTokenMS *int64
	DurationMS   int64
	ErrorCode    string
	// A fixed diagnostic code, never provider-controlled text or IDs.
	detail string
	// Internal to the meter transaction. Never part of the administration API.
	receiptDigest []byte
}

const (
	// Leave time for final persistence before stale-claim recovery at two
	// minutes. Some valid reasoning responses take longer than a minute.
	probeTransportTimeout = 90 * time.Second
	probeMaxStreamBytes   = 1 << 20
	probeMaxOutputRunes   = 2048
	probeMaxTokens        = 2048
)

var (
	probeTransportModel = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._:/-]{0,119}$`)
	probeNonTextModel   = regexp.MustCompile(`(?i)(^|[._:/-])(images?|imagine|dall-?e|audio|speech|tts|stt|whisper|transcribe|realtime|voice|video|sora|veo|seedance|embeddings?|moderation|search|tools?)([._:/-]|$)`)
	probeReasoningTag   = regexp.MustCompile(`(?i)</?(think|thinking|reasoning|analysis)\b`)
)

func probeTextModel(model string) bool {
	return probeTransportModel.MatchString(model) && capabilityModelAllowed(model) &&
		!isCodexDedicatedMediaModel(model) && !isGrokVideoGenerationModel(model) &&
		!probeNonTextModel.MatchString(model) && sanitizeErrorMessage(model) == model
}

func probePlainText(text string) bool {
	return utf8.ValidString(text) && !strings.ContainsFunc(text, func(r rune) bool {
		return unicode.In(r, unicode.Bidi_Control) ||
			(unicode.IsControl(r) && r != '\t' && r != '\r' && r != '\n')
	})
}

// ObserveOpenAIAccount submits at most one synthetic text question. Unlike
// TestAccountConnection, it must not discover models, repair credentials,
// refresh usage, rate-limit the account, log supplier errors or retry.
func (s *AccountTestService) ObserveOpenAIAccount(ctx context.Context, account *Account, model, prompt string) (obs AccountProbeObservation) {
	started := time.Now()
	possiblySent := false
	defer func() {
		obs.DurationMS = time.Since(started).Milliseconds()
		if !possiblySent && (obs.ErrorCode == "canceled" || obs.ErrorCode == "timeout" || obs.ErrorCode == "transport_error") {
			obs.detail = "not_sent"
		}
	}()

	if account == nil || !account.IsOpenAI() || account.IsSyntheticUITest() || (account.Status != "" && !account.IsActive()) ||
		(!account.IsOpenAIOAuthLike() && !account.IsOpenAIApiKey()) {
		obs.ErrorCode = "unsupported_account"
		return
	}
	// Model and header helpers cache parsed configuration on the receiver.
	snapshot := *account
	account = &snapshot
	model, prompt = strings.TrimSpace(model), strings.TrimSpace(prompt)
	if prompt == "" || utf8.RuneCountInString(prompt) > 4000 || !probePlainText(prompt) {
		obs.ErrorCode = "invalid_prompt"
		return
	}
	if !probeTextModel(model) || !account.IsModelSupported(model) ||
		!account.SupportsOpenAIEndpointCapability(OpenAIEndpointCapabilityChatCompletions) {
		obs.ErrorCode = "unsupported_model"
		return
	}
	// Use the outbound model, never an untrusted model echo from the stream.
	actual := resolveOpenAIAccountUpstreamModelForRequest(account, model, false)
	if !probeTextModel(actual) {
		obs.ErrorCode = "unsupported_model"
		return
	}
	obs.Model = actual
	if s == nil || s.httpUpstream == nil || (account.IsShadow() && s.accountRepo == nil) ||
		(account.ProxyID != nil && (account.Proxy == nil || account.Proxy.ID != *account.ProxyID)) {
		obs.ErrorCode = "invalid_configuration"
		return
	}
	ctx, cancel := context.WithDeadline(withoutHeaderOverrideRequestScope(ctx), started.Add(probeTransportTimeout))
	defer cancel()
	ctx = WithHTTPUpstreamRedirectsDisabled(ctx)
	if err := ctx.Err(); err != nil {
		obs.ErrorCode = probeTransportError(ctx, err, "canceled")
		return
	}
	target, err := s.resolveOpenAITextTestTarget(ctx, account)
	if err != nil {
		obs.ErrorCode = probeTransportError(ctx, err, "invalid_configuration")
		return
	}
	credentials := *target.credentials
	target.credentials = &credentials
	if credentials.IsSyntheticUITest() || (account.IsShadow() &&
		(credentials.ID != *account.ParentAccountID || !credentials.IsCredentialUsableForShadow())) {
		obs.ErrorCode = "unsupported_account"
		return
	}
	// The ordinary Agent Identity builder can provision a missing task. Only
	// signing with an already-provisioned task is read-only.
	if credentials.IsOpenAIAgentIdentity() {
		if strings.TrimSpace(credentials.GetCredential("task_id")) == "" {
			obs.ErrorCode = "invalid_configuration"
			return
		}
	} else if strings.TrimSpace(target.authToken) == "" {
		obs.ErrorCode = "invalid_configuration"
		return
	}

	req, format, err := s.newProbeTextRequest(ctx, target, actual, prompt)
	obs.Format = format
	if err != nil || ctx.Err() != nil {
		obs.ErrorCode = probeTransportError(ctx, err, "invalid_configuration")
		return
	}

	req.GetBody = nil // Never replay a consumed POST, including on HTTP/2.
	if getHeaderRaw(req.Header, "accept") == "" {
		req.Header.Set("Accept", "text/event-stream")
	}
	if err := ctx.Err(); err != nil {
		obs.ErrorCode = probeTransportError(ctx, err, "canceled")
		return
	}
	req, delivery := traceHTTPUpstreamDelivery(req)
	possiblySent = true
	resp, err := s.doOpenAIAccountTestUpstream(req, resolveAccountProxyURL(account), account, true)
	// A failed preflight or dial cannot incur a charge. Never infer this
	// from elapsed time, silence, or a failed write on an acquired connection.
	if resp == nil && err != nil && !delivery.possiblySent.Load() && openAIUpstreamAttemptDefinitelyUnsent(delivery, err) {
		possiblySent = false
	}
	if resp != nil && resp.Body != nil {
		defer func() { _ = resp.Body.Close() }()
	}
	// A known HTTP refusal wins over a concurrent caller cancellation.
	if resp != nil && resp.StatusCode >= 400 && resp.StatusCode <= 599 {
		obs.ErrorCode = "upstream_" + strconv.Itoa(resp.StatusCode)
		return
	}
	if err != nil || resp == nil || ctx.Err() != nil {
		obs.ErrorCode = probeTransportError(ctx, err, "transport_error")
		return
	}
	obs.readProbeResponse(ctx, started, target, req, resp)
	if obs.ErrorCode == "" && obs.Usage.valid() && obs.Output != "" {
		obs.receiptDigest = probeReceiptDigest(account, resp.Header, target.authToken)
	}
	return
}

func (s *AccountTestService) newProbeTextRequest(ctx context.Context, target openAITextTestTarget, model, prompt string) (*http.Request, string, error) {
	if target.chat {
		payload := createOpenAIChatCompletionsTestPayload(model, prompt)
		payload["store"] = false
		payload["max_completion_tokens"] = probeMaxTokens
		req, err := newOpenAIChatTestRequest(ctx, nil, target, payload)
		return req, "chat", err
	}
	format := "responses"
	if target.credentials.IsOpenAIOAuthLike() {
		format = "codex"
	}
	payload := createOpenAITestPayloadWithPrompt(model, target.credentials.IsOpenAIOAuthLike(), prompt)
	payload["store"] = false
	payload["max_output_tokens"] = probeMaxTokens
	// Codex requires instructions, but the CLI's coding and tool-use
	// template would change the question and add unrelated input cost.
	payload["instructions"] = "Answer the question in plain text without using tools."
	req, err := s.newOpenAIResponsesTestRequest(ctx, target, payload)
	return req, format, err
}

func (obs *AccountProbeObservation) readProbeResponse(ctx context.Context, started time.Time, target openAITextTestTarget, req *http.Request, resp *http.Response) {
	if resp.StatusCode != http.StatusOK {
		obs.ErrorCode = "invalid_response"
		if resp.StatusCode >= 100 && resp.StatusCode <= 599 {
			obs.ErrorCode = "upstream_" + strconv.Itoa(resp.StatusCode)
		}
		return
	}
	mediaType, _, _ := strings.Cut(resp.Header.Get("Content-Type"), ";")
	if resp.Body == nil || (mediaType != "" && !strings.EqualFold(strings.TrimSpace(mediaType), "text/event-stream")) {
		obs.ErrorCode = "invalid_response"
		obs.detail = "unexpected_content_type"
		return
	}
	stream := probeTextStream{started: started, chat: target.chat}
	obs.ErrorCode = stream.read(ctx, resp.Body)
	obs.FirstTokenMS = stream.first
	obs.detail = stream.detail
	if stream.conflictStage != "" {
		slog.DebugContext(ctx, "account probe output conflict", "stage", stream.conflictStage, "frame", stream.frameNumber)
	}
	if obs.ErrorCode != "" {
		return
	}
	answer, visible := stream.visibleText(true)
	switch {
	case !visible:
		obs.ErrorCode = "unsafe_output"
	case !probeHasVisibleText(answer):
		obs.ErrorCode = "empty_output"
	case !safeProbeAnswer(answer, target, req):
		obs.ErrorCode = "unsafe_output"
	default:
		obs.Output = answer
		// Parsing a complete answer and parsing its meter are independent.
		// Never publish a partial count when the stream failed to terminate.
		obs.Usage = stream.usage
		if obs.FirstTokenMS == nil {
			ms := time.Since(started).Milliseconds()
			obs.FirstTokenMS = &ms
		}
	}
}

func probeTransportError(ctx context.Context, err error, fallback string) string {
	var networkError net.Error
	switch {
	case ctx.Err() == context.Canceled || errors.Is(err, context.Canceled):
		return "canceled"
	case ctx.Err() == context.DeadlineExceeded || errors.Is(err, context.DeadlineExceeded) ||
		(errors.As(err, &networkError) && networkError.Timeout()):
		return "timeout"
	default:
		return fallback
	}
}

// Fail closed on credential echoes rather than changing text before grading.
func safeProbeAnswer(text string, target openAITextTestTarget, req *http.Request) bool {
	if !probePlainText(text) || probeReasoningTag.MatchString(text) || sanitizeErrorMessage(text) != text ||
		contentModerationBearerPattern.MatchString(text) || contentModerationKeyValueSecretPattern.MatchString(text) {
		return false
	}
	_, auth, _ := strings.Cut(req.Header.Get("Authorization"), " ")
	for _, value := range []string{target.authToken, auth, target.credentials.GetChatGPTAccountID(),
		target.credentials.GetCredential("task_id"), target.credentials.GetCredential("agent_runtime_id")} {
		if value = strings.TrimSpace(value); value != "" && strings.Contains(text, value) {
			return false
		}
	}
	return true
}
