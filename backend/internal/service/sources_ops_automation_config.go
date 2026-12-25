package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
	"github.com/Wei-Shaw/sub2api/internal/pkg/dbcleanup"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/lib/pq"
)

const (
	automationSubsystem      = "automation"
	automationScopeLimit     = 50
	automationMaxConcurrency = 100
)

var (
	errAutomationInvalid     = infraerrors.BadRequest("AUTOMATION_INVALID", "Invalid automation settings or scope.")
	errAutomationStale       = infraerrors.Conflict("AUTOMATION_STALE", "Automation state has changed. Refresh and try again.")
	errAutomationDisabled    = infraerrors.Conflict("AUTOMATION_DISABLED", "This automation policy is disabled.")
	errAutomationUnavailable = infraerrors.ServiceUnavailable("AUTOMATION_UNAVAILABLE", "Account automation is unavailable.")
	errAutomationNotFound    = infraerrors.NotFound("AUTOMATION_NOT_FOUND", "Automation plan not found.")
	errAutomationHold        = infraerrors.Conflict("AUTOMATION_HOLD", "An automation plan already exists for this account.")
)

type AutomationTemplate struct {
	Enabled     bool   `json:"enabled"`
	AuthType    string `json:"auth_type"`
	Concurrency int    `json:"concurrency"`
	Priority    int    `json:"priority"`
	LoadFactor  int    `json:"load_factor"`
}

type AutomationPromotionPolicy struct {
	Enabled         bool    `json:"enabled"`
	GroupIDs        []int64 `json:"group_ids"`
	Successes       int     `json:"successes"`
	Step            int     `json:"step"`
	Maximum         int     `json:"maximum"`
	CooldownMinutes int     `json:"cooldown_minutes"`
}

type AutomationRankingPolicy struct {
	Enabled             bool    `json:"enabled"`
	FallbackEnabled     bool    `json:"fallback_enabled"`
	GroupIDs            []int64 `json:"group_ids"`
	WindowMinutes       int     `json:"window_minutes"`
	MinimumSamples      int     `json:"minimum_samples"`
	EffectWeight        int     `json:"effect_weight"`
	RateWeight          int     `json:"rate_weight"`
	MinimumQuotaPercent int     `json:"minimum_quota_percent"`
	MaximumLoadPercent  int     `json:"maximum_load_percent"`
}

type AutomationAdmissionPolicy struct {
	Enabled           bool    `json:"enabled"`
	Model             string  `json:"model"`
	BankIDs           []int64 `json:"bank_ids"`
	GroupIDs          []int64 `json:"group_ids"`
	MaximumAgeMinutes int     `json:"maximum_age_minutes"`
}

type AutomationConfig struct {
	Revision     int64                     `json:"revision"`
	ChangedAt    time.Time                 `json:"changed_at"`
	TimerEnabled bool                      `json:"timer_enabled"`
	Templates    []AutomationTemplate      `json:"templates"`
	Promotion    AutomationPromotionPolicy `json:"promotion"`
	Ranking      AutomationRankingPolicy   `json:"ranking"`
	Admission    AutomationAdmissionPolicy `json:"admission"`
}

func defaultAutomationConfig() AutomationConfig {
	return AutomationConfig{
		Templates: []AutomationTemplate{},
		Promotion: AutomationPromotionPolicy{GroupIDs: []int64{}, Successes: 20, Step: 1, Maximum: 10, CooldownMinutes: 5},
		Ranking: AutomationRankingPolicy{GroupIDs: []int64{}, WindowMinutes: 60, MinimumSamples: 10,
			EffectWeight: 75, RateWeight: 25, MinimumQuotaPercent: 10, MaximumLoadPercent: 90},
		Admission: AutomationAdmissionPolicy{BankIDs: []int64{}, GroupIDs: []int64{}, MaximumAgeMinutes: 60},
	}
}

