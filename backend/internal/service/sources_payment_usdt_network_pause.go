package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"entgo.io/ent/dialect"
	dbent "github.com/Wei-Shaw/sub2api/ent"
	"github.com/Wei-Shaw/sub2api/internal/payment"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// Earlier releases stored UI selections in ENABLED_PAYMENT_TYPES without
// restricting USDT checkout. A separate, default-empty deny list preserves
// existing routes regardless of what previous administrators saved there.
const SettingPausedUSDTNetworks = "SOURCES_PAYMENT_PAUSED_USDT_NETWORKS"

var usdtMethodSeparator = strings.NewReplacer("-", "_", ".", "_")

// Match known legacy method names when checking the pause, without changing the
// method stored or sent to that provider. Other custom methods remain distinct.
func checkoutUSDTNetwork(method string) string {
	method = usdtMethodSeparator.Replace(strings.ToLower(strings.TrimSpace(method)))
	switch method {
	case "usdt_bep20":
		method = payment.TypeUSDTBSC
	case "usdt_trc20":
		method = "usdt_tron"
	case "usdt_erc20":
		method = "usdt_ethereum"
	}
	if _, ok := payment.BEPusdtNetworkByMethod(method); !ok {
		return ""
	}
	return method
}

func normalizePausedUSDTNetworks(methods []string) ([]string, error) {
	var paused []string
	for _, method := range methods {
		network := checkoutUSDTNetwork(method)
		if network == "" {
			return nil, infraerrors.BadRequest("INVALID_USDT_NETWORK", "select a supported USDT network")
		}
		if !slices.Contains(paused, network) {
			paused = append(paused, network)
		}
	}
	slices.Sort(paused)
	return paused, nil
}

func parsePausedUSDTNetworks(value string) []string {
	if value == "" {
		return nil
	}
	paused, err := normalizePausedUSDTNetworks(strings.Split(value, ","))
	if err == nil {
		return paused
	}
	// An invalid stored value must not silently reopen a paused network or
	// affect unrelated methods. An admin can save a valid list to recover.
	for _, network := range payment.BEPusdtNetworks() {
		paused = append(paused, network.Method)
	}
	return paused
}

func readPausedUSDTNetworks(ctx context.Context, repo SettingRepository) ([]string, error) {
	if repo == nil {
		return nil, nil
	}
	value, err := repo.GetValue(ctx, SettingPausedUSDTNetworks)
	if errors.Is(err, ErrSettingNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read paused USDT networks: %w", err)
	}
	return parsePausedUSDTNetworks(value), nil
}

func usdtNetworkAcceptsOrders(method string, paused []string) bool {
	return !slices.Contains(paused, checkoutUSDTNetwork(method))
}

func usdtNetworkUnavailable() error {
	return infraerrors.ServiceUnavailable("PAYMENT_GATEWAY_ERROR", "payment method is unavailable")
}

// Balance orders already recheck availability under lockRechargeConfiguration.
// A legacy provider can also offer a USDT method for subscriptions, so those
// orders must serialize with the same pause up to the local order commit.
func validateUSDTNetworkBeforeSubscriptionCommit(ctx context.Context, tx *dbent.Tx, method string) error {
	if checkoutUSDTNetwork(method) == "" {
		return nil
	}
	if paymentAuditDialect(tx.Client()) == dialect.Postgres {
		if _, err := tx.Client().ExecContext(ctx, "LOCK TABLE settings IN SHARE MODE NOWAIT"); err != nil {
			return usdtNetworkUnavailable()
		}
	}
	paused, err := readPausedUSDTNetworks(ctx, &rechargeTransactionSettings{client: tx.Client()})
	if err != nil {
		return err
	}
	if !usdtNetworkAcceptsOrders(method, paused) {
		return usdtNetworkUnavailable()
	}
	return nil
}
