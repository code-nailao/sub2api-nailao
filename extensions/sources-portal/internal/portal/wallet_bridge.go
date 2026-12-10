package portal

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
)

type WalletBridge struct {
	MainOrigin  string
	MainOrigins *MainOrigins
	Origin      string
	Token       string
	Client      *http.Client
	gate        chan struct{}
	lastSuccess atomic.Int64
}

const (
	walletBridgeResponseLimit = 4096
	walletSnapshotPath        = "/internal/sources-wallet/snapshot"
	walletSnapshotRejected    = "Invalid wallet snapshot"
)

func NewWalletBridge(origin, token string) *WalletBridge {
	return &WalletBridge{Origin: origin, Token: token, Client: &http.Client{Transport: &http.Transport{Proxy: nil, ResponseHeaderTimeout: 5 * time.Second, IdleConnTimeout: 60 * time.Second}, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, gate: make(chan struct{}, 1)}
}

func (b *WalletBridge) Push(ctx context.Context, store *Store) error {
	call, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	select {
	case b.gate <- struct{}{}:
	case <-call.Done():
		return ErrTransport
	}
	defer func() { <-b.gate }()
	origin, client := b.Origin, b.Client
	if b.MainOrigins != nil {
		var release func()
		origin, client, release = b.MainOrigins.lease(true)
		defer release()
	}
	store.mu.Lock()
	sources := []map[string]any{}
	var extendedSources []map[string]any
	for _, row := range store.state.Records {
		s := row.Source
		item := map[string]any{"id": s.ID, "name": s.Name, "origin": s.Origin, "account_id": s.AccountID, "revision": s.Revision, "threshold": s.Threshold, "threshold_unit": s.ThresholdUnit, "status": s.Status, "error": s.Error, "last_checked_at": s.LastCheckedAt, "next_check_at": s.NextCheckAt}
		if v := s.LastBalance; v != nil {
			item["last_balance"] = map[string]any{"account_id": v.AccountID, "remaining": v.Remaining, "unit": v.Unit, "checked_at": v.CheckedAt}
			if row.BalanceConversionID != "" {
				item["balance_conversion_id"] = row.BalanceConversionID
				extendedSources = append(extendedSources, item)
			}
		}
		sources = append(sources, item)
	}
	bindings := []map[string]any{}
	for _, v := range store.bindings.Bindings {
		if b.MainOrigin != "" && v.MainOrigin != b.MainOrigin {
			continue
		}
		bindings = append(bindings, map[string]any{"account_id": v.AccountID, "source_id": v.SourceID, "identity_marker": v.Marker, "revision": v.Revision})
	}
	store.mu.Unlock()
	payload := map[string]any{"generated_at": time.Now().UTC(), "sources": sources, "bindings": bindings}
	retryLegacy, err := b.pushSnapshot(call, origin, client, payload, len(extendedSources) > 0)
	if retryLegacy {
		// Older Main builds strictly decode the snapshot. Retry the original
		// shape only after the explicit pre-write schema rejection.
		for _, source := range extendedSources {
			delete(source, "balance_conversion_id")
		}
		_, err = b.pushSnapshot(call, origin, client, payload, false)
	}
	if err == nil {
		b.lastSuccess.Store(time.Now().Unix())
	}
	return err
}

func (b *WalletBridge) pushSnapshot(ctx context.Context, origin string, client *http.Client, payload map[string]any, allowLegacy bool) (retryLegacy bool, err error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return false, ErrResponse
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSuffix(origin, "/")+walletSnapshotPath, bytes.NewReader(body))
	if err != nil {
		return false, ErrTransport
	}
	req.Header.Set("Authorization", "Bearer "+b.Token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.GetBody = nil
	res, err := client.Do(req)
	if err != nil {
		return false, ErrTransport
	}
	defer res.Body.Close()
	mediaType, _, mediaErr := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if res.StatusCode != http.StatusOK {
		if allowLegacy && res.StatusCode == http.StatusBadRequest && mediaErr == nil && mediaType == "application/json" {
			raw, readErr := io.ReadAll(io.LimitReader(res.Body, walletBridgeResponseLimit+1))
			var rejection struct {
				Code    int    `json:"code"`
				Message string `json:"message"`
			}
			retryLegacy = readErr == nil && len(raw) <= walletBridgeResponseLimit && json.Unmarshal(raw, &rejection) == nil &&
				rejection.Code == http.StatusBadRequest && rejection.Message == walletSnapshotRejected
		} else {
			_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, walletBridgeResponseLimit))
		}
		return retryLegacy, ErrTransport
	}
	if mediaErr != nil || mediaType != "application/json" {
		return false, ErrResponse
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, walletBridgeResponseLimit+1))
	if err != nil {
		return false, ErrTransport
	}
	var receipt struct {
		Code *int `json:"code"`
		Data *struct {
			Synchronized bool `json:"synchronized"`
		} `json:"data"`
	}
	// Main's native envelope is required: an HTTP 200 SPA fallback or proxy
	// page is not evidence that the transactional snapshot was accepted.
	if len(raw) > walletBridgeResponseLimit || json.Unmarshal(raw, &receipt) != nil ||
		receipt.Code == nil || *receipt.Code != 0 || receipt.Data == nil || !receipt.Data.Synchronized {
		return false, ErrResponse
	}
	return false, nil
}

func (b *WalletBridge) Run(ctx context.Context, store *Store) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		_ = b.Push(ctx, store)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func managedWalletPath(method string, path string) bool {
	return method == "GET" && strings.HasPrefix(path, "/api/v1/admin/accounts/wallet-summaries?") || method == "PUT" && strings.HasPrefix(path, "/api/v1/admin/accounts/wallet-source-binding?")
}
