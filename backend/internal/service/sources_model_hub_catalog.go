package service

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	hub "sources.local/modelhub"
)

var (
	errHubCatalogMissing     = infraerrors.NotFound("MODEL_HUB_GROUP_MISSING", "Group is not configured for model discovery")
	errHubCatalogUnavailable = infraerrors.ServiceUnavailable("MODEL_HUB_CATALOG_UNAVAILABLE", "Model catalog is temporarily unavailable")
	errHubCatalogChanged     = infraerrors.Conflict("MODEL_HUB_CATALOG_CHANGED", "Model catalog has changed. Reload before saving")
	errHubCatalogInvalid     = infraerrors.BadRequest("MODEL_HUB_CATALOG_INVALID", "Review the model limits, verification and availability")
)

const hubCatalogLifetime = 24 * time.Hour

type hubCatalogRow struct {
	hub.Catalog
	bindingDigest string
}

func (s *hubCatalogRow) fresh() bool {
	age := time.Since(s.SyncedAt)
	return age >= 0 && age < hubCatalogLifetime
}

// No DB or transport details (including digests of unknown pricing fields)
// are echoed in an administrator response.
func (s *hubCatalogRow) admin() hub.Catalog {
	out := s.Catalog
	out.Models = slices.Clone(s.Models)
	for i := range out.Models {
		out.Models[i].Pricing = maps.Clone(s.Models[i].Pricing)
		delete(out.Models[i].Pricing, "_digest")
		delete(out.Models[i].Pricing, "_opaque_video_price")
	}
	return out
}

func (m *ModelHub) catalogGroup(ctx context.Context, id int64) (*Group, error) {
	if m.gateway == nil || m.gateway.channelService == nil || m.gateway.channelService.groupRepo == nil {
		return nil, errHubCatalogUnavailable
	}
	group, err := m.gateway.channelService.groupRepo.GetByIDLite(ctx, id)
	if errors.Is(err, ErrGroupNotFound) {
		return nil, errHubCatalogMissing
	}
	if err != nil || group == nil || group.ID != id {
		return nil, errHubCatalogUnavailable
	}
	return group, nil
}

func (m *ModelHub) readCatalog(ctx context.Context, binding HubBinding) (*hubCatalogRow, error) {
	if m.db == nil {
		return nil, errHubCatalogUnavailable
	}
	row := &hubCatalogRow{Catalog: hub.Catalog{GroupID: binding.GroupID, Icon: binding.Icon, Models: []hub.Model{}, Paused: true}}
	var raw []byte
	err := m.db.QueryRowContext(ctx, `SELECT revision, binding_digest, synced_at, paused, models
        FROM sources_model_hub_catalog WHERE group_id=$1`, binding.GroupID).
		Scan(&row.Revision, &row.bindingDigest, &row.SyncedAt, &row.Paused, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return row, nil
	}
	if err != nil || json.Unmarshal(raw, &row.Models) != nil || row.Models == nil {
		return nil, errHubCatalogUnavailable
	}
	return row, nil
}

// The read and network work run outside any transaction. A concurrent edit
// or sync changes the revision and prevents a stale snapshot replacing it.
func (m *ModelHub) writeCatalog(ctx context.Context, row *hubCatalogRow) error {
	models, err := json.Marshal(row.Models)
	if err != nil {
		return errHubCatalogInvalid
	}
	query := `UPDATE sources_model_hub_catalog SET binding_digest=$2, synced_at=$3, paused=$4, models=$5, revision=revision+1
        WHERE group_id=$1 AND revision=$6 RETURNING revision`
	args := []any{row.GroupID, row.bindingDigest, row.SyncedAt, row.Paused, string(models)}
	if row.Revision == 0 {
		query = `INSERT INTO sources_model_hub_catalog(group_id,binding_digest,synced_at,paused,models)
            VALUES($1,$2,$3,$4,$5) ON CONFLICT(group_id) DO NOTHING RETURNING revision`
	} else {
		args = append(args, row.Revision)
	}
	err = m.db.QueryRowContext(ctx, query, args...).Scan(&row.Revision)
	if errors.Is(err, sql.ErrNoRows) {
		return errHubCatalogChanged
	}
	if err != nil {
		return errHubCatalogUnavailable
	}
	return nil
}

