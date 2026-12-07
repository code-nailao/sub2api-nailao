package service

import (
	"net/http"
	"strconv"
	"strings"
	"unicode"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const walletQueryKeyField = "query_key_encrypted"

// WalletQueryCredential is write-only. Empty mode preserves the saved mode;
// empty Key in custom mode keeps the existing encrypted key on the same origin.
type WalletQueryCredential struct {
	Mode string `json:"key_mode"`
	Key  string `json:"query_key"`
}

var (
	ErrWalletQueryKeyInvalid     = infraerrors.BadRequest("wallet_query_key_invalid", "Select a valid query credential and provide a key when needed")
	ErrWalletQueryKeyUnavailable = infraerrors.New(http.StatusServiceUnavailable, "wallet_query_key_unavailable", "The saved balance query credential is unavailable")
)

func accountWalletKeyCiphertext(a *Account) string {
	if a == nil {
		return ""
	}
	config, _ := a.Extra[AccountWalletConfigExtraKey].(map[string]any)
	value, _ := config[walletQueryKeyField].(string)
	return value
}

func validWalletQueryKey(key string) bool {
	return key != "" && len(key) <= 1024 && !strings.ContainsFunc(key, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) })
}

func walletKeyPrefix(a *Account) string {
	return "sub2api-wallet-query:" + strconv.FormatInt(a.ID, 10) + ":"
}

func (s *AccountWalletReader) queryCredential(a *Account, options ...WalletQueryCredential) (string, string, error) {
	input := WalletQueryCredential{}
	if len(options) > 0 {
		input = options[0]
	}
	mode := input.Mode
	if mode == "" {
		mode = "account"
		if accountWalletKeyCiphertext(a) != "" {
			mode = "custom"
		}
	}
	if mode == "account" {
		if input.Key != "" {
			return "", "", ErrWalletQueryKeyInvalid
		}
		return mode, a.GetCredential("api_key"), nil
	}
	if mode != "custom" {
		return "", "", ErrWalletQueryKeyInvalid
	}
	key := strings.TrimSpace(input.Key)
	if input.Key != "" {
		if !validWalletQueryKey(key) {
			return "", "", ErrWalletQueryKeyInvalid
		}
		if s.encryptor == nil {
			return "", "", ErrWalletQueryKeyUnavailable
		}
		return mode, key, nil
	}
	ciphertext := accountWalletKeyCiphertext(a)
	if ciphertext == "" {
		return "", "", ErrWalletQueryKeyInvalid
	}
	if s.encryptor == nil {
		return "", "", ErrWalletQueryKeyUnavailable
	}
	clear, err := s.encryptor.Decrypt(ciphertext)
	if err != nil || !strings.HasPrefix(clear, walletKeyPrefix(a)) {
		return "", "", ErrWalletQueryKeyUnavailable
	}
	key = strings.TrimPrefix(clear, walletKeyPrefix(a))
	if !validWalletQueryKey(key) {
		return "", "", ErrWalletQueryKeyUnavailable
	}
	return mode, key, nil
}

// Only an explicitly entered key may be used to test a different origin.
// Check before decrypting the saved credential or starting an async query.
func (s *AccountWalletReader) queryCredentialForTarget(a *Account, target string, options ...WalletQueryCredential) (string, string, error) {
	input := WalletQueryCredential{}
	if len(options) > 0 {
		input = options[0]
	}
	if input.Key == "" && (input.Mode == "" || input.Mode == "custom") && accountWalletKeyCiphertext(a) != "" {
		saved, err := NormalizeAccountWalletURL(accountWalletCustomURL(a))
		if err != nil || saved != target {
			return "", "", ErrWalletQueryKeyInvalid
		}
	}
	return s.queryCredential(a, options...)
}

// Keep the pre-existing proof format for ordinary account-key queries.
func (s *AccountWalletReader) queryProof(a *Account, target, expires, mode, key string) string {
	parts := []string{"probe", AccountWalletIdentity(a), target, expires}
	if mode == "custom" || accountWalletKeyCiphertext(a) != "" {
		parts = append(parts, mode, key)
	}
	return s.walletSignature(parts...)
}
