package service

import (
	"context"
	"errors"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	hub "sources.local/modelhub"
)

// Each account must advertise the same offer. A failed page is not an
// authoritative removal, and never extends the existing discovery lifetime.
func (m *ModelHub) discoverCatalog(ctx context.Context, accounts []*Account) ([]hub.Model, error) {
	var common []hub.Model
	for i, a := range accounts {
		pages := make(map[string][]byte)
		for _, path := range hub.CatalogPaths() {
			body, err := m.fetchCatalogPage(ctx, a.ID, path, HubAccountRef(a))
			if err != nil {
				return nil, errHubCatalogUnavailable
			}
			pages[path] = body
		}
		models, err := hub.ParseCatalog(pages)
		if err != nil {
			return nil, errHubCatalogUnavailable
		}
		if i == 0 {
			common = models
		} else {
			common = hub.CommonCatalog(common, models)
		}
	}
	return common, nil
}

func (m *ModelHub) SyncHubCatalog(ctx context.Context, groupID int64) (hub.Catalog, error) {
	binding, bound := m.Binding(groupID)
	if !bound {
		return hub.Catalog{}, errHubCatalogMissing
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	started := time.Now().UTC().Truncate(time.Microsecond)
	group, err := m.catalogGroup(ctx, groupID)
	if err != nil {
		return hub.Catalog{}, err
	}
	accounts, digest, err := m.catalogAccounts(ctx, binding)
	if err != nil || len(accounts) == 0 || len(accounts) != len(binding.AccountIDs) || group.Platform != PlatformOpenAI || group.SubscriptionType != SubscriptionTypeStandard {
		return hub.Catalog{}, errHubCatalogUnavailable
	}
	models, err := m.discoverCatalog(ctx, accounts)
	if err != nil {
		return hub.Catalog{}, err
	}
	_, current, err := m.catalogAccounts(ctx, binding)
	if err != nil || digest != current {
		return hub.Catalog{}, errHubCatalogChanged
	}
	// Reapply the same observation on a concurrent operator edit. Never
	// overwrite a newer discovery, even if this request took longer.
	for range 3 {
		row, err := m.readCatalog(ctx, binding)
		if err != nil {
			return hub.Catalog{}, err
		}
		if !row.SyncedAt.Before(started) {
			return hub.Catalog{}, errHubCatalogChanged
		}
		row.Models = hub.MergeCatalog(row.Models, models, digest == row.bindingDigest)
		row.Name, row.SyncedAt, row.bindingDigest = group.Name, started, digest
		err = m.writeCatalog(ctx, row)
		if errors.Is(err, errHubCatalogChanged) {
			continue
		}
		if err != nil {
			return hub.Catalog{}, err
		}
		return row.admin(), nil
	}
	return hub.Catalog{}, errHubCatalogChanged
}

func (m *ModelHub) SyncAll(ctx context.Context) {
	if m == nil {
		return
	}
	for _, binding := range m.Bindings() {
		if ctx.Err() != nil {
			return
		}
		if _, err := m.SyncHubCatalog(ctx, binding.GroupID); err != nil && ctx.Err() == nil && !errors.Is(err, errHubCatalogChanged) {
			logger.L().Warn("model catalog refresh unavailable")
		}
	}
}