func (m *ModelHub) HubCatalogs(ctx context.Context) ([]hub.Catalog, error) {
	out := []hub.Catalog{}
	if m == nil {
		return out, nil
	}
	for _, binding := range m.Bindings() {
		group, err := m.catalogGroup(ctx, binding.GroupID)
		if errors.Is(err, errHubCatalogMissing) {
			continue
		}
		if err != nil {
			return nil, err
		}
		row, err := m.readCatalog(ctx, binding)
		if err != nil {
			return nil, err
		}
		row.Name = group.Name
		out = append(out, row.admin())
	}
	return out, nil
}

// A configured account mapping is an explicit allowlist. Wildcards, aliases
// and normalized names cannot approve an offer with different billing terms.
func HubAccountAllows(a *Account, model string) bool {
	if a == nil || strings.Contains(model, "*") {
		return false
	}
	if model == "" {
		return true
	}
	switch rules := a.Credentials["model_mapping"].(type) {
	case nil:
		return true
	case map[string]any:
		target, _ := rules[model].(string)
		return len(rules) == 0 || target == model
	case map[string]string:
		return len(rules) == 0 || rules[model] == model
	default:
		return false
	}
}

// Replacing an account, endpoint or credential invalidates the review,
// even if the group and all public model names are unchanged.
func (m *ModelHub) catalogAccounts(ctx context.Context, binding HubBinding) ([]*Account, string, error) {
	if m.gateway == nil || m.gateway.accountRepo == nil || len(binding.AccountIDs) == 0 {
		return nil, "", errHubCatalogUnavailable
	}
	accounts, err := m.gateway.accountRepo.GetByIDs(ctx, binding.AccountIDs)
	if err != nil {
		return nil, "", errHubCatalogUnavailable
	}
	refs := make([]string, 0, len(accounts))
	eligible := make([]*Account, 0, len(accounts))
	for _, a := range accounts {
		if a == nil || !slices.Contains(binding.AccountIDs, a.ID) || !a.matchesSchedulingGroup(&binding.GroupID) ||
			len(a.GroupIDs) > 1 || len(a.AccountGroups) > 1 {
			continue
		}
		if ref := HubAccountRef(a); ref != "" {
			refs = append(refs, ref)
			if m.hubEligibleAccount(a, binding.GroupID, "") {
				eligible = append(eligible, a)
			}
		}
	}
	if len(refs) != len(binding.AccountIDs) {
		return nil, "", nil
	}
	return eligible, HubBindingDigest(refs), nil
}

// HubBindingDigest pins the full set of approved account identities.
func HubBindingDigest(refs []string) string {
	refs = slices.Clone(refs)
	slices.Sort(refs)
	sum := sha256.Sum256([]byte(strings.Join(refs, "\n")))
	return hex.EncodeToString(sum[:])
}

// Visible is called only after group authorization. Non-nil empty means this
// group is bound but has no valid offer. Callers must never fall back to a
// platform's default list, even on a failed read.
func (m *ModelHub) Visible(ctx context.Context, groupID int64) (*hub.Public, error) {
	return m.visibleHub(ctx, groupID, nil)
}

// VisibleForPlaza uses exactly the same authorization, freshness and offer
// checks as the gateway. Raw SKUs never leave the service.
func (m *ModelHub) VisibleForPlaza(ctx context.Context, groupID int64, rate float64) (*hub.Public, error) {
	return m.projectHub(ctx, groupID, nil, &rate)
}

func (m *ModelHub) visibleHub(ctx context.Context, groupID int64, grant *HubTask) (*hub.Public, error) {
	return m.projectHub(ctx, groupID, grant, nil)
}

