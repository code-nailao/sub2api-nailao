package provider

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/payment"
)

func TestEasyPayQueryOrderStatusMapping(t *testing.T) {
	t.Parallel()

	const orderID = "order-123"
	tests := []struct {
		name        string
		body        string
		wantStatus  string
		wantTradeNo string
		wantAmount  float64
		wantExact   string
		merchantID  string
		wantErr     bool
	}{
		{
			name:    "top level trade status conflicts with numeric status",
			body:    `{"code":1,"trade_status":"TRADE_SUCCESS","status":0,"money":"12.34","trade_no":"gateway-123","out_trade_no":"order-123","pid":"pid-1","type":"alipay"}`,
			wantErr: true,
		},
		{
			name:    "nested trade status conflicts with top level numeric status",
			body:    `{"code":1,"status":1,"money":"12.34","trade_no":"gateway-123","out_trade_no":"order-123","pid":"pid-1","type":"alipay","data":{"trade_status":"WAITING"}}`,
			wantErr: true,
		},
		{
			name:    "invalid present trade status is rejected",
			body:    `{"code":1,"trade_status":"","status":1,"money":"12.34"}`,
			wantErr: true,
		},
		{
			name:        "compatible nested status and equivalent decimal copies",
			body:        `{"code":"1","money":9.99,"data":{"trade_status":"TRADE_SUCCESS","status":"1","money":"9.9900","trade_no":"data-456","out_trade_no":"order-123","pid":"pid-1","type":"alipay"}}`,
			wantStatus:  payment.ProviderStatusPaid,
			wantTradeNo: "data-456",
			wantAmount:  9.99,
		},
		{
			name:        "paid without transaction identity is rejected",
			wantErr:     true,
			body:        `{"code":1,"status":1,"money":"3.21"}`,
			wantStatus:  payment.ProviderStatusPaid,
			wantTradeNo: "",
			wantAmount:  3.21,
		},
		{
			name:        "legacy numeric non paid status is pending",
			body:        `{"code":1,"status":0,"money":"3.21","trade_no":"gateway-pending","out_trade_no":"order-123","pid":"pid-1","type":"alipay"}`,
			wantStatus:  payment.ProviderStatusPending,
			wantTradeNo: "gateway-pending",
			wantAmount:  3.21,
		},
		{
			name:    "query failure code is an error",
			body:    `{"code":0,"msg":"订单不存在"}`,
			wantErr: true,
		},
		{
			name:    "explicit failure code wins over paid status fields",
			body:    `{"code":-1,"msg":"签名错误","status":1,"trade_status":"TRADE_SUCCESS","money":"12.34"}`,
			wantErr: true,
		},
		{
			name:    "string failure code is an error",
			body:    `{"code":"-1","msg":"error","status":1}`,
			wantErr: true,
		},
		{
			name:    "foreign order echo is rejected",
			body:    `{"code":1,"pid":"pid-1","out_trade_no":"order-999","trade_status":"TRADE_SUCCESS","money":"12.34"}`,
			wantErr: true,
		},
		{
			name:    "foreign order echo in nested data is rejected",
			body:    `{"code":1,"data":{"out_trade_no":"order-999","trade_status":"TRADE_SUCCESS","money":"12.34"}}`,
			wantErr: true,
		},
		{
			name:        "string numeric status from PHP deployments is paid",
			merchantID:  "1001",
			body:        `{"code":"1","msg":"查询订单号成功！","trade_no":"2026101600001","out_trade_no":"order-123","pid":"1001","type":"alipay","money":"12.34","status":"1"}`,
			wantStatus:  payment.ProviderStatusPaid,
			wantTradeNo: "2026101600001",
			wantAmount:  12.34,
		},
		{
			name:        "string numeric unpaid status is pending",
			body:        `{"code":1,"trade_no":"2026101600001","money":"12.34","status":"0","out_trade_no":"order-123","pid":"pid-1","type":"alipay"}`,
			wantStatus:  payment.ProviderStatusPending,
			wantTradeNo: "2026101600001",
			wantAmount:  12.34,
		},
		{
			name:        "documented caihong response with integer pid and status is paid",
			merchantID:  "1001",
			body:        `{"code":1,"msg":"查询订单号成功！","trade_no":"2016080622555342651","out_trade_no":"order-123","api_trade_no":"4200001","type":"alipay","pid":1001,"addtime":"2016-08-06 22:55:52","endtime":"2016-08-06 22:55:52","name":"VIP会员","money":"1.00","status":1,"param":"","buyer":""}`,
			wantStatus:  payment.ProviderStatusPaid,
			wantTradeNo: "2016080622555342651",
			wantAmount:  1,
		},
		{
			name:        "null top-level fields fall back to nested data",
			body:        `{"code":1,"status":null,"money":null,"trade_no":null,"data":{"status":1,"money":"5.00","trade_no":"data-789","out_trade_no":"order-123","type":"alipay","pid":"pid-1"}}`,
			wantStatus:  payment.ProviderStatusPaid,
			wantTradeNo: "data-789",
			wantAmount:  5,
		},
		{
			name:        "matching identity echo with numeric fields is paid",
			body:        `{"code":"1","pid":"pid-1","out_trade_no":"order-123","trade_status":"TRADE_SUCCESS","money":12.34,"trade_no":2026101600001,"type":"alipay"}`,
			wantStatus:  payment.ProviderStatusPaid,
			wantTradeNo: "2026101600001",
			wantAmount:  12.34,
		},
		{
			name:        "exact decimal evidence survives PHP numeric compatibility",
			body:        `{"code":"1","status":"1","money":12.340000000000000001,"trade_no":2026101600001,"out_trade_no":"order-123","pid":"pid-1","type":"alipay"}`,
			wantStatus:  payment.ProviderStatusPaid,
			wantTradeNo: "2026101600001",
			wantAmount:  12.34,
			wantExact:   "12.340000000000000001",
		},
		{
			name:    "foreign merchant is rejected",
			body:    `{"code":1,"status":1,"money":"12.34","trade_no":"gateway-123","out_trade_no":"order-123","pid":"foreign","type":"alipay"}`,
			wantErr: true,
		},
		{
			name:    "paid without payment method is rejected",
			body:    `{"code":1,"status":1,"money":"12.34","trade_no":"gateway-123","out_trade_no":"order-123","pid":"pid-1"}`,
			wantErr: true,
		},
		{
			name:    "paid without echoed order is rejected",
			body:    `{"code":1,"status":1,"money":"12.34","trade_no":"gateway-123","type":"alipay","pid":"pid-1"}`,
			wantErr: true,
		},
		{
			name:    "fractional success code is rejected",
			body:    `{"code":1.5,"status":1,"money":"12.34","trade_no":"gateway-123","out_trade_no":"order-123","pid":"pid-1","type":"alipay"}`,
			wantErr: true,
		},
		{
			name:    "missing success code with paid identity is rejected",
			body:    `{"status":1,"money":"12.34","trade_no":"gateway-123","out_trade_no":"order-123","pid":"pid-1","type":"alipay"}`,
			wantErr: true,
		},
		{
			name:        "missing response is unknown",
			wantErr:     true,
			body:        `{}`,
			wantStatus:  payment.ProviderStatusPending,
			wantTradeNo: "",
		},
		{
			name:    "missing merchant evidence",
			body:    `{"code":1,"out_trade_no":"order-123","status":1,"trade_no":"test-trade","money":"12.34","type":"alipay"}`,
			wantErr: true,
		},
		{
			name:    "outcome fields are required even when unpaid",
			body:    `{"code":1,"status":0,"money":"12.34"}`,
			wantErr: true,
		},
		{
			name:    "unrecognized status is not an unpaid result",
			body:    `{"code":1,"out_trade_no":"order-123","status":2,"trade_no":"test-trade","money":"12.34","pid":"pid-1","type":"alipay"}`,
			wantErr: true,
		},
		{
			name:    "duplicate status cannot override prior evidence",
			body:    `{"code":1,"out_trade_no":"order-123","status":0,"status":1,"trade_no":"test-trade","money":"12.34","pid":"pid-1","type":"alipay"}`,
			wantErr: true,
		},
		{
			name:    "foreign currency is not silently replaced",
			body:    `{"code":1,"out_trade_no":"order-123","status":1,"trade_no":"test-trade","money":"12.34","pid":"pid-1","type":"alipay","currency":"USD"}`,
			wantErr: true,
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var gotForm url.Values
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/api.php" || r.ContentLength != 0 {
					t.Errorf("query must use GET /api.php without a body")
				}
				gotForm = r.URL.Query()
				if len(gotForm) != 4 || gotForm.Has("trade_no") {
					t.Errorf("query must use only original merchant and order identity")
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tt.body))
			}))
			defer server.Close()

			provider := newTestEasyPay(t, server.URL)
			if tt.merchantID != "" {
				provider.config["pid"] = tt.merchantID
			}
			resp, err := provider.QueryOrder(context.Background(), orderID)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("QueryOrder succeeded, want error (response=%+v)", resp)
				}
				return
			}
			if err != nil {
				t.Fatalf("QueryOrder returned error: %v", err)
			}
			if resp.Status != tt.wantStatus {
				t.Fatalf("status = %q, want %q (response=%+v)", resp.Status, tt.wantStatus, resp)
			}
			if resp.TradeNo != tt.wantTradeNo {
				t.Fatalf("trade_no = %q, want %q", resp.TradeNo, tt.wantTradeNo)
			}
			if resp.Amount != tt.wantAmount {
				t.Fatalf("amount = %v, want %v", resp.Amount, tt.wantAmount)
			}
			if tt.wantExact != "" && resp.AmountExact != tt.wantExact {
				t.Fatalf("exact amount = %q, want %q", resp.AmountExact, tt.wantExact)
			}
			if resp.Status == payment.ProviderStatusPaid && (resp.OrderID != orderID || resp.Currency != "CNY" || resp.PaymentType != "alipay" || resp.Metadata["pid"] != provider.config["pid"] || resp.AmountExact == "") {
				t.Fatalf("verified payment evidence was lost: %+v", resp)
			}
			for key, want := range map[string]string{
				"act":          "order",
				"pid":          provider.config["pid"],
				"key":          "pkey-1",
				"out_trade_no": orderID,
			} {
				if got := gotForm.Get(key); got != want {
					t.Fatalf("form[%s] = %q, want %q (form=%v)", key, got, want, gotForm)
				}
			}
		})
	}
}

