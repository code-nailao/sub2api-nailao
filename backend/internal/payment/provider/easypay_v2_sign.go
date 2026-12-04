package provider

import (
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	easyPayV2SignType = "RSA"
	easyPayV2MaxSkew  = 300 // seconds, as checked by the V2 SDK
)

var (
	errEasyPayV2Signature = errors.New("invalid easypay V2 platform signature")
	errEasyPayV2Timestamp = errors.New("invalid or stale easypay V2 timestamp")
	errEasyPayV2Response  = errors.New("invalid easypay V2 response")
)

type easyPayV2Credentials struct {
	merchant *rsa.PrivateKey
	platform *rsa.PublicKey
}

func newEasyPayV2Credentials(cfg map[string]string) (*easyPayV2Credentials, error) {
	pid, err := strconv.ParseUint(cfg["pid"], 10, 64)
	if err != nil || pid == 0 || strconv.FormatUint(pid, 10) != cfg["pid"] {
		return nil, errors.New("easypay V2 requires a numeric merchant ID")
	}
	merchant := easyPayV2PrivateKey(cfg["merchantPrivateKey"])
	if merchant == nil {
		return nil, errors.New("easypay V2 requires a valid merchant RSA private key of at least 2048 bits")
	}
	platform := easyPayV2PublicKey(cfg["platformPublicKey"])
	if platform == nil {
		return nil, errors.New("easypay V2 requires a valid platform RSA public key of at least 2048 bits")
	}
	return &easyPayV2Credentials{merchant: merchant, platform: platform}, nil
}

func easyPayV2PrivateKey(text string) *rsa.PrivateKey {
	der := easyPayV2KeyDER(text, "PRIVATE KEY", "RSA PRIVATE KEY")
	if der == nil {
		return nil
	}
	key, err := x509.ParsePKCS1PrivateKey(der)
	if err != nil {
		value, err := x509.ParsePKCS8PrivateKey(der)
		if err != nil {
			return nil
		}
		key, _ = value.(*rsa.PrivateKey)
	}
	if key == nil || key.N.BitLen() < 2048 || key.Validate() != nil {
		return nil
	}
	return key
}

func easyPayV2PublicKey(text string) *rsa.PublicKey {
	der := easyPayV2KeyDER(text, "PUBLIC KEY", "RSA PUBLIC KEY")
	if der == nil {
		return nil
	}
	key, err := x509.ParsePKCS1PublicKey(der)
	if err != nil {
		value, err := x509.ParsePKIXPublicKey(der)
		if err != nil {
			return nil
		}
		key, _ = value.(*rsa.PublicKey)
	}
	if key == nil || key.N.BitLen() < 2048 || key.E < 3 || key.E%2 == 0 {
		return nil
	}
	return key
}

func easyPayV2KeyDER(text string, labels ...string) []byte {
	text = strings.TrimSpace(text)
	if text == "" || len(text) > 16<<10 {
		return nil
	}
	if strings.HasPrefix(text, "-----BEGIN ") {
		block, rest := pem.Decode([]byte(text))
		if block == nil || len(block.Headers) != 0 || strings.TrimSpace(string(rest)) != "" {
			return nil
		}
		for _, label := range labels {
			if block.Type == label && strings.HasPrefix(text, "-----BEGIN "+label+"-----") {
				return block.Bytes
			}
		}
		return nil
	}
	text = strings.NewReplacer(" ", "", "\t", "", "\r", "", "\n", "").Replace(text)
	der, err := base64.StdEncoding.Strict().DecodeString(text)
	if err != nil {
		return nil
	}
	return der
}

