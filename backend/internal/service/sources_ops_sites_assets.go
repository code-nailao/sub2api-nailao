package service

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/pagination"
)

type SourcesOpsSiteAsset struct {
	SourcesOpsSiteAssetKey
	Name      string `json:"name,omitempty"`
	SiteID    int64  `json:"site_id,omitempty"`
	Available bool   `json:"available"`
}

type SourcesOpsSiteAssetFilters struct {
	SourcesOpsSitePagination
	Kind  string
	Query string
	// When present, return this site's explicit links, including references
	// to records that have since been removed from the existing systems.
	AssignedSiteID int64
}

func sourcesOpsSiteWalletRegistry(ctx context.Context, wallets *WalletOverviewService) (WalletRegistry, error) {
	if wallets == nil || wallets.registry == nil {
		return WalletRegistry{}, ErrSourcesOpsSiteUnavailable
	}
	return wallets.registry.Read(ctx)
}

func (s *AccountOperationsService) sourcesOpsSiteAssetsExist(ctx context.Context, overview *WalletOverviewService, keys []SourcesOpsSiteAssetKey) (map[SourcesOpsSiteAssetKey]bool, error) {
	found := make(map[SourcesOpsSiteAssetKey]bool)
	ids := make([]int64, 0, len(keys))
	var wallets []SourcesOpsSiteAssetKey
	for _, key := range keys {
		if !key.valid() {
			return nil, ErrSourcesOpsSiteInvalid
		}
		if key.Kind == "wallet" {
			wallets = append(wallets, key)
		} else {
			id, _ := strconv.ParseInt(key.Key, 10, 64)
			ids = append(ids, id)
		}
	}
	if len(wallets) > 0 {
		registry, err := sourcesOpsSiteWalletRegistry(ctx, overview)
		if err != nil {
			return nil, err
		}
		for _, key := range wallets {
			_, found[key] = registry.Profiles[key.Key]
		}
	}
	if len(ids) > 0 {
		if s.accounts == nil {
			return nil, ErrSourcesOpsSiteUnavailable
		}
		accounts, err := s.accounts.GetByIDs(ctx, ids)
		if err != nil {
			return nil, err
		}
		for _, a := range accounts {
			if a != nil {
				found[SourcesOpsSiteAssetKey{Kind: "account", Key: strconv.FormatInt(a.ID, 10)}] = true
			}
		}
	}
	return found, nil
}

func (s *AccountOperationsService) ListSourcesOpsSiteAssets(ctx context.Context, overview *WalletOverviewService, filter SourcesOpsSiteAssetFilters) (SourcesOpsSitePage[SourcesOpsSiteAsset], error) {
	var empty SourcesOpsSitePage[SourcesOpsSiteAsset]
	query, valid := sourcesOpsSiteText(filter.Query, sourcesOpsSiteSearchLimit, false, false)
	if !filter.valid() || !valid || filter.Kind != "wallet" && filter.Kind != "account" ||
		filter.AssignedSiteID < 0 || filter.AssignedSiteID > 0 && query != "" {
		return empty, ErrSourcesOpsSiteInvalid
	}
	db, err := s.sourcesOpsSitesDB()
	if err != nil {
		return empty, err
	}
	if filter.AssignedSiteID > 0 {
		if err := s.sourcesOpsSiteRequireID(ctx, filter.AssignedSiteID); err != nil {
			return empty, err
		}
	}
	owners, err := readSourcesOpsSiteOwners(ctx, db, filter.Kind, filter.AssignedSiteID)
	if err != nil {
		return empty, err
	}
	page := filter.SourcesOpsSitePagination
	items := make([]SourcesOpsSiteAsset, 0)
	if filter.Kind == "wallet" {
		registry, err := sourcesOpsSiteWalletRegistry(ctx, overview)
		if err != nil {
			return empty, err
		}
		query = strings.ToLower(query)
		for id, wallet := range registry.Profiles {
			key := SourcesOpsSiteAssetKey{Kind: "wallet", Key: id}
			if !key.valid() || filter.AssignedSiteID > 0 && owners[key] == 0 ||
				!strings.Contains(strings.ToLower(wallet.Name), query) && !strings.Contains(strings.ToLower(id), query) {
				continue
			}
			items = append(items, SourcesOpsSiteAsset{SourcesOpsSiteAssetKey: key, Name: wallet.Name, SiteID: owners[key], Available: true})
		}
		if filter.AssignedSiteID > 0 {
			for key, site := range owners {
				if _, exists := registry.Profiles[key.Key]; !exists {
					items = append(items, SourcesOpsSiteAsset{SourcesOpsSiteAssetKey: key, SiteID: site})
				}
			}
		}
		slices.SortFunc(items, func(a, b SourcesOpsSiteAsset) int {
			return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.Key, b.Key))
		})
		return sourcesOpsSitePage(items, page), nil
	}
	if s.accounts == nil {
		return empty, ErrSourcesOpsSiteUnavailable
	}
	if filter.AssignedSiteID == 0 {
		accounts, result, err := s.accounts.ListWithFilters(ctx, pagination.PaginationParams{
			Page: page.Page, PageSize: page.Size, SortBy: "name", SortOrder: pagination.SortOrderAsc,
		}, "", "", "", query, 0, "")
		if err != nil {
			return empty, err
		}
		for _, account := range accounts {
			key := SourcesOpsSiteAssetKey{Kind: "account", Key: strconv.FormatInt(account.ID, 10)}
			items = append(items, SourcesOpsSiteAsset{SourcesOpsSiteAssetKey: key, Name: account.Name, SiteID: owners[key], Available: true})
		}
		return sourcesOpsSitePersistedPage(items, int(result.Total), page), nil
	}

	for key, siteID := range owners {
		items = append(items, SourcesOpsSiteAsset{SourcesOpsSiteAssetKey: key, SiteID: siteID})
	}
	slices.SortFunc(items, func(a, b SourcesOpsSiteAsset) int {
		return cmp.Or(cmp.Compare(len(a.Key), len(b.Key)), cmp.Compare(a.Key, b.Key))
	})
	out := sourcesOpsSitePage(items, page)
	if len(out.Items) == 0 {
		return out, nil
	}
	ids := make([]int64, 0, len(out.Items))
	for _, item := range out.Items {
		if item.valid() {
			id, _ := strconv.ParseInt(item.Key, 10, 64)
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	accounts, err := s.accounts.GetByIDs(ctx, ids)
	if err != nil {
		return empty, err
	}
	names := make(map[string]string, len(accounts))
	for _, account := range accounts {
		if account != nil {
			names[strconv.FormatInt(account.ID, 10)] = account.Name
		}
	}
	for i := range out.Items {
		item := &out.Items[i]
		item.Name, item.Available = names[item.Key]
	}
	return out, nil
}
