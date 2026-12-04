package provider

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/stretchr/testify/require"
)

type easyPayV2Fixture struct {
	merchant, platform *rsa.PrivateKey
	config             map[string]string
}

func newEasyPayV2Fixture(t *testing.T) easyPayV2Fixture {
	t.Helper()
	merchant, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	platform, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	privateDER, err := x509.MarshalPKCS8PrivateKey(merchant)
	require.NoError(t, err)
	publicDER, err := x509.MarshalPKIXPublicKey(&platform.PublicKey)
	require.NoError(t, err)
	return easyPayV2Fixture{merchant: merchant, platform: platform, config: map[string]string{
		"apiVersion": "v2", "pid": "1001", "apiBase": "https://gateway.example.com/",
		"notifyUrl": "https://merchant.example.com/notify", "returnUrl": "https://merchant.example.com/result",
		"merchantPrivateKey": base64.StdEncoding.EncodeToString(privateDER),
		"platformPublicKey":  base64.StdEncoding.EncodeToString(publicDER),
	}}
}

func (f easyPayV2Fixture) provider(t *testing.T, handler http.HandlerFunc) *EasyPay {
	t.Helper()
	cfg := cloneStringMap(f.config)
	if handler != nil {
		srv := httptest.NewServer(handler)
		t.Cleanup(srv.Close)
		cfg["apiBase"] = srv.URL
	}
	p, err := NewEasyPay("fixture", cfg)
	require.NoError(t, err)
	return p
}

// The fixture signs its own expected wire representation, independent of the
// provider's signing and response parsing helpers.
func easyPayV2FixtureDigest(params map[string]string) [32]byte {
	parts := make([]string, 0, len(params))
	for key, value := range params {
		if key != "sign" && key != "sign_type" && strings.TrimSpace(value) != "" {
			parts = append(parts, key+"="+value)
		}
	}
	sort.Strings(parts)
	return sha256.Sum256([]byte(strings.Join(parts, "&")))
}

func easyPayV2FixtureSign(t *testing.T, key *rsa.PrivateKey, values map[string]string, now time.Time) {
	t.Helper()
	values["timestamp"] = strconv.FormatInt(now.Unix(), 10)
	values["sign_type"] = "RSA"
	digest := easyPayV2FixtureDigest(values)
	sig, err := rsa.SignPKCS1v15(nil, key, crypto.SHA256, digest[:])
	require.NoError(t, err)
	values["sign"] = base64.StdEncoding.EncodeToString(sig)
}

func (f easyPayV2Fixture) signedRequest(t *testing.T, r *http.Request, path string) map[string]string {
	t.Helper()
	if r.Method != http.MethodPost || r.URL.Path != path || r.URL.RawQuery != "" ||
		r.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
		t.Errorf("unexpected V2 request: %s %s", r.Method, r.URL.Path)
	}
	if err := r.ParseForm(); err != nil {
		t.Error(err)
	}
	values := make(map[string]string, len(r.PostForm))
	for k, v := range r.PostForm {
		if len(v) != 1 {
			t.Errorf("repeated request field: %s", k)
			continue
		}
		values[k] = v[0]
	}
	if values["pid"] != "1001" || values["sign_type"] != "RSA" || values["key"] != "" || values["pkey"] != "" {
		t.Error("expected an RSA merchant request without a shared secret")
	}
	stamp, err := strconv.ParseInt(values["timestamp"], 10, 64)
	if err != nil || time.Since(time.Unix(stamp, 0)).Abs() > 10*time.Second {
		t.Error("expected a current seconds timestamp")
	}
	sig, err := base64.StdEncoding.DecodeString(values["sign"])
	if err != nil {
		t.Error("request signature is not base64")
	}
	digest := easyPayV2FixtureDigest(values)
	if rsa.VerifyPKCS1v15(&f.merchant.PublicKey, crypto.SHA256, digest[:], sig) != nil {
		t.Error("request signature does not match merchant public key")
	}
	return values
}

