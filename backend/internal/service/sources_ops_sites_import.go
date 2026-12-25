package service

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"net/http"
	"slices"
	"strconv"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	sourcesOpsSiteImportLimit        = 50
	sourcesOpsSiteImportLinksPerSite = 20
	sourcesOpsSiteImportLinkLimit    = 200
)

var ErrSourcesOpsSiteImportChanged = infraerrors.New(http.StatusConflict, "site_import_changed", "The import could not be applied. Run the preview again")

type SourcesOpsSiteImportEntry struct {
	SourcesOpsSiteFields
	WalletIDs  []string `json:"wallet_ids,omitempty"`
	AccountIDs []int64  `json:"account_ids,omitempty"`
}

type SourcesOpsSiteImport struct {
	Sites []SourcesOpsSiteImportEntry `json:"sites"`
}

type SourcesOpsSiteImportApply struct {
	SourcesOpsSiteImport
	Expected []SourcesOpsSiteImportResult `json:"expected"`
}

type SourcesOpsSiteImportResult struct {
	Index  int    `json:"index"`
	Origin string `json:"origin,omitempty"`
	Status string `json:"status"`
	SiteID int64  `json:"site_id,omitempty"`
}

type sourcesOpsSiteImportPlan struct {
	fields SourcesOpsSiteFields
	keys   []SourcesOpsSiteAssetKey
	result SourcesOpsSiteImportResult
}

func sourcesOpsSiteImportInput(in SourcesOpsSiteImport) ([]sourcesOpsSiteImportPlan, error) {
	if len(in.Sites) == 0 || len(in.Sites) > sourcesOpsSiteImportLimit {
		return nil, ErrSourcesOpsSiteInvalid
	}
	plans := make([]sourcesOpsSiteImportPlan, len(in.Sites))
	origins := make(map[string]int)
	totalLinks := 0
	for i, item := range in.Sites {
		plan := &plans[i]
		plan.result = SourcesOpsSiteImportResult{Index: i + 1, Status: "ready"}
		fields, err := normalizeSourcesOpsSiteFields(item.SourcesOpsSiteFields)
		if err != nil {
			plan.result.Status = "invalid_site"
			continue
		}
		plan.fields, plan.result.Origin = fields, fields.Origin
		if prior, exists := origins[fields.Origin]; exists {
			plans[prior].result.Status = "duplicate_origin"
			plan.result.Status = "duplicate_origin"
		} else {
			origins[fields.Origin] = i
		}
		count := len(item.WalletIDs) + len(item.AccountIDs)
		totalLinks += count
		if count > sourcesOpsSiteImportLinksPerSite {
			plan.result.Status = "invalid_asset"
			continue
		}
		for _, key := range item.WalletIDs {
			plan.keys = append(plan.keys, SourcesOpsSiteAssetKey{Kind: "wallet", Key: key})
		}
		for _, id := range item.AccountIDs {
			plan.keys = append(plan.keys, SourcesOpsSiteAssetKey{Kind: "account", Key: strconv.FormatInt(id, 10)})
		}
		seen := make(map[SourcesOpsSiteAssetKey]bool)
		for _, key := range plan.keys {
			if !key.valid() || seen[key] {
				plan.result.Status = "invalid_asset"
				break
			}
			seen[key] = true
		}
	}
	if totalLinks > sourcesOpsSiteImportLinkLimit {
		return nil, ErrSourcesOpsSiteInvalid
	}
	return plans, nil
}

