package service

import (
	"net/http"
	"strings"
	"unicode/utf8"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"golang.org/x/net/http/httpguts"
)

// AccountExtraUpstreamRequestIDHeader 是账户 extra 中的键，值为直接上游声明请求标识的响应头名。
// 未指定时不记录上游请求标识。
const AccountExtraUpstreamRequestIDHeader = "upstream_request_id_header"

const (
	maxUpstreamRequestIDHeaderNameLen = 64
	// maxUsageUpstreamRequestIDLen 与 usage_logs.upstream_request_id VARCHAR(128) 对齐。
	maxUsageUpstreamRequestIDLen = 128
)

// UpstreamRequestIDHeaderName 返回账户指定的上游请求标识头名，未指定时为空串。
func UpstreamRequestIDHeaderName(account *Account) string {
	if account == nil {
		return ""
	}
	return strings.TrimSpace(account.GetExtraString(AccountExtraUpstreamRequestIDHeader))
}

// UpstreamRequestIDFromHeaders 从直接上游的响应头解析请求标识。
// 只读账户指定的头；账户未指定头名时恒为空串。
func UpstreamRequestIDFromHeaders(account *Account, h http.Header) string {
	if len(h) == 0 {
		return ""
	}
	name := UpstreamRequestIDHeaderName(account)
	if name == "" {
		return ""
	}
	return accountSafeRequestID(account, strings.TrimSpace(h.Get(name)))
}

// Check the complete value before any truncation. Opaque credentials can look
// like ordinary IDs, including when a relay adds its own prefix or suffix.
func accountSafeRequestID(account *Account, id string) string {
	if account == nil || id == "" {
		return id
	}
	for _, key := range SensitiveCredentialKeys {
		if secret := strings.TrimSpace(account.GetCredential(key)); secret != "" && strings.Contains(id, secret) {
			return ""
		}
	}
	if accessKey := strings.TrimSpace(account.GetCredential("aws_access_key_id")); accessKey != "" && strings.Contains(id, accessKey) {
		return ""
	}
	return id
}

// Keep a refused ID distinct from a genuinely missing one. Some transports
// remove the value before constructing the result. Others pass the original
// headers and may wrap the upstream ID in a media task prefix.
func requestIDWasRedacted(a *Account, h http.Header, id string) bool {
	id = strings.TrimSpace(id)
	if id != "" {
		return accountSafeRequestID(a, id) == ""
	}
	for name, values := range h {
		if requestIDHeaderIndex(name) < 0 {
			continue
		}
		if values == nil {
			return true
		}
		for _, v := range values {
			if v != "" && accountSafeRequestID(a, v) == "" {
				return true
			}
		}
	}
	return false
}

// The same header can otherwise reach diagnostics twice, as the upstream ID
// and as the usage correlation ID. Copy only on a match, sharing the original
// body and leaving the transport's response and request untouched.
func accountSafeIDResponse(a *Account, req *http.Request, resp *http.Response) *http.Response {
	if resp == nil {
		return nil
	}
	out := resp
	for key, values := range resp.Header {
		if requestIDHeaderIndex(key) < 0 {
			continue
		}
		for _, id := range values {
			if id == "" || (accountSafeRequestID(a, id) != "" && !requestIDEchoesAuth(req, id)) {
				continue
			}
			if out == resp {
				copy := *resp
				copy.Header = resp.Header.Clone()
				out = &copy
			}
			// Also drop case aliases: a second spelling must not become a
			// single-value candidate just because the first one was rejected.
			for alias := range out.Header {
				if strings.EqualFold(alias, key) {
					delete(out.Header, alias)
				}
			}
			// The original name with a nil slice is a value-free tombstone.
			// Header.Clone preserves it, while Get and HTTP serialization omit it.
			out.Header[http.CanonicalHeaderKey(key)] = nil
			break
		}
	}
	return out
}

// A short-lived authorization token can differ from the stored credential.
func requestIDEchoesAuth(req *http.Request, id string) bool {
	if req == nil {
		return false
	}
	for _, key := range []string{"Authorization", "X-API-Key", "X-Goog-API-Key", "X-Amz-Security-Token"} {
		value := strings.TrimSpace(req.Header.Get(key))
		if key == "Authorization" {
			if _, token, ok := strings.Cut(value, " "); ok {
				value = strings.TrimSpace(token)
			}
		}
		if value != "" && strings.Contains(id, value) {
			return true
		}
	}
	return false
}

// Usage evidence is assembled independently of the configured usage log ID.
// Filter its optional header at the shared write boundary without mutating the
// caller's evidence, billing identifiers, or amounts.
func accountSafeRequestIDEvidence(account *Account, evidence *UsageEvidence) *UsageEvidence {
	if evidence == nil || evidence.UpstreamRequestID == "" || accountSafeRequestID(account, evidence.UpstreamRequestID) != "" {
		return evidence
	}
	safe := *evidence
	safe.UpstreamRequestID = ""
	return &safe
}

// usageUpstreamRequestIDPtr 生成落库到 usage_logs.upstream_request_id 的值。
// WS 轮次没有 HTTP 响应头，保持 nil；超长时截断到列宽而不是让整条用量行失败。
func usageUpstreamRequestIDPtr(account *Account, h http.Header, wsMode bool) *string {
	if wsMode {
		return nil
	}
	observeRequestIDHeaders(account, h, requestIDSourceGateway)
	id := UpstreamRequestIDFromHeaders(account, h)
	if id == "" {
		return nil
	}
	if len(id) > maxUsageUpstreamRequestIDLen {
		id = id[:maxUsageUpstreamRequestIDLen]
		for len(id) > 0 && !utf8.ValidString(id) {
			id = id[:len(id)-1]
		}
	}
	if id == "" {
		return nil
	}
	return &id
}

// ValidateUpstreamRequestIDHeaderExtra 校验并规范化 extra 中的上游请求标识头名：
// 必须是合法的 HTTP 头字段名且不超过 64 字节；空白值视为未指定并从 extra 中移除。
func ValidateUpstreamRequestIDHeaderExtra(extra map[string]any) error {
	if extra == nil {
		return nil
	}
	raw, ok := extra[AccountExtraUpstreamRequestIDHeader]
	if !ok || raw == nil {
		return nil
	}
	name, ok := raw.(string)
	if !ok {
		return infraerrors.BadRequest("INVALID_UPSTREAM_REQUEST_ID_HEADER",
			"upstream_request_id_header must be a string")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		delete(extra, AccountExtraUpstreamRequestIDHeader)
		return nil
	}
	if len(name) > maxUpstreamRequestIDHeaderNameLen || !httpguts.ValidHeaderFieldName(name) {
		return infraerrors.BadRequest("INVALID_UPSTREAM_REQUEST_ID_HEADER",
			"upstream_request_id_header must be a valid HTTP header name of at most 64 bytes")
	}
	extra[AccountExtraUpstreamRequestIDHeader] = name
	return nil
}
