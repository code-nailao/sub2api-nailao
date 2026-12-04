package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"unicode"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/shopspring/decimal"
)

// Keep configuration and active lookups on the same transport boundary so an
// unusable gateway cannot accept a new payment before verification fails.
func validatedEasyPayAPIBase(apiBase string) (*url.URL, error) {
	endpoint, err := url.Parse(normalizeEasyPayAPIBase(apiBase))
	if err != nil || endpoint.Hostname() == "" || endpoint.User != nil {
		return nil, fmt.Errorf("invalid easypay API endpoint")
	}
	host := endpoint.Hostname()
	if strings.HasPrefix(endpoint.Host, "[") {
		if ip, err := netip.ParseAddr(host); err != nil || !ip.Is6() {
			return nil, fmt.Errorf("invalid easypay API endpoint")
		}
	} else if strings.Contains(host, ":") {
		return nil, fmt.Errorf("invalid easypay API endpoint")
	}
	if port := endpoint.Port(); port != "" {
		if number, err := strconv.ParseUint(port, 10, 16); err != nil || number == 0 {
			return nil, fmt.Errorf("invalid easypay API endpoint")
		}
	}
	localHTTP := endpoint.Scheme == "http" && (host == "127.0.0.1" || host == "localhost" || host == "::1")
	if endpoint.Scheme != "https" && !localHTTP {
		return nil, fmt.Errorf("easypay API endpoint requires HTTPS")
	}
	return endpoint, nil
}

