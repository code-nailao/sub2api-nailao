package service

import (
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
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

// A context, queue or task ID is not an upstream header. A word shared
// with a credential is not evidence of an echo. Only the whole credential
// itself is unsafe without a matching response value.
func requestIDIsCredential(a *Account, id string) bool {
	if a == nil || id == "" {
		return false
	}
	for _, key := range SensitiveCredentialKeys {
		if id == strings.TrimSpace(a.GetCredential(key)) {
			return true
		}
	}
	return id == strings.TrimSpace(a.GetCredential("aws_access_key_id"))
}

type requestIDOrigin uint8

const (
	requestIDFromHTTP requestIDOrigin = iota
	requestIDFromContext
	requestIDFromTask
)

// Match the actual header before inspecting its value. A forced-looking
// prefix cannot authenticate a supplier's header. Audio wraps its header ID.
func requestIDWasRedacted(a *Account, h http.Header, id string) bool {
	return requestIDMatchesEcho(a, h, id, requestIDFromHTTP)
}

func requestIDUsesHeader(id, value string) bool {
	return value != "" && (id == value || id == "grok_audio:"+value || id == "grok-video:"+value)
}

func requestIDMatchesEcho(a *Account, h http.Header, id string, origin requestIDOrigin) bool {
	id = strings.TrimSpace(id)
	if requestIDIsCredential(a, id) {
		return true
	}
	for name, values := range h {
		if requestIDHeaderIndex(name) < 0 {
			continue
		}
		if len(values) == 0 {
			if id == "" {
				return true
			}
			// A task or turn has its own source. A non-nil empty slice also
			// confirms that the transport checked the independent context.
			if origin == requestIDFromTask || (origin == requestIDFromContext && values != nil) {
				continue
			}
			if accountSafeRequestID(a, id) == "" {
				return true
			}
			continue
		}
		for _, raw := range values {
			v := strings.TrimSpace(raw)
			if v == "" || (id != "" && !requestIDUsesHeader(id, v)) {
				continue
			}
			if accountSafeRequestID(a, v) == "" {
				return true
			}
		}
	}
	return false
}

// Compare context IDs before discarding the response values. No raw ID,
// secret or credential-derived identifier is added to the response.
func checkedRequestIDContext(req *http.Request, h http.Header, name string) bool {
	if req == nil {
		return false
	}
	found := false
	for _, key := range []ctxkey.Key{ctxkey.ClientRequestID, ctxkey.RequestID} {
		id, _ := req.Context().Value(key).(string)
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		found = true
		for alias, values := range h {
			if !strings.EqualFold(alias, name) {
				continue
			}
			for _, v := range values {
				if requestIDUsesHeader(id, strings.TrimSpace(v)) {
					return false
				}
			}
		}
	}
	return found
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
			// Both markers are omitted on the wire. Header.Clone preserves
			// nil (unknown context) versus empty (verified context).
			var marker []string
			if checkedRequestIDContext(req, resp.Header, key) {
				marker = []string{}
			}
			out.Header[http.CanonicalHeaderKey(key)] = marker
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