func TestEasyPayV2AcceptsMerchantKeyFormatsAndRequiresGatewayRoot(t *testing.T) {
	f := newEasyPayV2Fixture(t)
	p := f.provider(t, nil)
	require.Equal(t, payment.TypeEasyPay, p.ProviderKey())
	require.Equal(t, map[string]string{"pid": "1001"}, p.MerchantIdentityMetadata())

	cfg := cloneStringMap(f.config)
	cfg["merchantPrivateKey"] = string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(f.merchant)}))
	cfg["platformPublicKey"] = string(pem.EncodeToMemory(&pem.Block{Type: "RSA PUBLIC KEY", Bytes: x509.MarshalPKCS1PublicKey(&f.platform.PublicKey)}))
	_, err := NewEasyPay("fixture", cfg)
	require.NoError(t, err)

	for _, uri := range []string{"https://gateway.example.com/api/pay/query", "https://gateway.example.com/?x=1", "https://gateway.example.com/#bad", "http://gateway.example.com/"} {
		cfg["apiBase"] = uri
		_, err = NewEasyPay("fixture", cfg)
		require.Error(t, err)
	}
	cfg = cloneStringMap(f.config)
	cfg["pkey"] = "v1-test-only"
	cfg["merchantPrivateKey"] = cfg["platformPublicKey"]
	_, err = NewEasyPay("fixture", cfg)
	require.ErrorContains(t, err, "merchant RSA private key")
	cfg["apiVersion"] = "typo"
	_, err = NewEasyPay("fixture", cfg)
	require.ErrorContains(t, err, "unsupported easypay API version")
	delete(cfg, "apiVersion")
	v1, err := NewEasyPay("fixture", cfg)
	require.NoError(t, err)
	require.Nil(t, v1.v2, "a legacy configuration without apiVersion stays on V1")
}

func TestEasyPayV2CreateSignsFrozenChargeAndResolvesCheckout(t *testing.T) {
	f := newEasyPayV2Fixture(t)
	f.config["cidAlipay"] = "42"
	for _, tc := range []struct {
		name, mode, method, device, kind, info string
		mobile                                 bool
	}{
		{"desktop QR", "qrcode", "web", "pc", "qrcode", "weixin://wxpay/bizpayurl?pr=token&sub=two", false},
		{"mobile redirect", "popup", "jump", "mobile", "jump", "https://checkout.example.com/pay?opaque=a%2Bb&another=two", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.config["paymentMode"] = tc.mode
			p := f.provider(t, func(w http.ResponseWriter, r *http.Request) {
				v := f.signedRequest(t, r, "/api/pay/create")
				for k, want := range map[string]string{
					"method": tc.method, "device": tc.device, "type": "alipay", "out_trade_no": "site-order", "name": "Recharge A&B = value",
					"money": "12.34", "fee_mode": "0", "channel_id": "42", "clientip": "192.0.2.10",
					"notify_url": f.config["notifyUrl"], "return_url": "https://merchant.example.com/result?a=one&b=two",
				} {
					if v[k] != want {
						t.Errorf("unexpected create field %s", k)
					}
				}
				result := map[string]string{"code": "0", "trade_no": "gateway-order", "pay_type": tc.kind, "pay_info": tc.info}
				easyPayV2FixtureSign(t, f.platform, result, time.Now())
				_ = json.NewEncoder(w).Encode(result)
			})
			result, err := p.CreatePayment(context.Background(), payment.CreatePaymentRequest{
				OrderID: "site-order", PaymentType: "alipay", Amount: "12.34", Subject: "Recharge A&B = value",
				ClientIP: "192.0.2.10", IsMobile: tc.mobile, ReturnURL: "https://merchant.example.com/result?a=one&b=two",
			})
			require.NoError(t, err)
			require.Equal(t, "gateway-order", result.TradeNo)
			if tc.kind == "qrcode" {
				require.Equal(t, tc.info, result.QRCode)
				require.Empty(t, result.PayURL)
			} else {
				require.Equal(t, tc.info, result.PayURL)
				require.Empty(t, result.QRCode)
			}
		})
	}
}