// QueryOrder uses only the original merchant order ID in either protocol.
func (e *EasyPay) QueryOrder(ctx context.Context, outTradeNo string) (*payment.QueryOrderResponse, error) {
	if e.v2 != nil {
		return e.queryV2Order(ctx, outTradeNo)
	}
	if outTradeNo == "" {
		return nil, fmt.Errorf("easypay query requires a merchant order ID")
	}
	endpoint, err := validatedEasyPayAPIBase(e.apiBase())
	if err != nil {
		return nil, err
	}
	params := url.Values{"act": {"order"}, "pid": {e.config["pid"]}, "key": {e.config["pkey"]}, "out_trade_no": {outTradeNo}}
	endpoint.Path = strings.TrimRight(endpoint.Path, "/") + "/api.php"
	endpoint.RawQuery = params.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("invalid easypay query endpoint")
	}
	client := http.Client{Timeout: easypayHTTPTimeout}
	if e.httpClient != nil {
		client = *e.httpClient
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		// The request URL carries the key and transports may echo it in errors.
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("easypay query transport unavailable")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return nil, fmt.Errorf("easypay query HTTP status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxEasypayResponseSize+1))
	if err != nil || len(body) > maxEasypayResponseSize {
		return nil, fmt.Errorf("invalid easypay query response body")
	}
	return parseEasyPayOrderResponse(body, outTradeNo, e.config["pid"])
}

func parseEasyPayOrderResponse(body []byte, outTradeNo, merchant string) (*payment.QueryOrderResponse, error) {
	top, err := paymentQueryObject(body)
	if err != nil {
		return nil, err
	}
	var nested map[string]json.RawMessage
	if raw := top["data"]; len(raw) > 0 && string(raw) != "null" {
		nested, err = paymentQueryObject(raw)
		if err != nil {
			return nil, err
		}
	}
	code, err := easyPayQueryField(top, nested, "code", nil)
	if err != nil || code != "1" || len(top["code"]) == 0 || string(top["code"]) == "null" {
		return nil, fmt.Errorf("easypay query did not confirm the lookup")
	}
	status, err := easyPayQueryStatus(top, nested)
	if err != nil {
		return nil, err
	}

	fields := make(map[string]string, 4)
	for _, field := range []string{"out_trade_no", "trade_no", "pid", "type"} {
		fields[field], err = easyPayQueryField(top, nested, field, nil)
		if err != nil {
			return nil, err
		}
		if len(fields[field]) > 128 || strings.TrimSpace(fields[field]) != fields[field] || strings.ContainsAny(fields[field], "\r\n\x00") {
			return nil, fmt.Errorf("invalid easypay payment identity")
		}
	}
	if fields["out_trade_no"] != outTradeNo || fields["pid"] != merchant || merchant == "" || fields["trade_no"] == "" || fields["type"] == "" {
		return nil, fmt.Errorf("easypay query missing or mismatched payment identity")
	}
	// This adapter quotes CNY. Reject another currency if a compatible gateway echoes it.
	if _, err := easyPayQueryField(top, nested, "currency", func(value string) (string, error) {
		if !strings.EqualFold(value, payment.DefaultPaymentCurrency) {
			return "", fmt.Errorf("easypay query currency mismatch")
		}
		return payment.DefaultPaymentCurrency, nil
	}); err != nil {
		return nil, err
	}
	money, err := easyPayQueryField(top, nested, "money", func(value string) (string, error) {
		amount, err := easyPayPaymentAmount(value)
		if err != nil {
			return "", err
		}
		return amount.String(), nil
	})
	if err != nil {
		return nil, err
	}
	amount, err := easyPayPaymentAmount(money)
	if err != nil {
		return nil, err
	}
	return &payment.QueryOrderResponse{
		OrderID: fields["out_trade_no"], TradeNo: fields["trade_no"], Status: status,
		Amount: amount.InexactFloat64(), AmountExact: amount.String(),
		Currency: payment.DefaultPaymentCurrency, PaymentType: fields["type"],
		Metadata: map[string]string{"pid": fields["pid"]},
	}, nil
}

func easyPayPaymentAmount(value string) (decimal.Decimal, error) {
	if len(value) > 80 || !bepDecimal.MatchString(value) {
		return decimal.Zero, fmt.Errorf("invalid easypay payment amount")
	}
	amount, err := decimal.NewFromString(value)
	if err != nil || !amount.IsPositive() {
		return decimal.Zero, fmt.Errorf("invalid easypay payment amount")
	}
	return amount, nil
}

// Decode a single object without letting duplicate fields overwrite payment evidence.
func paymentQueryObject(raw []byte) (map[string]json.RawMessage, error) {
	return decodePaymentQueryObject(raw, false)
}

// Signed responses need the exact field names as sent. Both protocols still
// reject duplicate names, including ones that only differ in case.
func decodePaymentQueryObject(raw []byte, preserveCase bool) (map[string]json.RawMessage, error) {
	invalid := fmt.Errorf("invalid payment query object")
	d := json.NewDecoder(bytes.NewReader(raw))
	if token, err := d.Token(); err != nil || token != json.Delim('{') {
		return nil, invalid
	}
	out := make(map[string]json.RawMessage)
	seen := make(map[string]struct{})
	for d.More() {
		token, err := d.Token()
		key, ok := token.(string)
		if err != nil || !ok {
			return nil, invalid
		}
		folded := foldPaymentQueryKey(key)
		if _, exists := seen[folded]; exists {
			return nil, fmt.Errorf("repeated payment query field")
		}
		seen[folded] = struct{}{}
		if !preserveCase {
			key = folded
		}
		var value json.RawMessage
		if err := d.Decode(&value); err != nil {
			return nil, invalid
		}
		out[key] = value
	}
	if token, err := d.Token(); err != nil || token != json.Delim('}') {
		return nil, invalid
	}
	if _, err := d.Token(); err != io.EOF {
		return nil, invalid
	}
	return out, nil
}

func foldPaymentQueryKey(key string) string {
	return strings.Map(func(r rune) rune {
		// Match encoding/json's case-insensitive struct field comparison.
		for {
			next := unicode.SimpleFold(r)
			if next <= r {
				if 'A' <= next && next <= 'Z' {
					return next + 'a' - 'A'
				}
				return next
			}
			r = next
		}
	}, key)
}

// PHP variants return decimal values or IDs as JSON numbers or strings. Keep
// their exact bytes, and reconcile every non-null copy rather than preferring one.
func easyPayQueryField(top, nested map[string]json.RawMessage, field string, normalize func(string) (string, error)) (string, error) {
	var value string
	seen := false
	for _, fields := range []map[string]json.RawMessage{top, nested} {
		raw := fields[field]
		if len(raw) == 0 || string(raw) == "null" {
			continue
		}
		var text string
		if len(raw) > 1024 {
			return "", fmt.Errorf("invalid easypay query %s", field)
		}
		if err := json.Unmarshal(raw, &text); err != nil {
			if !bepDecimal.Match(bytes.TrimPrefix(raw, []byte{'-'})) {
				return "", fmt.Errorf("invalid easypay query %s", field)
			}
			text = string(raw)
		}
		if normalize != nil {
			var err error
			text, err = normalize(text)
			if err != nil {
				return "", err
			}
		}
		if seen && value != text {
			return "", fmt.Errorf("conflicting easypay query %s", field)
		}
		value, seen = text, true
	}
	return value, nil
}

func easyPayQueryStatus(top, nested map[string]json.RawMessage) (string, error) {
	statusCode, err := easyPayQueryField(top, nested, "status", func(value string) (string, error) {
		switch value {
		case "0":
			return payment.ProviderStatusPending, nil
		case "1":
			return payment.ProviderStatusPaid, nil
		default:
			return "", fmt.Errorf("unrecognized easypay query status")
		}
	})
	if err != nil {
		return "", err
	}
	tradeStatus, err := easyPayQueryField(top, nested, "trade_status", func(value string) (string, error) {
		switch value {
		case tradeStatusSuccess:
			return payment.ProviderStatusPaid, nil
		case "WAITING", "WAIT_BUYER_PAY":
			return payment.ProviderStatusPending, nil
		default:
			return "", fmt.Errorf("unrecognized easypay query trade status")
		}
	})
	if err != nil {
		return "", err
	}
	if statusCode != "" && tradeStatus != "" && statusCode != tradeStatus {
		return "", fmt.Errorf("conflicting easypay query status")
	}
	if statusCode != "" {
		return statusCode, nil
	}
	if tradeStatus != "" {
		return tradeStatus, nil
	}
	return "", fmt.Errorf("missing easypay query status")
}