func automationAuthType(value string) bool {
	switch value {
	case AccountTypeOAuth, AccountTypeSetupToken, AccountTypeAPIKey, AccountTypeUpstream, AccountTypeBedrock, AccountTypeServiceAccount:
		return true
	default:
		return false
	}
}

func automationIDs(ids []int64, minCount, maxCount int) bool {
	if len(ids) < minCount || len(ids) > maxCount {
		return false
	}
	seen := make(map[int64]struct{}, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok || id <= 0 {
			return false
		}
		seen[id] = struct{}{}
	}
	return true
}

func validateAutomationConfig(config AutomationConfig) error {
	if config.Revision < 0 || len(config.Templates) > 6 {
		return errAutomationInvalid
	}
	seen := make(map[string]struct{}, len(config.Templates))
	for _, template := range config.Templates {
		if _, exists := seen[template.AuthType]; exists || !automationAuthType(template.AuthType) ||
			template.Concurrency < 1 || template.Concurrency > automationMaxConcurrency ||
			template.Priority < 1 || template.Priority > 10000 || template.LoadFactor < 1 || template.LoadFactor > 10000 {
			return errAutomationInvalid
		}
		seen[template.AuthType] = struct{}{}
	}
	p, r, a := config.Promotion, config.Ranking, config.Admission
	if !automationIDs(p.GroupIDs, 0, automationScopeLimit) || (p.Enabled && len(p.GroupIDs) == 0) ||
		p.Successes < 1 || p.Successes > 500 || p.Step < 1 || p.Step > 10 || p.Maximum < 2 ||
		p.Maximum > automationMaxConcurrency || p.Step >= p.Maximum || p.CooldownMinutes < 1 || p.CooldownMinutes > 1440 {
		return errAutomationInvalid
	}
	if !automationIDs(r.GroupIDs, 0, automationScopeLimit) || ((r.Enabled || r.FallbackEnabled) && len(r.GroupIDs) == 0) ||
		r.WindowMinutes < 5 || r.WindowMinutes > 180 || r.MinimumSamples < 1 || r.MinimumSamples > 500 ||
		r.EffectWeight < 0 || r.EffectWeight > 100 || r.RateWeight < 0 || r.RateWeight > 100 ||
		(r.Enabled && r.EffectWeight+r.RateWeight == 0) || r.MinimumQuotaPercent < 1 || r.MinimumQuotaPercent > 100 ||
		r.MaximumLoadPercent < 1 || r.MaximumLoadPercent > 100 {
		return errAutomationInvalid
	}
	if !automationIDs(a.BankIDs, 0, probeBankLimit) || !automationIDs(a.GroupIDs, 0, automationScopeLimit) ||
		a.MaximumAgeMinutes < 5 || a.MaximumAgeMinutes > 1440 || len(a.Model) > 160 ||
		(a.Model != "" && !probeTextModel(a.Model)) || (a.Enabled && (a.Model == "" || len(a.BankIDs) == 0 || len(a.GroupIDs) == 0)) {
		return errAutomationInvalid
	}
	return nil
}

func readAutomationConfig(ctx context.Context, db probeReader, lock bool) (AutomationConfig, error) {
	query := `SELECT revision, changed_at, config FROM sources_ops_automation_policy WHERE singleton`
	if lock {
		query += ` FOR SHARE`
	}
	config := defaultAutomationConfig()
	var revision int64
	var changedAt time.Time
	var raw []byte
	if err := db.QueryRowContext(ctx, query).Scan(&revision, &changedAt, &raw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return config, nil
		}
		return AutomationConfig{}, err
	}
	if err := json.Unmarshal(raw, &config); err != nil {
		return AutomationConfig{}, fmt.Errorf("decode automation policy: %w", err)
	}
	config.Revision, config.ChangedAt = revision, changedAt
	return config, nil
}

