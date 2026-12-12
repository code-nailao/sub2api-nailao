package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/Wei-Shaw/sub2api/internal/pkg/ctxkey"
)

// SupportsNonStreamingExtraKey describes an account's admission policy for
// non-streaming text generation. Only an explicit false disables admission.
const SupportsNonStreamingExtraKey = "supports_non_streaming"

var (
	ErrNonStreamingAccountUnsupported = errors.New("account does not support non-streaming requests")
	ErrNonStreamingGroupUnsupported   = errors.New("group does not support non-streaming requests")
)

type textGenerationStreamContextKey struct{}

type freshNonStreamingDiagnosisContextKey struct{}

// WithFreshNonStreamingDiagnosis confirms a configuration error against the
// current account rows, rather than a diagnosis cached before an admin edit.
func WithFreshNonStreamingDiagnosis(ctx context.Context) context.Context {
	return context.WithValue(ctx, freshNonStreamingDiagnosisContextKey{}, true)
}

func freshNonStreamingDiagnosis(ctx context.Context) bool {
	fresh, _ := ctx.Value(freshNonStreamingDiagnosisContextKey{}).(bool)
	return fresh
}

// WithTextGenerationStream records the client's response mode before any
// protocol conversion. Call only for text generation, never for media, token
// counting, metadata, or WebSocket handshakes.
func WithTextGenerationStream(ctx context.Context, stream bool) context.Context {
	return context.WithValue(ctx, textGenerationStreamContextKey{}, stream)
}

// withoutTextGenerationStream prevents a parent text request's response mode
// from restricting a separate search/fetch supplier operation.
func withoutTextGenerationStream(ctx context.Context) context.Context {
	return context.WithValue(ctx, textGenerationStreamContextKey{}, struct{}{})
}

func IsNonStreamingTextGeneration(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	stream, present := ctx.Value(textGenerationStreamContextKey{}).(bool)
	return present && !stream
}

// CheckTextGenerationStreamGroup applies to explicitly marked text generation
// only. It is independent of account capabilities and runtime availability.
func CheckTextGenerationStreamGroup(ctx context.Context, group *Group) error {
	if IsNonStreamingTextGeneration(ctx) && group != nil && group.DisableNonStreaming {
		return ErrNonStreamingGroupUnsupported
	}
	return nil
}

// checkTextGenerationAuthGroup must precede fallback resolution, which replaces
// the current group in the routing context.
func checkTextGenerationAuthGroup(ctx context.Context) error {
	if !IsNonStreamingTextGeneration(ctx) {
		return nil
	}
	group, _ := ctx.Value(ctxkey.Group).(*Group)
	return CheckTextGenerationStreamGroup(ctx, group)
}

type textGenerationGroupLookup func(context.Context, int64) (*Group, error)

// checkTextGenerationGroupID uses the authenticated snapshot on selection and
// an authoritative lookup immediately before sending, after any queue wait.
func checkTextGenerationGroupID(ctx context.Context, groupID *int64, lookup textGenerationGroupLookup, fresh bool) error {
	if !IsNonStreamingTextGeneration(ctx) || groupID == nil || *groupID <= 0 {
		return nil
	}
	if group, _ := ctx.Value(ctxkey.Group).(*Group); group != nil && group.ID == *groupID && (!fresh || lookup == nil) {
		return CheckTextGenerationStreamGroup(ctx, group)
	}
	if lookup == nil {
		return nil
	}
	group, err := lookup(ctx, *groupID)
	if err != nil {
		return fmt.Errorf("non-streaming group capability lookup: %w", err)
	}
	if group == nil || group.ID != *groupID {
		return fmt.Errorf("non-streaming group capability lookup: %w", ErrGroupNotFound)
	}
	return CheckTextGenerationStreamGroup(ctx, group)
}

func (s *GatewayService) textGenerationGroupLookup() textGenerationGroupLookup {
	if s.groupRepo == nil {
		return nil
	}
	return s.groupRepo.GetByIDLite
}

func (s *OpenAIGatewayService) textGenerationGroupLookup() textGenerationGroupLookup {
	if s.schedulerSnapshot == nil || s.schedulerSnapshot.groupRepo == nil {
		return nil
	}
	return s.schedulerSnapshot.GetGroupByIDLite
}