func TestEasyPayV2HostedRedirectUsesSignedBrowserLink(t *testing.T) {
	f := newEasyPayV2Fixture(t)
	f.config["paymentMode"] = "redirect"
	f.config["cidAlipay"] = "42"
	p := f.provider(t, nil)
	p.httpClient.Transport = easyPayQueryTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("browser checkout must not make a server-side HTTP request")
		return nil, nil
	})
	req := payment.CreatePaymentRequest{
		OrderID: "site-order", PaymentType: "alipay", Amount: "12.3",
		Subject:   "充值 + A&B # 1",
		ReturnURL: "https://merchant.example.com/result?out_trade_no=site-order&resume_token=a%2Bb%3D&status=success",
		ClientIP:  "192.0.2.10", IsMobile: true,
	}
	result, err := p.CreatePayment(context.Background(), req)
	require.NoError(t, err)
	require.Empty(t, result.TradeNo)
	require.Empty(t, result.QRCode)
	require.Equal(t, payment.DefaultPaymentCurrency, result.Currency)
	checkout, err := url.Parse(result.PayURL)
	require.NoError(t, err)
	require.Equal(t, "https", checkout.Scheme)
	require.Equal(t, "gateway.example.com", checkout.Host)
	require.Equal(t, "/api/pay/submit", checkout.Path)
	require.Empty(t, checkout.Fragment)
	form, err := url.ParseQuery(checkout.RawQuery)
	require.NoError(t, err)
	want := url.Values{
		"pid": {"1001"}, "type": {"alipay"}, "out_trade_no": {req.OrderID},
		"notify_url": {f.config["notifyUrl"]}, "return_url": {req.ReturnURL},
		"name": {req.Subject}, "money": {"12.30"}, "fee_mode": {"0"}, "channel_id": {"42"},
		"sign_type": {"RSA"}, "timestamp": {form.Get("timestamp")}, "sign": {form.Get("sign")},
	}
	require.Equal(t, want, form)
	stamp, err := strconv.ParseInt(form.Get("timestamp"), 10, 64)
	require.NoError(t, err)
	require.WithinDuration(t, time.Now(), time.Unix(stamp, 0), 10*time.Second)
	signature, err := base64.StdEncoding.DecodeString(form.Get("sign"))
	require.NoError(t, err)
	values := make(map[string]string, len(form))
	for key := range form {
		values[key] = form.Get(key)
	}
	digest := easyPayV2FixtureDigest(values)
	require.NoError(t, rsa.VerifyPKCS1v15(&f.merchant.PublicKey, crypto.SHA256, digest[:], signature))

	req.PaymentType = "wxpay"
	delete(f.config, "cidAlipay")
	p = f.provider(t, nil)
	result, err = p.CreatePayment(context.Background(), req)
	require.NoError(t, err)
	checkout, err = url.Parse(result.PayURL)
	require.NoError(t, err)
	require.NotContains(t, checkout.Query(), "channel_id")

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result, err = p.CreatePayment(ctx, req)
	require.ErrorIs(t, err, context.Canceled)
	require.Nil(t, result)
}

func TestEasyPayV2UnknownCreateDoesNotReissueOrFallBack(t *testing.T) {
	f := newEasyPayV2Fixture(t)
	for _, name := range []string{"unsigned success", "html", "unsafe scheme", "short body", "redirect", "identity mismatch", "signed failure", "unsigned failure"} {
		t.Run(name, func(t *testing.T) {
			p := f.provider(t, nil)
			calls := 0
			p.httpClient.Transport = easyPayQueryTransport(func(req *http.Request) (*http.Response, error) {
				calls++
				require.Equal(t, "/api/pay/create", req.URL.Path)
				require.Nil(t, req.GetBody)
				result := map[string]string{"code": "0", "trade_no": "gateway-order", "pay_type": "jump", "pay_info": "https://checkout.example.com/pay"}
				status := http.StatusOK
				headers := http.Header{}
				switch name {
				case "html":
					result["pay_type"], result["pay_info"] = "html", "<form></form>"
				case "unsafe scheme":
					result["pay_info"] = "javascript:bad"
				case "identity mismatch":
					result["out_trade_no"] = "another-order"
				case "redirect":
					status = http.StatusTemporaryRedirect
					headers.Set("Location", "https://another.example.com/api/pay/create")
				case "signed failure", "unsigned failure":
					result = map[string]string{"code": "-1", "msg": "系统异常无法完成付款"}
				}
				if name != "unsigned success" && name != "unsigned failure" {
					easyPayV2FixtureSign(t, f.platform, result, time.Now())
				}
				body, err := json.Marshal(result)
				require.NoError(t, err)
				if name == "short body" {
					body = body[:len(body)-1]
				}
				return &http.Response{StatusCode: status, Header: headers, Body: io.NopCloser(strings.NewReader(string(body)))}, nil
			})
			result, err := p.CreatePayment(context.Background(), payment.CreatePaymentRequest{
				OrderID: "site-order", PaymentType: "alipay", Amount: "12.34", Subject: "Recharge", ClientIP: "192.0.2.10",
			})
			require.Nil(t, result)
			require.ErrorIs(t, err, payment.ErrPaymentOutcomeUnknown)
			if name == "signed failure" || name == "unsigned failure" {
				require.ErrorContains(t, err, "gateway error (code -1): gateway reported a payment system error")
			}
			_, err = p.Refund(context.Background(), payment.RefundRequest{OrderID: "site-order", Amount: "12.34"})
			require.ErrorContains(t, err, "V2 refunds are not supported")
			require.Equal(t, 1, calls, "no replay, redirect, or alternate protocol request")
		})
	}
}