// Query compatibility must not discard the callback proof used by verified
// fulfillment after the new upstream confirmation step.
func TestEasyPayNotificationPreservesVerifiedEvidence(t *testing.T) {
	t.Parallel()
	provider := easyPayPoCProvider()
	params := map[string]string{
		"pid": "1000", "trade_no": "gateway-123", "out_trade_no": "order-123",
		"type": "alipay", "money": "12.340000000000000001", "trade_status": tradeStatusSuccess,
	}
	params["sign"] = easyPaySign(params, provider.config["pkey"])
	body := url.Values{}
	for k, v := range params {
		body.Set(k, v)
	}
	n, err := provider.VerifyNotification(context.Background(), body.Encode(), nil)
	if err != nil {
		t.Fatalf("VerifyNotification: %v", err)
	}
	for key, want := range map[string]string{
		"pid": "1000", "payment_type": "alipay", "currency": "CNY", "amount_exact": "12.340000000000000001",
	} {
		if got := n.Metadata[key]; got != want {
			t.Fatalf("metadata[%s] = %q, want %q", key, got, want)
		}
	}
}

func TestEasyPayQueryRejectsConflictingEvidenceCopies(t *testing.T) {
	t.Parallel()
	for field, value := range map[string]string{
		"code": `0`, "status": `0`, "out_trade_no": `"different-order"`, "trade_no": `"different-trade"`,
		"pid": `"different-merchant"`, "type": `"wxpay"`, "money": `12.35`, "currency": `"USD"`,
	} {
		t.Run(field, func(t *testing.T) {
			payload := `{"code":1,"status":1,"out_trade_no":"test-order","trade_no":"test-trade","pid":"test-merchant","type":"alipay","money":"12.34","currency":"CNY","data":{"` + field + `":` + value + `}}`
			if _, err := parseEasyPayOrderResponse([]byte(payload), "test-order", "test-merchant"); err == nil {
				t.Fatal("conflicting query result was accepted")
			}
		})
	}
}

