package provider

import (
	"context"
	"net/url"
	"testing"
)

func TestEasyPayNotifyRejectsForeignPid(t *testing.T) {
	t.Parallel()
	e := easyPayPoCProvider()

	for _, pid := range []string{"2000", ""} {
		params := map[string]string{
			"trade_no":     "T1",
			"out_trade_no": "ORDER123",
			"type":         "alipay",
			"name":         "balance recharge",
			"money":        "650.00",
			"trade_status": tradeStatusSuccess,
		}
		if pid != "" {
			params["pid"] = pid
		}
		params["sign"] = easyPaySign(params, e.config["pkey"])
		q := url.Values{}
		for k, v := range params {
			q.Set(k, v)
		}
		if _, err := e.VerifyNotification(context.Background(), q.Encode(), nil); err == nil {
			t.Fatalf("callback with pid %q must be rejected", pid)
		}
	}
}

func TestEasyPayNotifyAllowsFreeTextNameOnly(t *testing.T) {
	t.Parallel()
	e := easyPayPoCProvider()

	base := map[string]string{
		"pid":          "1000",
		"trade_no":     "T1",
		"out_trade_no": "ORDER123",
		"type":         "alipay",
		"name":         "Plan A&B = Pro",
		"money":        "650.00",
		"trade_status": tradeStatusSuccess,
	}
	encode := func(params map[string]string) string {
		signed := map[string]string{}
		for k, v := range params {
			signed[k] = v
		}
		signed["sign"] = easyPaySign(params, e.config["pkey"])
		q := url.Values{}
		for k, v := range signed {
			q.Set(k, v)
		}
		return q.Encode()
	}
	if _, err := e.VerifyNotification(context.Background(), encode(base), nil); err != nil {
		t.Fatalf("free-text name must be accepted: %v", err)
	}
	for _, field := range []string{"trade_no", "out_trade_no", "type", "money", "param"} {
		params := map[string]string{}
		for k, v := range base {
			params[k] = v
		}
		params[field] = "v&k=x"
		if _, err := e.VerifyNotification(context.Background(), encode(params), nil); err == nil {
			t.Fatalf("value with &/= in %s must be rejected", field)
		}
	}
}
