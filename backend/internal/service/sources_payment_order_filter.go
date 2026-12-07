package service

import (
	"entgo.io/ent/dialect/sql"
	"github.com/Wei-Shaw/sub2api/ent/paymentorder"
	"github.com/Wei-Shaw/sub2api/ent/predicate"
)

// adminOrderPaymentTypeFilter groups historical order codes only for browsing.
// It does not depend on whether a payment provider is still enabled or present.
func adminOrderPaymentTypeFilter(method string) predicate.PaymentOrder {
	switch method {
	case "usdt":
		return paymentorder.Or(
			paymentorder.PaymentTypeEqualFold("usdt"),
			sql.FieldHasPrefixFold(paymentorder.FieldPaymentType, "usdt_"),
			sql.FieldHasPrefixFold(paymentorder.FieldPaymentType, "usdt-"),
		)
	case "usdt_bsc", "usdt_bep20":
		return paymentorder.PaymentTypeIn("usdt_bsc", "usdt_bep20")
	case "usdt_tron", "usdt_trc20":
		return paymentorder.PaymentTypeIn("usdt_tron", "usdt_trc20")
	case "usdt_ethereum", "usdt_erc20":
		return paymentorder.PaymentTypeIn("usdt_ethereum", "usdt_erc20")
	default:
		return paymentorder.PaymentTypeEQ(method)
	}
}