// V2 signs the original values before URL encoding. Trim only for the SDK's
// emptiness test, and keep the literal string "0" in the signature.
func easyPayV2SigningText(params map[string]string) string {
	keys := make([]string, 0, len(params))
	for k, v := range params {
		if k != "sign" && k != "sign_type" && strings.Trim(v, " \t\n\r\v\x00") != "" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	var out strings.Builder
	for i, k := range keys {
		if i != 0 {
			_ = out.WriteByte('&')
		}
		_, _ = out.WriteString(k)
		_ = out.WriteByte('=')
		_, _ = out.WriteString(params[k])
	}
	return out.String()
}

func (c *easyPayV2Credentials) sign(params map[string]string, now time.Time) error {
	params["timestamp"] = strconv.FormatInt(now.Unix(), 10)
	params["sign_type"] = easyPayV2SignType
	digest := sha256.Sum256([]byte(easyPayV2SigningText(params)))
	signature, err := rsa.SignPKCS1v15(nil, c.merchant, crypto.SHA256, digest[:])
	if err != nil {
		return errors.New("cannot sign easypay V2 request")
	}
	params["sign"] = base64.StdEncoding.EncodeToString(signature)
	return nil
}

func (c *easyPayV2Credentials) verify(params map[string]string, now time.Time) error {
	if typ, ok := params["sign_type"]; ok && typ != easyPayV2SignType {
		return errEasyPayV2Signature
	}
	stamp := params["timestamp"]
	if len(stamp) != 10 || stamp[0] < '1' || stamp[0] > '9' {
		return errEasyPayV2Timestamp
	}
	seconds, err := strconv.ParseInt(stamp, 10, 64)
	if err != nil || seconds < now.Unix()-easyPayV2MaxSkew || seconds > now.Unix()+easyPayV2MaxSkew {
		return errEasyPayV2Timestamp
	}
	signed := params["sign"]
	if len(signed) != base64.StdEncoding.EncodedLen(c.platform.Size()) {
		return errEasyPayV2Signature
	}
	signature, err := base64.StdEncoding.Strict().DecodeString(signed)
	if err != nil || len(signature) != c.platform.Size() {
		return errEasyPayV2Signature
	}
	digest := sha256.Sum256([]byte(easyPayV2SigningText(params)))
	if rsa.VerifyPKCS1v15(c.platform, crypto.SHA256, digest[:], signature) != nil {
		return errEasyPayV2Signature
	}
	return nil
}

// Only top-level scalars participate. Never interpret an unsigned nested
// object as order evidence. Callers validate the types of fields they consume.
func easyPayV2ResponseParams(body []byte, checkout bool) (map[string]string, map[string]json.RawMessage, error) {
	if !utf8.Valid(body) {
		return nil, nil, errEasyPayV2Response
	}
	fields, err := decodePaymentQueryObject(body, true)
	if err != nil {
		return nil, nil, errEasyPayV2Response
	}
	params := make(map[string]string, len(fields))
	for name, value := range fields {
		if !easyPayNotifyFieldName(name) || len(value) == 0 {
			return nil, nil, errEasyPayV2Response
		}
		switch value[0] {
		case '{', '[', 'n', 'f':
			// Objects, lists, null, and false are omitted by the SDK.
		case 't':
			params[name] = "1"
		case '"':
			var text string
			if err := json.Unmarshal(value, &text); err != nil {
				return nil, nil, errEasyPayV2Response
			}
			params[name] = text
		default:
			// Do not round a decimal or an identifier through float64.
			params[name] = string(value)
		}
		// A payment URL may contain query parameters. In creation responses
		// its signed value is bounded by the following required pay_type.
		// Keep other signing fields from changing those boundaries. Lookup
		// results and notifications have no exception for URL-like values.
		if checkout && "pay_info" < name && name < "pay_type" {
			return nil, nil, errEasyPayV2Response
		}
		if (!checkout || name != "pay_info") && !easyPayV2UnambiguousValue(params[name]) {
			return nil, nil, errEasyPayV2Response
		}
	}
	if raw := fields["sign_type"]; len(raw) > 0 && !easyPayV2String(fields, "sign_type") {
		return nil, nil, errEasyPayV2Signature
	}
	return params, fields, nil
}