// recheckTextGenerationGroups confirms both sides of a cross-group selection,
// without querying the same group twice for ordinary requests.
func recheckTextGenerationGroups(ctx context.Context, authenticated, effective *int64, lookup textGenerationGroupLookup) error {
	if err := checkTextGenerationGroupID(ctx, authenticated, lookup, true); err != nil {
		return err
	}
	if derefGroupID(authenticated) == derefGroupID(effective) {
		return nil
	}
	return checkTextGenerationGroupID(ctx, effective, lookup, true)
}

func (s *OpenAIGatewayService) checkTextGenerationSelectionGroup(ctx context.Context, groupID *int64) error {
	if err := checkTextGenerationAuthGroup(ctx); err != nil {
		return err
	}
	return checkTextGenerationGroupID(ctx, groupID, s.textGenerationGroupLookup(), false)
}

func (a *Account) SupportsNonStreaming() bool {
	if a == nil {
		return false
	}
	supported, present := a.Extra[SupportsNonStreamingExtraKey].(bool)
	return !present || supported
}

// AccountSupportsTextGenerationStream leaves all unmarked calls unchanged.
// The scheduler's existing priority and load rules run over the eligible pool.
func AccountSupportsTextGenerationStream(ctx context.Context, account *Account) bool {
	return !IsNonStreamingTextGeneration(ctx) || account.SupportsNonStreaming()
}

// recheckTextGenerationStreamAccount closes the queue-wait window using the
// authoritative account row. It checks only this capability and preserves the
// account snapshot already admitted by the other scheduling gates.
func recheckTextGenerationStreamAccount(ctx context.Context, selected *Account, repo AccountRepository) (*Account, error) {
	if !IsNonStreamingTextGeneration(ctx) {
		return selected, nil
	}
	if selected == nil {
		return nil, ErrNoAvailableAccounts
	}
	latest := selected
	if repo != nil {
		var err error
		latest, err = repo.GetByID(ctx, selected.ID)
		if err != nil {
			if errors.Is(err, ErrAccountNotFound) {
				return selected, ErrNoAvailableAccounts
			}
			return selected, fmt.Errorf("non-streaming capability lookup: %w", err)
		}
	}
	if latest == nil || latest.ID != selected.ID || latest.Platform != selected.Platform || latest.Type != selected.Type {
		return selected, ErrNoAvailableAccounts
	}
	if !latest.SupportsNonStreaming() {
		return selected, ErrNonStreamingAccountUnsupported
	}
	return selected, nil
}

type currentNonStreamingAdmissionChecker interface {
	CheckCurrentNonStreamingAdmission(context.Context, GroupRepository, *Account, int64, int64) (bool, error)
}

func recheckTextGenerationAdmission(ctx context.Context, selected *Account, authenticatedGroupID, effectiveGroupID *int64, groups GroupRepository, accounts AccountRepository) (*Account, error) {
	if !IsNonStreamingTextGeneration(ctx) {
		return selected, nil
	}
	if checker, ok := accounts.(currentNonStreamingAdmissionChecker); ok {
		checked, err := checker.CheckCurrentNonStreamingAdmission(ctx, groups, selected, derefGroupID(authenticatedGroupID), derefGroupID(effectiveGroupID))
		if checked {
			return selected, err
		}
	}
	var lookup textGenerationGroupLookup
	if groups != nil {
		lookup = groups.GetByIDLite
	}
	if err := recheckTextGenerationGroups(ctx, authenticatedGroupID, effectiveGroupID, lookup); err != nil {
		return selected, err
	}
	return recheckTextGenerationStreamAccount(ctx, selected, accounts)
}

func (s *GatewayService) RecheckTextGenerationStreamAccount(ctx context.Context, selected *Account, authenticatedGroupID, effectiveGroupID *int64) (*Account, error) {
	return recheckTextGenerationAdmission(ctx, selected, authenticatedGroupID, effectiveGroupID, s.groupRepo, s.accountRepo)
}

func (s *OpenAIGatewayService) RecheckTextGenerationStreamAccount(ctx context.Context, selected *Account, authenticatedGroupID, effectiveGroupID *int64) (*Account, error) {
	var groups GroupRepository
	if s.schedulerSnapshot != nil {
		groups = s.schedulerSnapshot.groupRepo
	}
	return recheckTextGenerationAdmission(ctx, selected, authenticatedGroupID, effectiveGroupID, groups, s.accountRepo)
}