func (s *AccountOperationsService) prepareSourcesOpsSiteImport(ctx context.Context, wallets *WalletOverviewService, in SourcesOpsSiteImport) ([]sourcesOpsSiteImportPlan, error) {
	plans, err := sourcesOpsSiteImportInput(in)
	if err != nil {
		return nil, err
	}
	catalog, err := s.readSourcesOpsSiteCatalog(ctx)
	if err != nil {
		return nil, err
	}
	existing := make(map[string]int64, len(catalog.sites))
	for _, site := range catalog.sites {
		existing[site.Origin] = site.ID
	}
	requested := make(map[SourcesOpsSiteAssetKey]int)
	allKeys := make([]SourcesOpsSiteAssetKey, 0)
	for i := range plans {
		plan := &plans[i]
		if plan.result.Status != "ready" {
			continue
		}
		if id := existing[plan.result.Origin]; id != 0 {
			plan.result.Status, plan.result.SiteID = "existing", id
			continue
		}
		for _, key := range plan.keys {
			if catalog.owners[key] != 0 {
				plan.result.Status = "asset_owned"
			}
			if previous, ok := requested[key]; ok {
				plans[previous].result.Status = "duplicate_asset"
				plan.result.Status = "duplicate_asset"
			} else {
				requested[key] = i
				allKeys = append(allKeys, key)
			}
		}
	}
	found, err := s.sourcesOpsSiteAssetsExist(ctx, wallets, allKeys)
	if err != nil {
		return nil, err
	}
	for i := range plans {
		plan := &plans[i]
		if plan.result.Status == "ready" {
			for _, key := range plan.keys {
				if !found[key] {
					plan.result.Status = "asset_missing"
					break
				}
			}
		}
	}
	return plans, nil
}

func (s *AccountOperationsService) PreviewSourcesOpsSiteImport(ctx context.Context, wallets *WalletOverviewService, in SourcesOpsSiteImport) ([]SourcesOpsSiteImportResult, error) {
	plans, err := s.prepareSourcesOpsSiteImport(ctx, wallets, in)
	if err != nil {
		return nil, err
	}
	return sourcesOpsSiteImportResults(plans), nil
}

func (s *AccountOperationsService) ApplySourcesOpsSiteImport(ctx context.Context, wallets *WalletOverviewService, in SourcesOpsSiteImportApply) ([]SourcesOpsSiteImportResult, error) {
	plans, err := s.prepareSourcesOpsSiteImport(ctx, wallets, in.SourcesOpsSiteImport)
	if err != nil {
		return nil, err
	}
	if !slices.Equal(in.Expected, sourcesOpsSiteImportResults(plans)) {
		return nil, ErrSourcesOpsSiteImportChanged
	}
	var ready []*sourcesOpsSiteImportPlan
	for i := range plans {
		plan := &plans[i]
		switch plan.result.Status {
		case "ready":
			ready = append(ready, plan)
		case "existing":
		default:
			return nil, ErrSourcesOpsSiteImportChanged
		}
	}
	if len(ready) == 0 {
		return sourcesOpsSiteImportResults(plans), nil
	}
	slices.SortFunc(ready, func(a, b *sourcesOpsSiteImportPlan) int { return cmp.Compare(a.fields.Origin, b.fields.Origin) })
	err = s.sourcesOpsSitesTransaction(ctx, func(tx *sql.Tx) error {
		for _, plan := range ready {
			site, err := insertSourcesOpsSite(ctx, tx, plan.fields)
			if errors.Is(err, sql.ErrNoRows) {
				// Another writer registered this origin after validation. Do
				// not report the preview as applied or attach anything to it.
				return ErrSourcesOpsSiteImportChanged
			}
			if err != nil {
				return err
			}
			for _, key := range plan.keys {
				if _, err := attachSourcesOpsSiteAsset(ctx, tx, site.ID, key); err != nil {
					if errors.Is(err, ErrSourcesOpsSiteAssetOwned) {
						return ErrSourcesOpsSiteImportChanged
					}
					return err
				}
			}
			if err := sourcesOpsSiteActivity(ctx, tx, site.ID, "site_imported"); err != nil {
				return err
			}
			plan.result.Status, plan.result.SiteID = "created", site.ID
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return sourcesOpsSiteImportResults(plans), nil
}

func sourcesOpsSiteImportResults(plans []sourcesOpsSiteImportPlan) []SourcesOpsSiteImportResult {
	items := make([]SourcesOpsSiteImportResult, 0, len(plans))
	for _, plan := range plans {
		items = append(items, plan.result)
	}
	return items
}
