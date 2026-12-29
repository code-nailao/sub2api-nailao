package service

import (
	"context"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/payment"
	"github.com/Wei-Shaw/sub2api/internal/payment/provider"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"golang.org/x/sync/singleflight"
)

const SettingUSDTTransferNotice = "SOURCES_PAYMENT_USDT_TRANSFER_NOTICE"

// A short, plain-text template, not a second source for the order timeout.
func ValidateUSDTTransferNotice(raw string) error {
	notice := strings.TrimSpace(raw)
	if utf8.RuneCountInString(notice) > 200 || strings.ContainsAny(strings.ReplaceAll(notice, "{minutes}", ""), "{}\r\n\x00") {
		return infraerrors.BadRequest("INVALID_USDT_TRANSFER_NOTICE", "use one line of up to 200 characters and only the optional {minutes} placeholder")
	}
	return nil
}

// USDTReference is a display-only observation. Never include it in RechargePricing,
// its fingerprint, a provider request or a saved order.
type USDTReference struct {
	PaymentType         string    `json:"payment_type"`
	Source              string    `json:"source"`
	SourceURL           string    `json:"source_url"`
	Rate                string    `json:"rate"`
	FetchedAt           time.Time `json:"fetched_at"`
	RefreshAfterMS      int64     `json:"refresh_after_ms"`
	OrderTimeoutMinutes int       `json:"order_timeout_minutes"`
	TransferNotice      string    `json:"transfer_notice,omitempty"`
}

type usdtReferenceFetch func(context.Context) (string, string, error)

type usdtObservation struct {
	rate, link string
	at         time.Time
}

// Only the fixed public pair is shared. All reads and writes of the cached
// observation run inside the same flight, never under the payment provider lock.
type usdtReferenceCache struct {
	flight  singleflight.Group
	last    usdtObservation
	retryAt time.Time
}

const usdtPreviewLifetime = 30 * time.Second

func (c *usdtReferenceCache) read(ctx context.Context, fetch usdtReferenceFetch) (usdtObservation, error) {
	result := c.flight.DoChan(payment.BEPusdtRateBinance, func() (any, error) {
		if time.Now().Before(c.retryAt) {
			return c.last, nil
		}
		// The provider bounds the HTTP request. Closing one tab must not cancel
		// the shared read for all other viewers.
		rate, link, err := fetch(context.WithoutCancel(ctx))
		now := time.Now()
		if err != nil || rate == "" {
			c.last = usdtObservation{}
			c.retryAt = now.Add(5 * time.Second)
		} else {
			c.last = usdtObservation{rate: rate, link: link, at: now}
			c.retryAt = now.Add(usdtPreviewLifetime)
		}
		return c.last, nil
	})
	select {
	case <-ctx.Done():
		return usdtObservation{}, ctx.Err()
	case r := <-result:
		if r.Err != nil {
			return usdtObservation{}, r.Err
		}
		observation, ok := r.Val.(usdtObservation)
		if !ok {
			return usdtObservation{}, infraerrors.ServiceUnavailable("USDT_REFERENCE_UNAVAILABLE", "reference rate unavailable")
		}
		return observation, nil
	}
}

func (s *PaymentService) USDTReference(ctx context.Context, method string) (*USDTReference, error) {
	return s.usdtReference(ctx, method, provider.FetchUSDTPreviewRate)
}

func (s *PaymentService) usdtReference(ctx context.Context, method string, fetch usdtReferenceFetch) (*USDTReference, error) {
	if _, ok := payment.BEPusdtNetworkByMethod(method); !ok {
		return nil, nil
	}
	cfg, err := s.configService.GetPaymentConfig(ctx)
	if err != nil {
		return nil, err
	}
	if !cfg.Enabled || cfg.BalanceDisabled || !usdtNetworkAcceptsOrders(method, cfg.PausedUSDTNetworks) {
		return nil, nil
	}
	candidates, err := s.configService.rechargeQuoteInstances(ctx, method)
	if err != nil {
		return nil, err
	}
	// No order has been routed yet. A mixed or gateway-priced method does
	// not have a single reference that can be attributed to the customer.
	for _, inst := range candidates {
		if inst.ProviderKey != payment.TypeBEPusdt {
			return nil, nil
		}
		config, err := s.configService.decryptConfig(inst.Config)
		if err != nil {
			return nil, nil
		}
		source, err := payment.ParseBEPusdtRateSource(config["rateSource"])
		if err != nil || source != payment.BEPusdtRateBinance {
			return nil, nil
		}
	}
	observation, err := s.usdtRates.read(ctx, fetch)
	if err != nil {
		return nil, err
	}
	remaining := time.Until(observation.at.Add(usdtPreviewLifetime)).Milliseconds()
	if observation.rate == "" || remaining <= 0 {
		return nil, infraerrors.ServiceUnavailable("USDT_REFERENCE_UNAVAILABLE", "reference rate unavailable")
	}
	timeout := cfg.OrderTimeoutMin
	if timeout <= 0 {
		timeout = defaultOrderTimeoutMin
	}
	return &USDTReference{
		PaymentType: method, Source: payment.BEPusdtRateBinance, SourceURL: observation.link,
		Rate: observation.rate, FetchedAt: observation.at.UTC(), RefreshAfterMS: remaining,
		OrderTimeoutMinutes: timeout,
		TransferNotice:      cfg.USDTTransferNotice,
	}, nil
}