func (s *AccountOperationsService) AutomationConfig(ctx context.Context) (AutomationConfig, error) {
	return readAutomationConfig(ctx, s.db, false)
}

func (s *AccountOperationsService) SaveAutomationConfig(ctx context.Context, actorID int64, config AutomationConfig) (_ AutomationConfig, retErr error) {
	config.Admission.Model = strings.TrimSpace(config.Admission.Model)
	if actorID <= 0 || validateAutomationConfig(config) != nil {
		return AutomationConfig{}, errAutomationInvalid
	}
	config.Templates = append([]AutomationTemplate{}, config.Templates...)
	config.Promotion.GroupIDs = append([]int64{}, config.Promotion.GroupIDs...)
	config.Ranking.GroupIDs = append([]int64{}, config.Ranking.GroupIDs...)
	config.Admission.GroupIDs = append([]int64{}, config.Admission.GroupIDs...)
	config.Admission.BankIDs = append([]int64{}, config.Admission.BankIDs...)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return AutomationConfig{}, err
	}
	defer dbcleanup.Rollback(tx, &retErr)
	groupIDs := normalizeInt64IDs(slices.Concat(config.Promotion.GroupIDs, config.Ranking.GroupIDs, config.Admission.GroupIDs))
	if len(groupIDs) != 0 {
		var count int
		err = tx.QueryRowContext(ctx, `SELECT count(*) FROM groups WHERE id=ANY($1) AND deleted_at IS NULL
			AND status=$2 AND platform=$3`, pq.Array(groupIDs), StatusActive, PlatformOpenAI).Scan(&count)
		if err != nil {
			return AutomationConfig{}, err
		}
		if count != len(groupIDs) {
			return AutomationConfig{}, errAutomationInvalid
		}
	}
	if len(config.Admission.BankIDs) != 0 {
		if _, err = probeBankVersions(ctx, tx, config.Admission.BankIDs); err != nil {
			return AutomationConfig{}, err
		}
	}
	expected := config.Revision
	config.Revision = 0
	config.ChangedAt = time.Time{}
	raw, err := json.Marshal(config)
	if err != nil {
		return AutomationConfig{}, err
	}
	if expected == 0 {
		err = tx.QueryRowContext(ctx, `INSERT INTO sources_ops_automation_policy (revision,changed_at,config)
			VALUES (1,clock_timestamp(),$1::jsonb) ON CONFLICT DO NOTHING RETURNING revision,changed_at`,
			string(raw)).Scan(&config.Revision, &config.ChangedAt)
	} else {
		err = tx.QueryRowContext(ctx, `UPDATE sources_ops_automation_policy SET revision=revision+1,changed_at=clock_timestamp(),config=$2::jsonb
			WHERE singleton AND revision=$1 RETURNING revision,changed_at`, expected, string(raw)).Scan(&config.Revision, &config.ChangedAt)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return AutomationConfig{}, errAutomationStale
	}
	if err != nil {
		return AutomationConfig{}, err
	}
	if err = writeAutomationAudit(ctx, tx, AutomationAudit{ActorID: &actorID, PolicyRevision: config.Revision, Action: "policy_saved"}); err != nil {
		return AutomationConfig{}, err
	}
	return config, tx.Commit()
}

// ApplyAutomationTemplate is called by ordinary admin account creation before
// concurrency normalization. Restricted/operator imports retain their own input.
func (s *AccountOperationsService) ApplyAutomationTemplate(ctx context.Context, input *CreateAccountInput) error {
	if s == nil || input == nil || adminaccess.RestrictedFromContext(ctx) != nil {
		return nil
	}
	config, err := s.AutomationConfig(ctx)
	if err != nil {
		return err
	}
	for _, template := range config.Templates {
		if template.Enabled && input.Type == template.AuthType {
			input.Concurrency = template.Concurrency
			input.Priority = template.Priority
			input.LoadFactor = new(template.LoadFactor)
			break
		}
	}
	return nil
}
