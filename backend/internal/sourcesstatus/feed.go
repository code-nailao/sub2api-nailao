package sourcesstatus

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"
)

func newClient() *http.Client {
	const timeout = 3 * time.Second
	dialer := &net.Dialer{Timeout: timeout, Control: publicOnly}
	return &http.Client{
		Timeout:       timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			// No environment proxy: validate the actual destination of each socket.
			DialContext:            dialer.DialContext,
			TLSHandshakeTimeout:    timeout,
			DisableKeepAlives:      true,
			MaxResponseHeaderBytes: 16 << 10,
		},
	}
}

var globalIPv6 = netip.MustParsePrefix("2000::/3")
var errBlocked = errors.New("non-public destination")

// Special-use ranges that IsGlobalUnicast and IsPrivate alone do not exclude.
var reserved = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("3fff::/20"),
}

func publicOnly(_, address string, _ syscall.RawConn) error {
	dst, err := netip.ParseAddrPort(address)
	if err != nil {
		return err
	}
	ip := dst.Addr().Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || (ip.Is6() && !globalIPv6.Contains(ip)) {
		return errBlocked
	}
	for _, prefix := range reserved {
		if prefix.Contains(ip) {
			return errBlocked
		}
	}
	return nil
}

func (h *Handler) check(ctx context.Context, feed string) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, feed, nil)
	if err != nil || ctx.Err() != nil {
		return ""
	}
	resp, err := h.client.Do(req)
	if err != nil {
		return ""
	}
	defer func() { _ = resp.Body.Close() }()
	var data struct {
		Status struct {
			Indicator string `json:"indicator"`
		} `json:"status"`
	}
	if resp.StatusCode != http.StatusOK || !readJSON(resp.Body, &data) {
		return ""
	}
	switch data.Status.Indicator {
	case "none":
		return "operational"
	case "minor":
		return "degraded"
	case "major", "critical":
		return "outage"
	case "maintenance":
		return "maintenance"
	default:
		return ""
	}
}
