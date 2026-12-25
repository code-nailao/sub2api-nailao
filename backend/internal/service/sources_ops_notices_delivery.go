package service

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"html"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/util/urlvalidator"
)

const (
	noticeRequestTimeout = 12 * time.Second
	noticeDeliveryLease  = 5 * time.Minute
	noticeMaxResponse    = 16384
)

func noticeWebhookURL(kind, raw string) (*url.URL, string, error) {
	if len(raw) > 2048 || strings.ContainsAny(raw, "\\\r\n\t ") {
		return nil, "", ErrNoticeDestination
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.Opaque != "" || u.User != nil ||
		u.Fragment != "" || strings.Contains(raw, "#") {
		return nil, "", ErrNoticeDestination
	}
	if _, err := urlvalidator.ValidateHTTPSURL(raw, urlvalidator.ValidationOptions{}); err != nil {
		return nil, "", ErrNoticeDestination
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if isBlockedHostname(host) || strings.HasSuffix(host, ".localhost") ||
		strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") ||
		strings.Contains(host, "%") || (!strings.Contains(host, ".") && !strings.Contains(host, ":")) {
		return nil, "", ErrNoticeDestination
	}
	if ip, err := netip.ParseAddr(host); err == nil && !publicWalletIP(ip) {
		return nil, "", ErrNoticeDestination
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil || (kind == "dingtalk" && (q.Has("timestamp") || q.Has("sign"))) {
		return nil, "", ErrNoticeDestination
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if port := u.Port(); port != "" && port != "443" {
		host += ":" + port
	}
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	return u, "https://" + host + path + "?" + q.Encode(), nil
}

func noticeDestinationKey(kind, raw string) string {
	switch kind {
	case "primary_email":
		return kind
	case "email":
		return "email:" + strings.ToLower(raw)
	default:
		_, key, _ := noticeWebhookURL(kind, raw)
		return key
	}
}

type noticeResolver func(context.Context, string) ([]netip.Addr, error)

type noticeDialer func(context.Context, string, string) (net.Conn, error)

// Resolve once and dial only a previously checked address of the original host.
// The HTTP transport retains the original hostname for Host and TLS validation.
func noticeDialPublic(ctx context.Context, network, address string, resolve noticeResolver, dial noticeDialer) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil || isBlockedHostname(strings.TrimSuffix(host, ".")) {
		return nil, ErrNoticeDestination
	}
	var ips []netip.Addr
	if ip, err := netip.ParseAddr(host); err == nil {
		ips = []netip.Addr{ip}
	} else {
		ips, err = resolve(ctx, host)
		if err != nil || len(ips) == 0 {
			return nil, ErrNoticeDestination
		}
	}
	for _, ip := range ips {
		if !publicWalletIP(ip.Unmap()) {
			return nil, ErrNoticeDestination
		}
	}
	for _, ip := range ips {
		if conn, err := dial(ctx, network, net.JoinHostPort(ip.Unmap().String(), port)); err == nil {
			return conn, nil
		}
	}
	return nil, ErrNoticeDestination
}

var noticeHTTPClient = func() *http.Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			return noticeDialPublic(ctx, network, address, func(ctx context.Context, host string) ([]netip.Addr, error) {
				return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
			}, dialer.DialContext)
		},
		TLSHandshakeTimeout:    5 * time.Second,
		ResponseHeaderTimeout:  8 * time.Second,
		MaxResponseHeaderBytes: 16 * 1024,
		DisableKeepAlives:      true,
	}
	return &http.Client{
		Transport: transport,
		Timeout:   noticeRequestTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}()

type noticeDeliveryResult struct {
	status string
	code   string
	retry  time.Duration
}

type noticeSender func(context.Context, NoticeChannel, string, string, NoticeRecord) noticeDeliveryResult

func (s *AccountOperationsService) noticePrimaryEmail(ctx context.Context) (string, error) {
	if s.noticeUsers == nil {
		return "", ErrNoticeUnavailable
	}
	user, err := s.noticeUsers.GetFirstAdmin(ctx)
	if err != nil || user == nil || user.Role != RoleAdmin || user.Status != StatusActive {
		return "", ErrNoticeUnavailable
	}
	return noticeEmail(user.Email)
}

func (s *AccountOperationsService) pinNoticePrimaryEmail(ctx context.Context) (string, error) {
	if s.encryptor == nil {
		return "", ErrNoticeUnavailable
	}
	address, err := s.noticePrimaryEmail(ctx)
	if err != nil {
		return "", err
	}
	cipher, err := s.encryptor.Encrypt(address)
	if err != nil {
		return "", ErrNoticeUnavailable
	}
	return cipher, nil
}

func (s *AccountOperationsService) decryptNoticeChannel(channel NoticeChannel) (string, string, error) {
	if s.encryptor == nil || channel.destinationCipher == "" {
		return "", "", ErrNoticeUnavailable
	}
	destination, err := s.encryptor.Decrypt(channel.destinationCipher)
	if err != nil {
		return "", "", ErrNoticeUnavailable
	}
	var secret string
	if channel.secretCipher != "" {
		secret, err = s.encryptor.Decrypt(channel.secretCipher)
		if err != nil {
			return "", "", ErrNoticeUnavailable
		}
	}
	return destination, secret, nil
}

func (s *AccountOperationsService) sendNotice(ctx context.Context, channel NoticeChannel, destination, secret string, r NoticeRecord) noticeDeliveryResult {
	if ctx.Err() != nil {
		return noticeDeliveryResult{status: "uncertain", code: "result_unknown"}
	}
	if channel.Kind == "email" || channel.Kind == "primary_email" {
		if s.email == nil {
			return noticeDeliveryResult{status: "failed", code: "mail_unavailable"}
		}
		return sendNoticeEmail(ctx, s.email, destination, r)
	}
	return sendNoticeHTTP(ctx, noticeHTTPClient, channel.Kind, destination, secret, r, time.Now())
}

func noticeTitle(r NoticeRecord) string {
	switch r.Event {
	case "test":
		return "Account notifications test / 账号通知试发"
	case "recovery":
		return "Account recovered / 账号已恢复"
	case "failure":
		return "Upstream limit reached / 上游限制已触发"
	default:
		return "Account threshold reached / 账号已达到阈值"
	}
}

func noticeText(r NoticeRecord) string {
	lines := []string{noticeTitle(r)}
	if r.Event != "test" {
		lines = append(lines, "Target / 对象 — "+r.SubjectKey, "Metric / 指标 — "+r.Metric)
	}
	if r.Value != "" {
		lines = append(lines, "Observed / 观测值 — "+r.Value+" "+r.Unit)
	}
	if r.ObservedAt != nil {
		lines = append(lines, "Observed at / 观测时间 — "+r.ObservedAt.UTC().Format(time.RFC3339))
	}
	return strings.Join(lines, "\n")
}

func sendNoticeEmail(ctx context.Context, sender WalletEmailSender, destination string, r NoticeRecord) noticeDeliveryResult {
	if _, err := noticeEmail(destination); err != nil {
		return noticeDeliveryResult{status: "failed", code: "configuration_unavailable"}
	}
	body := strings.ReplaceAll(html.EscapeString(noticeText(r)), "\n", "<br>")
	if err := sender.SendEmail(ctx, destination, noticeTitle(r), body); err != nil {
		if errors.Is(err, ErrEmailNotConfigured) {
			return noticeDeliveryResult{status: "failed", code: "mail_unavailable"}
		}
		return noticeDeliveryResult{status: "uncertain", code: "result_unknown"}
	}
	return noticeDeliveryResult{status: "sent", code: "accepted"}
}

func buildNoticeWebhook(kind, raw, secret string, r NoticeRecord, now time.Time) (*url.URL, []byte, http.Header, error) {
	u, _, err := noticeWebhookURL(kind, raw)
	if err != nil {
		return nil, nil, nil, err
	}
	text := noticeText(r)
	var payload any
	switch kind {
	case "bark":
		payload = map[string]string{"title": noticeTitle(r), "body": text, "group": "account-ops"}
	case "wecom", "dingtalk":
		payload = map[string]any{"msgtype": "text", "text": map[string]string{"content": text}}
		if kind == "dingtalk" && secret != "" {
			ts := strconv.FormatInt(now.UnixMilli(), 10)
			mac := hmac.New(sha256.New, []byte(secret))
			_, _ = mac.Write([]byte(ts + "\n" + secret))
			query := u.Query()
			query.Set("timestamp", ts)
			query.Set("sign", base64.StdEncoding.EncodeToString(mac.Sum(nil)))
			u.RawQuery = query.Encode()
		}
	case "feishu":
		content, err := json.Marshal(map[string]string{"text": text})
		if err != nil {
			return nil, nil, nil, err
		}
		message := map[string]any{"msg_type": "text", "content": json.RawMessage(content)}
		if secret != "" {
			ts := strconv.FormatInt(now.Unix(), 10)
			mac := hmac.New(sha256.New, []byte(ts+"\n"+secret))
			message["timestamp"], message["sign"] = ts, base64.StdEncoding.EncodeToString(mac.Sum(nil))
		}
		payload = message
	case "webhook":
		payload = map[string]any{
			"event": r.Event, "delivery_id": r.ID, "subject": r.SubjectKey, "metric": r.Metric,
			"value": r.Value, "unit": r.Unit, "observed_at": r.ObservedAt, "text": text,
		}
	default:
		return nil, nil, nil, ErrNoticeDestination
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, nil, nil, err
	}
	headers := http.Header{"Content-Type": {"application/json; charset=utf-8"}}
	if kind == "webhook" && secret != "" {
		ts := strconv.FormatInt(now.Unix(), 10)
		mac := hmac.New(sha256.New, []byte(secret))
		_, _ = mac.Write([]byte(ts + "."))
		_, _ = mac.Write(body)
		headers.Set("X-Account-Ops-Timestamp", ts)
		headers.Set("X-Account-Ops-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	}
	return u, body, headers, nil
}

func sendNoticeHTTP(ctx context.Context, client *http.Client, kind, raw, secret string, r NoticeRecord, now time.Time) noticeDeliveryResult {
	u, body, headers, err := buildNoticeWebhook(kind, raw, secret, r, now)
	if err != nil {
		return noticeDeliveryResult{status: "failed", code: "configuration_unavailable"}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return noticeDeliveryResult{status: "failed", code: "configuration_unavailable"}
	}
	req.Header, req.GetBody = headers, nil
	noRedirect := *client
	noRedirect.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := noRedirect.Do(req)
	if err != nil {
		if errors.Is(err, ErrNoticeDestination) {
			return noticeDeliveryResult{status: "failed", code: "destination_blocked"}
		}
		return noticeDeliveryResult{status: "uncertain", code: "result_unknown"}
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		delay := noticeRetryDelay(resp.Header.Get("Retry-After"), now)
		return noticeDeliveryResult{status: "retry", code: "rate_limited", retry: delay}
	case resp.StatusCode >= 500 || resp.StatusCode == http.StatusRequestTimeout:
		return noticeDeliveryResult{status: "uncertain", code: "result_unknown"}
	case resp.StatusCode < 200 || resp.StatusCode >= 300:
		return noticeDeliveryResult{status: "failed", code: "destination_rejected"}
	case kind == "webhook":
		return noticeDeliveryResult{status: "sent", code: "accepted"}
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, noticeMaxResponse+1))
	if err != nil || len(data) > noticeMaxResponse {
		return noticeDeliveryResult{status: "uncertain", code: "result_unknown"}
	}
	return noticeRobotResult(kind, data)
}

func noticeRobotResult(kind string, data []byte) noticeDeliveryResult {
	if kind == "bark" && len(bytes.TrimSpace(data)) == 0 {
		return noticeDeliveryResult{status: "sent", code: "accepted"}
	}
	var result struct {
		Code       *int `json:"code"`
		ErrCode    *int `json:"errcode"`
		StatusCode *int `json:"StatusCode"`
	}
	var code *int
	var success int
	if json.Unmarshal(data, &result) == nil {
		switch kind {
		case "bark":
			code, success = result.Code, http.StatusOK
		case "feishu":
			code = result.Code
			if code == nil {
				code = result.StatusCode
			}
		default:
			code = result.ErrCode
		}
	}
	if code == nil {
		return noticeDeliveryResult{status: "uncertain", code: "result_unknown"}
	}
	if *code != success {
		return noticeDeliveryResult{status: "failed", code: "destination_rejected"}
	}
	return noticeDeliveryResult{status: "sent", code: "accepted"}
}

func noticeRetryDelay(raw string, now time.Time) time.Duration {
	delay := time.Minute
	if seconds, err := strconv.ParseInt(raw, 10, 32); err == nil {
		delay = time.Duration(seconds) * time.Second
	} else if deadline, err := http.ParseTime(raw); err == nil {
		delay = deadline.Sub(now)
	}
	if delay < time.Minute {
		return time.Minute
	}
	if delay > time.Hour {
		return time.Hour
	}
	return delay
}
