package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/shopspring/decimal"
)

const (
	easyPayV2CreatePath = "/api/pay/create"
	easyPayV2QueryPath  = "/api/pay/query"
	easyPayV2SubmitPath = "/api/pay/submit"
)

// Order evidence namespaces use the original configured base. Require the
// gateway root so V1 and V2 on the same merchant share trade deduplication.
func easyPayV2RootURL(base string) bool {
	u, err := url.Parse(strings.TrimSpace(base))
	return err == nil && u.Host != "" && (u.EscapedPath() == "" || u.EscapedPath() == "/") &&
		!u.ForceQuery && u.RawQuery == "" && u.Fragment == "" && u.RawFragment == ""
}

func (e *EasyPay) signedV2Form(path string, params map[string]string) (*url.URL, url.Values, error) {
	endpoint, err := validatedEasyPayAPIBase(e.apiBase())
	if err != nil {
		return nil, nil, err
	}
	endpoint.Path = strings.TrimRight(endpoint.Path, "/") + path
	params["pid"] = e.config["pid"]
	if err := e.v2.sign(params, time.Now()); err != nil {
		return nil, nil, err
	}
	form := url.Values{}
	for k, v := range params {
		form.Set(k, v)
	}
	return endpoint, form, nil
}

// signedV2Request sends a signed form and returns only verified success fields.
func (e *EasyPay) signedV2Request(ctx context.Context, path string, params map[string]string) (map[string]string, map[string]json.RawMessage, error) {
	endpoint, form, err := e.signedV2Form(path, params)
	if err != nil {
		return nil, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.String(), strings.NewReader(form.Encode()))
	if err != nil {
		return nil, nil, errors.New("invalid easypay V2 endpoint")
	}
	req.GetBody = nil // Never let a transport replay a possibly delivered submission.
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	client := http.Client{Timeout: easypayHTTPTimeout}
	if e.httpClient != nil {
		client = *e.httpClient
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	//nolint:gosec // Only administrators configure the provider base, the URL requires TLS outside an isolated loopback fixture, and redirects are forbidden.
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		return nil, nil, errors.New("easypay V2 transport unavailable")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, nil, fmt.Errorf("easypay V2 HTTP status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxEasypayResponseSize+1))
	if err != nil || len(body) > maxEasypayResponseSize {
		return nil, nil, errEasyPayV2Response
	}
	values, fields, err := easyPayV2ResponseParams(body, path == easyPayV2CreatePath)
	if err != nil {
		return nil, nil, err
	}
	code, ok := easyPayV2Integer(values, fields, "code")
	if !ok {
		return nil, nil, errEasyPayV2Response
	}
	if code != 0 {
		// The gateway may omit signatures on failures. The code is useful for
		// diagnostics only: it cannot confirm payment or prove creation failed.
		return nil, nil, easyPayV2GatewayFailure(code, values["msg"])
	}
	if err := e.v2.verify(values, time.Now()); err != nil {
		return nil, nil, err
	}
	return values, fields, nil
}

func easyPayV2GatewayFailure(code int, message string) error {
	// Only emit fixed diagnostic text. Even a short, printable gateway message
	// can contain a credential or a URL with a token.
	detail := "request failed"
	switch message {
	case "订单号不存在":
		detail = "order lookup reported not found"
	case "系统异常无法完成付款":
		detail = "gateway reported a payment system error"
	}
	return fmt.Errorf("easypay V2 gateway error (code %d): %s", code, detail)
}

func (e *EasyPay) createV2Payment(ctx context.Context, req payment.CreatePaymentRequest) (*payment.CreatePaymentResponse, error) {
	amount, err := easyPayV2Amount(req.Amount)
	methodType := e.upstreamPaymentType(req.PaymentType)
	if err != nil || !easyPayV2Identity(req.OrderID) || !easyPayV2Identity(methodType) {
		return nil, errors.New("invalid easypay V2 creation parameters")
	}
	notifyURL, returnURL := e.resolveURLs(req)
	params := map[string]string{
		"type": methodType, "out_trade_no": req.OrderID, "notify_url": notifyURL,
		"return_url": returnURL, "name": req.Subject, "money": amount.StringFixed(2),
		// The local quote already sets the final customer charge.
		"fee_mode": "0",
	}
	if channel := e.resolveCID(methodType); channel != "" {
		params["channel_id"] = channel
	}
	mode := e.config["paymentMode"]
	if mode == "redirect" {
		return e.createV2RedirectPayment(ctx, params)
	}
	method, device := "web", "pc"
	if mode == paymentModePopup {
		method = "jump"
	}
	if req.IsMobile {
		device = deviceMobile
	}
	params["method"], params["device"], params["clientip"] = method, device, req.ClientIP
	values, fields, err := e.signedV2Request(ctx, easyPayV2CreatePath, params)
	if err != nil {
		return nil, fmt.Errorf("%w: easypay V2 create: %v", payment.ErrPaymentOutcomeUnknown, err)
	}
	if !easyPayV2OptionalMatch(values, fields, "pid", e.config["pid"]) ||
		!easyPayV2OptionalMatch(values, fields, "out_trade_no", req.OrderID) ||
		!easyPayV2String(fields, "trade_no") || !easyPayV2Identity(values["trade_no"]) ||
		!easyPayV2String(fields, "pay_type") || !easyPayV2String(fields, "pay_info") ||
		method == "jump" && values["pay_type"] != "jump" {
		return nil, easyPayV2UnknownCreate()
	}
	result := &payment.CreatePaymentResponse{TradeNo: values["trade_no"], Currency: payment.DefaultPaymentCurrency}
	switch values["pay_type"] {
	case "qrcode":
		result.QRCode = easyPayV2CheckoutReference(e.apiBase(), values["pay_info"], true)
	case "jump", "urlscheme":
		result.PayURL = easyPayV2CheckoutReference(e.apiBase(), values["pay_info"], false)
	}
	if result.QRCode == "" && result.PayURL == "" {
		// Never retry a successful creation because its payment instruction is
		// malformed, unsafe or not understood by this checkout.
		return nil, easyPayV2UnknownCreate()
	}
	return result, nil
}

// In redirect mode the browser submits to the hosted checkout. A link alone
// does not establish a gateway order or a payment receipt.
func (e *EasyPay) createV2RedirectPayment(ctx context.Context, params map[string]string) (*payment.CreatePaymentResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	endpoint, form, err := e.signedV2Form(easyPayV2SubmitPath, params)
	if err != nil {
		return nil, err
	}
	endpoint.RawQuery = form.Encode()
	return &payment.CreatePaymentResponse{PayURL: endpoint.String(), Currency: payment.DefaultPaymentCurrency}, nil
}

func easyPayV2UnknownCreate() error {
	return fmt.Errorf("%w: invalid easypay V2 checkout response", payment.ErrPaymentOutcomeUnknown)
}

func easyPayV2CheckoutReference(base, ref string, qr bool) string {
	if ref == "" || strings.TrimSpace(ref) != ref || strings.ContainsAny(ref, "\\<>") || strings.ContainsFunc(ref, unicode.IsControl) {
		return ""
	}
	if strings.HasPrefix(ref, "/") && !strings.HasPrefix(ref, "//") {
		ref = resolveEasyPayReturnedRef(base, ref)
	}
	u, err := url.Parse(ref)
	if err != nil || u.User != nil {
		return ""
	}
	switch u.Scheme {
	case "https", "alipays", "weixin", "wxp":
		if u.Hostname() != "" {
			return ref
		}
	case "http":
		gateway, err := validatedEasyPayAPIBase(base)
		if err == nil && gateway.Scheme == "http" && u.Host == gateway.Host {
			return ref
		}
	case "":
		// A QR can contain an opaque token rather than a URL.
		if qr && u.Host == "" && !strings.HasPrefix(ref, "/") {
			return ref
		}
	}
	return ""
}

func (e *EasyPay) queryV2Order(ctx context.Context, outTradeNo string) (*payment.QueryOrderResponse, error) {
	if !easyPayV2Identity(outTradeNo) {
		return nil, errors.New("easypay V2 query requires a merchant order ID")
	}
	values, fields, err := e.signedV2Request(ctx, easyPayV2QueryPath, map[string]string{"out_trade_no": outTradeNo})
	if err != nil {
		return nil, err
	}
	for _, field := range []string{"out_trade_no", "trade_no", "pid", "type"} {
		if !easyPayV2Scalar(fields, field) || !easyPayV2Identity(values[field]) {
			return nil, errEasyPayV2Response
		}
	}
	if values["out_trade_no"] != outTradeNo || values["pid"] != e.config["pid"] || !easyPayV2Currency(values, fields) {
		return nil, errors.New("easypay V2 query identity mismatch")
	}
	status, ok := easyPayV2Integer(values, fields, "status")
	state, ok := easyPayV2OrderStatus(status, ok)
	if !ok || !easyPayV2OptionalMatch(values, fields, "trade_status", easyPayV2TradeStatus(state)) {
		return nil, errEasyPayV2Response
	}
	if !easyPayV2Scalar(fields, "money") {
		return nil, errEasyPayV2Response
	}
	amount, err := easyPayV2Amount(values["money"])
	if err != nil {
		return nil, err
	}
	if raw := fields["refundmoney"]; len(raw) > 0 && string(raw) != "null" {
		if !easyPayV2Scalar(fields, "refundmoney") {
			return nil, errors.New("easypay V2 order does not confirm a payment without refunds")
		}
		if value := values["refundmoney"]; value != "" {
			if len(value) > 80 || !bepDecimal.MatchString(value) {
				return nil, errEasyPayV2Response
			}
			refund, err := decimal.NewFromString(value)
			if err != nil || !refund.IsZero() {
				return nil, errors.New("easypay V2 order does not confirm a payment without refunds")
			}
		}
	}
	return &payment.QueryOrderResponse{
		OrderID: outTradeNo, TradeNo: values["trade_no"], PaymentType: values["type"], Status: state,
		Currency: payment.DefaultPaymentCurrency, AmountExact: amount.String(), Amount: amount.InexactFloat64(),
		Metadata: map[string]string{"pid": values["pid"]},
	}, nil
}

func (e *EasyPay) verifyV2Notification(body string) (*payment.PaymentNotification, error) {
	if len(body) > maxEasypayResponseSize {
		return nil, errors.New("easypay V2 notification is too large")
	}
	form, err := url.ParseQuery(body)
	if err != nil {
		return nil, errors.New("invalid easypay V2 notification encoding")
	}
	params := make(map[string]string, len(form))
	seen := make(map[string]struct{}, len(form))
	for key, values := range form {
		if !easyPayNotifyFieldName(key) || len(values) != 1 || !easyPayV2UnambiguousValue(values[0]) {
			return nil, errors.New("invalid easypay V2 notification field")
		}
		folded := strings.ToLower(key)
		if _, exists := seen[folded]; exists {
			return nil, errors.New("repeated easypay V2 notification field")
		}
		seen[folded] = struct{}{}
		params[key] = values[0]
	}
	if err := e.v2.verify(params, time.Now()); err != nil {
		return nil, err
	}
	for _, field := range []string{"out_trade_no", "trade_no", "pid", "type"} {
		if !easyPayV2Identity(params[field]) {
			return nil, errors.New("invalid easypay V2 notification identity")
		}
	}
	if params["pid"] != e.config["pid"] || params["trade_status"] != tradeStatusSuccess ||
		params["currency"] != "" && !strings.EqualFold(params["currency"], payment.DefaultPaymentCurrency) {
		return nil, errors.New("easypay V2 notification does not identify a successful payment")
	}
	amount, err := easyPayV2Amount(params["money"])
	if err != nil {
		return nil, err
	}
	return &payment.PaymentNotification{
		TradeNo: params["trade_no"], OrderID: params["out_trade_no"], Amount: amount.InexactFloat64(),
		Status: payment.ProviderStatusSuccess, RawData: body,
		Metadata: map[string]string{"pid": params["pid"], "payment_type": params["type"], "currency": payment.DefaultPaymentCurrency, "amount_exact": amount.String()},
	}, nil
}

func easyPayV2UnambiguousValue(value string) bool {
	if !utf8.ValidString(value) || strings.ContainsFunc(value, unicode.IsControl) {
		return false
	}
	// A decoded value cannot introduce another named field in the unescaped
	// string being verified. Ordinary punctuation remains valid.
	for {
		_, after, found := strings.Cut(value, "&")
		if !found {
			return true
		}
		segment, _, _ := strings.Cut(after, "&")
		key, _, hasEquals := strings.Cut(segment, "=")
		if hasEquals && easyPayNotifyFieldName(key) {
			return false
		}
		value = after
	}
}

func easyPayV2Identity(value string) bool {
	return value != "" && len(value) <= 128 && strings.TrimSpace(value) == value &&
		!strings.ContainsAny(value, "&=") && !strings.ContainsFunc(value, unicode.IsControl)
}

func easyPayV2Amount(value string) (decimal.Decimal, error) {
	amount, err := easyPayPaymentAmount(value)
	if err != nil || !amount.Equal(amount.Round(2)) {
		return decimal.Zero, errors.New("invalid easypay V2 amount")
	}
	return amount, nil
}

func easyPayV2String(fields map[string]json.RawMessage, key string) bool {
	raw := fields[key]
	return len(raw) > 0 && raw[0] == '"'
}

func easyPayV2Scalar(fields map[string]json.RawMessage, key string) bool {
	raw := fields[key]
	return len(raw) > 0 && (raw[0] == '"' || raw[0] == '-' || '0' <= raw[0] && raw[0] <= '9')
}

func easyPayV2Integer(values map[string]string, fields map[string]json.RawMessage, key string) (int, bool) {
	if !easyPayV2Scalar(fields, key) {
		return 0, false
	}
	n, err := strconv.Atoi(values[key])
	return n, err == nil && strconv.Itoa(n) == values[key]
}

func easyPayV2OptionalMatch(values map[string]string, fields map[string]json.RawMessage, key, want string) bool {
	raw := fields[key]
	return len(raw) == 0 || string(raw) == "null" || easyPayV2Scalar(fields, key) && (values[key] == "" || values[key] == want)
}

func easyPayV2Currency(values map[string]string, fields map[string]json.RawMessage) bool {
	raw := fields["currency"]
	return len(raw) == 0 || string(raw) == "null" ||
		easyPayV2String(fields, "currency") && strings.EqualFold(values["currency"], payment.DefaultPaymentCurrency)
}

func easyPayV2OrderStatus(status int, valid bool) (string, bool) {
	if valid {
		switch status {
		case 0:
			return payment.ProviderStatusPending, true
		case 1:
			return payment.ProviderStatusPaid, true
		case 2:
			return payment.ProviderStatusRefunded, true
		case 3, 4:
			return payment.ProviderStatusConfirming, true
		}
	}
	return "", false
}

func easyPayV2TradeStatus(state string) string {
	switch state {
	case payment.ProviderStatusPaid:
		return tradeStatusSuccess
	case payment.ProviderStatusPending:
		return "WAIT_BUYER_PAY"
	}
	return ""
}