type easyPayQueryTransport func(*http.Request) (*http.Response, error)

func (f easyPayQueryTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestEasyPayGatewayURLValidationBeforeUse(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, base, wantPath string
	}{
		{"HTTPS gateway subpath", "https://gateway.example.test/merchant/mapi.php?old=1#old", "/merchant/api.php"},
		{"loopback IPv4", "http://127.0.0.1:8080/api.php", "/api.php"},
		{"loopback IPv6", "http://[::1]:8080/submit.php", "/api.php"},
		{"localhost", "http://localhost:8080", "/api.php"},
		{"remote HTTP", "http://gateway.example.test/merchant", ""},
		{"loopback-like hostname", "http://localhost.example.test", ""},
		{"nonlocal address", "http://192.0.2.1", ""},
		{"userinfo", "https://fixture-user:fixture-password@gateway.example.test", ""},
		{"invalid escape", "https://gateway.example.test/%xx", ""},
		{"relative endpoint", "/merchant/api.php", ""},
		{"missing hostname", "https://:443", ""},
		{"invalid port", "https://gateway.example.test:65536", ""},
		{"unbracketed IPv6", "http://::1:8080", ""},
		{"unsupported scheme", "ftp://gateway.example.test", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newTestEasyPay(t, "https://gateway.example.test")
			p.config["apiBase"] = tc.base
			configured, configErr := NewEasyPay("test-instance", p.config)
			if tc.wantPath == "" {
				if configErr == nil || configured != nil {
					t.Fatal("invalid gateway URL was accepted for payment creation")
				}
			} else if configErr != nil || configured == nil {
				t.Fatalf("valid gateway URL rejected during configuration: %v", configErr)
			}
			calls := 0
			p.httpClient.Transport = easyPayQueryTransport(func(req *http.Request) (*http.Response, error) {
				calls++
				if req.Method != http.MethodGet || req.URL.Path != tc.wantPath || req.URL.User != nil ||
					req.URL.Query().Get("out_trade_no") != "test-order" || req.URL.Query().Has("old") {
					t.Error("query did not preserve the expected endpoint and original order")
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"code":1,"status":1,"out_trade_no":"test-order","trade_no":"test-trade","pid":"pid-1","type":"alipay","money":"12.34"}`))}, nil
			})
			response, err := p.QueryOrder(context.Background(), "test-order")
			if tc.wantPath == "" {
				if err == nil || response != nil || calls != 0 {
					t.Fatal("invalid gateway URL did not fail before any request")
				}
				if strings.Contains(err.Error(), "fixture-password") || strings.Contains(err.Error(), "pkey-1") {
					t.Fatal("query error disclosed a credential")
				}
				return
			}
			if err != nil || response == nil || response.Status != payment.ProviderStatusPaid || calls != 1 {
				t.Fatalf("valid gateway lookup did not return a paid response: %v", err)
			}
		})
	}
}

func TestEasyPayQueryRejectsHTTPFailureAndDoesNotFollowRedirect(t *testing.T) {
	t.Parallel()
	var redirected atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { redirected.Add(1) }))
	defer target.Close()
	for _, status := range []int{http.StatusFound, http.StatusForbidden, http.StatusBadGateway} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Location", target.URL+"/other?"+r.URL.RawQuery)
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"code":1,"status":1,"out_trade_no":"test-order","trade_no":"test-trade","pid":"pid-1","type":"alipay","money":"12.34"}`))
		}))
		_, err := newTestEasyPay(t, server.URL).QueryOrder(context.Background(), "test-order")
		server.Close()
		if err == nil || strings.Contains(err.Error(), "pkey-1") || strings.Contains(err.Error(), "key=") {
			t.Fatalf("expected sanitized HTTP error, got %v", err)
		}
	}
	if redirected.Load() != 0 {
		t.Fatal("query followed redirect")
	}
}
