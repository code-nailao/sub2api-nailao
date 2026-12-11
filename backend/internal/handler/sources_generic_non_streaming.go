package handler

import (
	"context"
	"errors"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// genericStreamVetoes keeps pre-send exclusions separate from upstream
// failures: a capability change must not spend or reset the failover budget.
type genericStreamVetoes map[int64]struct{}

func (v genericStreamVetoes) withExcluded(excluded map[int64]struct{}) map[int64]struct{} {
	if len(v) == 0 {
		return excluded
	}
	return mergeAccountIDSets(v, excluded)
}

// recheck releases both resources reserved by selection if the account no
// longer qualifies. A lookup failure is temporary and must never be treated as
// positive evidence that the account lacks this capability.
func (v *genericStreamVetoes) recheck(ctx context.Context, gw *service.GatewayService, account *service.Account, authenticatedGroupID, effectiveGroupID *int64, sessionKey string, release func()) (reselect bool, err error) {
	_, err = gw.RecheckTextGenerationStreamAccount(ctx, account, authenticatedGroupID, effectiveGroupID)
	if err == nil {
		return false, nil
	}
	if release != nil {
		release()
	}
	gw.ReleaseAccountSession(context.WithoutCancel(ctx), account, sessionKey)
	if errors.Is(err, service.ErrNonStreamingAccountUnsupported) || errors.Is(err, service.ErrNoAvailableAccounts) {
		if *v == nil {
			*v = make(genericStreamVetoes)
		}
		if account != nil {
			(*v)[account.ID] = struct{}{}
		}
		return true, err
	}
	return false, err
}

func respondGenericNonStreamingSelectionError(c *gin.Context, ctx context.Context, gw *service.GatewayService, apiKey *service.APIKey, model, platform string, err error) bool {
	return respondGenericNonStreamingSelectionErrorOrPrior(c, ctx, gw, apiKey, model, platform, err, nil)
}

func respondGenericNonStreamingSelectionErrorOrPrior(c *gin.Context, ctx context.Context, gw *service.GatewayService, apiKey *service.APIKey, model, platform string, err error, writePrior func()) bool {
	if c == nil || c.Request == nil || c.Writer.Written() || apiKey == nil || !service.IsNonStreamingTextGeneration(ctx) || !errors.Is(err, service.ErrNoAvailableAccounts) {
		return false
	}
	ctx, group, model, platform := gw.ResolveNonStreamingDiagnosisScope(ctx, apiKey.GroupID, model, platform)
	if platform == "" {
		return false
	}
	if group != nil && group.ID != derefGroupID(apiKey.GroupID) {
		apiKey = cloneAPIKeyWithGroup(apiKey, group)
	}
	// A fallback already has an upstream error to preserve. A cached result
	// saying the pool supports non-streaming can predate an account veto.
	if !nonStreamingSelectionUnsupported(ctx, gw, apiKey, model, platform, err, writePrior != nil) {
		return false
	}
	if writePrior != nil {
		writePrior()
	} else {
		writeNonStreamingUnsupported(c, nonStreamingUnsupportedMessage)
	}
	return true
}

func selectionGroupID(selection *service.AccountSelectionResult, defaultID *int64) *int64 {
	if selection != nil && selection.EffectiveGroup != nil {
		return &selection.EffectiveGroup.ID
	}
	return defaultID
}