func (m *ModelHub) projectHub(ctx context.Context, groupID int64, grant *HubTask, rate *float64) (*hub.Public, error) {
	if m == nil {
		return nil, nil
	}
	binding, bound := m.Binding(groupID)
	if !bound {
		return nil, nil
	}
	out := &hub.Public{Icon: binding.Icon, Models: []hub.Model{}}
	row, err := m.readCatalog(ctx, binding)
	if err != nil || row.Paused || !row.fresh() || len(row.Models) == 0 {
		return out, err
	}
	group, err := m.catalogGroup(ctx, groupID)
	if errors.Is(err, errHubCatalogMissing) {
		return out, nil
	}
	if err != nil || !group.IsActive() || group.Platform != PlatformOpenAI || group.SubscriptionType != SubscriptionTypeStandard || group.RequireOAuthOnly || group.RequestSpeedSelectionEnabled ||
		group.FallbackGroupID != nil || group.FallbackGroupIDOnInvalidRequest != nil {
		return out, err
	}
	accounts, digest, err := m.catalogAccounts(ctx, binding)
	if err != nil || digest != row.bindingDigest || len(accounts) == 0 {
		return out, err
	}
	policy, err := m.gateway.channelService.modelCatalogPolicy(ctx, groupID)
	if err != nil {
		return out, errHubCatalogUnavailable
	}
	// Dedicated groups may never inherit a channel mapping or price.
	if policy.lookup != nil {
		return out, nil
	}
	if grant != nil {
		grant.CatalogRevision, grant.CatalogDigest = row.Revision, row.bindingDigest
	}
	for _, model := range row.Models {
		if !model.Enabled || !model.Verified || !model.Available || model.ID == "" || !hub.ValidCeiling(model.MaxCost) ||
			!group.ModelAllowlist.Allows(model.ID) ||
			(model.Capability == hub.Image || model.Capability == hub.Video) && !group.AllowImageGeneration {
			continue
		}
		if !slices.ContainsFunc(accounts, func(a *Account) bool {
			return (!group.RequirePrivacySet || a.IsPrivacySet()) && HubAccountAllows(a, model.ID) &&
				!m.gateway.isOpenAIAccountRequestRuntimeBlocked(a, model.ID) && a.GetModelRateLimitRemainingTime(model.ID) == 0
		}) {
			continue
		}
		model.DisableAudio = model.DiscoveredParams != nil && model.DiscoveredParams.GenerateAudio && !model.Params.GenerateAudio
		model.AllowAdaptiveAspect = model.Capability == hub.Video && model.DiscoveredParams != nil &&
			slices.Contains(model.Params.Inputs, hub.Image) && len(model.Params.AspectRatios) > 0 &&
			slices.Equal(model.Params.AspectRatios, model.DiscoveredParams.AspectRatios)
		model.DiscoveredParams = nil
		if rate != nil {
			model.ReferencePrices = hub.ReferencePrices(model, *rate)
		}
		model.Pricing = hub.PublicPricing(model.Pricing)
		_, tokens := model.Pricing["video_tokens"]
		_, refs := model.Pricing["video_tokens_with_video_input"]
		model.AllowAdaptiveAspect = model.AllowAdaptiveAspect && tokens && refs
		out.Models = append(out.Models, model)
	}
	return out, nil
}

func (m *ModelHub) SaveHubCatalog(ctx context.Context, groupID, revision int64, paused bool, edits []hub.Model) (hub.Catalog, error) {
	binding, bound := m.Binding(groupID)
	if !bound {
		return hub.Catalog{}, errHubCatalogMissing
	}
	group, err := m.catalogGroup(ctx, groupID)
	if err != nil {
		return hub.Catalog{}, err
	}
	row, err := m.readCatalog(ctx, binding)
	if err != nil {
		return hub.Catalog{}, err
	}
	if revision <= 0 || row.Revision != revision {
		return hub.Catalog{}, errHubCatalogChanged
	}
	row.Models, err = hub.ReviewCatalog(row.Models, edits)
	if err != nil {
		return hub.Catalog{}, errHubCatalogInvalid
	}
	row.Name, row.Paused = group.Name, paused
	if err = m.writeCatalog(ctx, row); err != nil {
		return hub.Catalog{}, err
	}
	return row.admin(), nil
}