func TestEasyPayV2QueryFailureDiagnosticsCannotConfirmPayment(t *testing.T) {
	f := newEasyPayV2Fixture(t)
	for _, tc := range []struct{ name, body, diagnostic string }{
		{"unsigned known failure", `{"code":-1,"msg":"订单号不存在"}`, "gateway error (code -1): order lookup reported not found"},
		{"unsigned failure with apparent paid status", `{"code":"-1","status":1,"msg":"https://gateway.example.com/?token=synthetic-secret"}`, "gateway error (code -1): request failed"},
		{"missing code", `{"status":1}`, ""},
		{"null code", `{"code":null}`, ""},
		{"boolean code", `{"code":true}`, ""},
		{"noncanonical code", `{"code":"-01"}`, ""},
		{"fractional code", `{"code":-1.0}`, ""},
		{"duplicate code", `{"code":-1,"code":0}`, ""},
		{"mixed-case duplicate code", `{"code":-1,"Code":0}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := f.provider(t, func(w http.ResponseWriter, r *http.Request) {
				f.signedRequest(t, r, "/api/pay/query")
				_, _ = io.WriteString(w, tc.body)
			})
			result, err := p.QueryOrder(context.Background(), "site-order")
			require.Nil(t, result)
			if tc.diagnostic == "" {
				require.ErrorIs(t, err, errEasyPayV2Response)
				return
			}
			require.ErrorContains(t, err, tc.diagnostic)
			require.NotContains(t, err.Error(), "synthetic-secret")
			require.NotContains(t, err.Error(), "https://")
		})
	}
}

func TestEasyPayV2QueryProducesEvidenceOnlyFromVerifiedOriginalOrder(t *testing.T) {
	f := newEasyPayV2Fixture(t)
	for _, tc := range []struct{ name, status, want string }{
		{"paid", "1", payment.ProviderStatusPaid},
		{"not paid", "0", payment.ProviderStatusPending},
		{"refunded", "2", payment.ProviderStatusRefunded},
		{"frozen", "3", payment.ProviderStatusConfirming},
		{"preauthorized", "4", payment.ProviderStatusConfirming},
		{"unrecognized status", "5", ""},
		{"signature missing", "1", ""},
		{"wrong key", "1", ""},
		{"stale", "1", ""},
		{"future", "1", ""},
		{"foreign merchant", "1", ""},
		{"wrong order", "1", ""},
		{"missing trade", "1", ""},
		{"other currency", "1", ""},
		{"invalid money", "1", ""},
		{"partial refund", "1", ""},
		{"non scalar refund", "1", ""},
		{"duplicate field", "1", ""},
		{"unsigned nesting", "1", ""},
		{"ambiguous scalar", "1", ""},
		{"non scalar sign type", "1", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := f.provider(t, func(w http.ResponseWriter, r *http.Request) {
				v := f.signedRequest(t, r, "/api/pay/query")
				if v["out_trade_no"] != "site-order" || len(v) != 5 {
					t.Error("query must use the site order number and include no alternative payment evidence")
				}
				values := map[string]string{
					"code": "0", "out_trade_no": "site-order", "trade_no": "gateway-order", "pid": "1001",
					"type": "alipay", "status": tc.status, "money": "12.34", "name": "Recharge A&B = value", "extension": "included",
				}
				key, now := f.platform, time.Now()
				switch tc.name {
				case "wrong key":
					key = f.merchant
				case "stale":
					now = now.Add(-6 * time.Minute)
				case "future":
					now = now.Add(6 * time.Minute)
				case "foreign merchant":
					values["pid"] = "9999"
				case "wrong order":
					values["out_trade_no"] = "foreign-order"
				case "missing trade":
					delete(values, "trade_no")
				case "other currency":
					values["currency"] = "USD"
				case "invalid money":
					values["money"] = "12.341"
				case "partial refund":
					values["refundmoney"] = "1.00"
				case "unsigned nesting":
					delete(values, "status")
				case "ambiguous scalar":
					values["name"] = "ambiguous&status=1"
				}
				if tc.name != "signature missing" {
					easyPayV2FixtureSign(t, key, values, now)
				}
				body := make(map[string]any, len(values))
				for k, value := range values {
					body[k] = value
				}
				// Preserve numeric JSON identifiers and status without a float cast.
				for _, k := range []string{"code", "status", "pid"} {
					if value, ok := values[k]; ok {
						body[k] = json.Number(value)
					}
				}
				switch tc.name {
				case "non scalar refund":
					body["refundmoney"] = map[string]string{"ignored": "1.00"}
				case "non scalar sign type":
					body["sign_type"] = []string{"MD5"}
				case "duplicate field":
					body["Status"] = 1
				case "unsigned nesting":
					body["data"] = map[string]int{"status": 1}
				}
				_ = json.NewEncoder(w).Encode(body)
			})
			result, err := p.QueryOrder(context.Background(), "site-order")
			if tc.want == "" {
				require.Error(t, err)
				require.Nil(t, result)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, result.Status)
			require.Equal(t, "site-order", result.OrderID)
			require.Equal(t, "gateway-order", result.TradeNo)
			require.Equal(t, "12.34", result.AmountExact)
			require.Equal(t, "alipay", result.PaymentType)
			require.Equal(t, "1001", result.Metadata["pid"])
		})
	}
}

func TestEasyPayV2NotificationVerifiesExtensionsAndDoesNotTrustTheMerchantKey(t *testing.T) {
	f := newEasyPayV2Fixture(t)
	p := f.provider(t, nil)
	base := map[string]string{
		"pid": "1001", "trade_no": "gateway-order", "out_trade_no": "site-order", "type": "alipay",
		"money": "12.34", "trade_status": "TRADE_SUCCESS", "name": "Recharge A&B = value", "provider_extension": "actual",
	}
	for _, name := range []string{"valid", "merchant signature", "instead MD5", "tampered extension", "duplicate order", "stale", "pending", "wrong merchant", "ambiguous field"} {
		t.Run(name, func(t *testing.T) {
			values := cloneStringMap(base)
			key, at := f.platform, time.Now()
			switch name {
			case "merchant signature":
				key = f.merchant
			case "stale":
				at = at.Add(-6 * time.Minute)
			case "pending":
				values["trade_status"] = "WAIT_BUYER_PAY"
			case "wrong merchant":
				values["pid"] = "9999"
			case "ambiguous field":
				values["name"] = "Recharge&out_trade_no=ambiguous"
			}
			easyPayV2FixtureSign(t, key, values, at)
			if name == "instead MD5" {
				values["sign_type"] = "MD5"
			}
			if name == "tampered extension" {
				values["provider_extension"] = "altered"
			}
			body := url.Values{}
			for key, value := range values {
				body.Set(key, value)
			}
			if name == "duplicate order" {
				body.Add("out_trade_no", values["out_trade_no"])
			}
			result, err := p.VerifyNotification(context.Background(), body.Encode(), nil)
			if name != "valid" {
				require.Error(t, err)
				require.Nil(t, result)
				return
			}
			require.NoError(t, err)
			require.Equal(t, "site-order", result.OrderID)
			require.Equal(t, "gateway-order", result.TradeNo)
			require.Equal(t, "12.34", result.Metadata["amount_exact"])
		})
	}
}

func TestEasyPayV2SignatureTimestampBoundary(t *testing.T) {
	f := newEasyPayV2Fixture(t)
	p := f.provider(t, nil)
	now := time.Unix(1800000000, 0)
	for _, delta := range []time.Duration{-301, -300, 0, 300, 301} {
		t.Run(fmt.Sprint(delta), func(t *testing.T) {
			values := map[string]string{"code": "0", "money": "0", "ext": "  literal  ", "blank": " "}
			easyPayV2FixtureSign(t, f.platform, values, now.Add(delta*time.Second))
			if delta.Abs() <= 300 {
				require.NoError(t, p.v2.verify(values, now))
			} else {
				require.ErrorIs(t, p.v2.verify(values, now), errEasyPayV2Timestamp)
			}
		})
	}
}
