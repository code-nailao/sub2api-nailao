package handler

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/requestmodel"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	coderws "github.com/coder/websocket"
	"github.com/gin-gonic/gin"
)

// The bridge may apply these policies before BeforeRequest and keeps the
// selected credential for the connection. Reconnect if they change instead
// of accepting an already rewritten frame under a different policy.
func smartWSConnectionPolicyMatches(old, current *service.Group) bool {
	return old.OpenAIServiceTierPolicy == current.OpenAIServiceTierPolicy &&
		old.ForceOpenAIFast == current.ForceOpenAIFast &&
		old.ForceOpenAIUltrafast == current.ForceOpenAIUltrafast &&
		old.AllowImageGeneration == current.AllowImageGeneration &&
		old.RequireOAuthOnly == current.RequireOAuthOnly &&
		old.RequirePrivacySet == current.RequirePrivacySet &&
		old.MaxReasoningEffort == current.MaxReasoningEffort &&
		old.MaxReasoningEffortOverLimit == current.MaxReasoningEffortOverLimit &&
		slices.Equal(old.ReasoningEffortMappings, current.ReasoningEffortMappings)
}

// Revalidate the pinned route without running selection, acquiring a lease,
// charging RPM again or changing the key used by an in-flight turn.
func (h *OpenAIGatewayHandler) smartWSTurnKey(ctx context.Context, c *gin.Context, conn *service.APIKey) (*service.APIKey, error) {
	key, err := middleware.RefreshSmartWebSocketKey(ctx, c, h.apiKeyService, conn)
	if err != nil {
		if errors.Is(err, service.ErrGroupNotAllowed) || errors.Is(err, service.ErrAPIKeyNotFound) || errors.Is(err, service.ErrRequestSpeedInvalid) {
			return nil, service.NewOpenAIWSClientCloseError(coderws.StatusPolicyViolation, "selected group is no longer available; reconnect", err)
		}
		return nil, service.NewOpenAIWSClientCloseError(coderws.StatusTryAgainLater, "unable to refresh selected group; reconnect", err)
	}
	if !smartWSConnectionPolicyMatches(conn.Group, key.Group) {
		return nil, service.NewOpenAIWSClientCloseError(coderws.StatusPolicyViolation, "group policy changed; reconnect", nil)
	}
	if h.cfg != nil && h.cfg.RunMode != config.RunModeSimple && key.User.Balance <= 0 {
		return nil, service.NewOpenAIWSClientCloseError(coderws.StatusPolicyViolation, "billing check failed", nil)
	}
	return key, nil
}

// BeforeRequest and BeforeTurn run in sequence on the frame reader. Keep
// only the checked identity and client model names through the slot wait.
// AfterTurn reads a separate, immutable billing snapshot.
type smartWSFrame struct {
	turn   int
	key    *service.APIKey
	models []string
}

func (h *OpenAIGatewayHandler) checkSmartWSFrame(ctx context.Context, c *gin.Context, conn *service.APIKey, turn int, model string, payload []byte) (smartWSFrame, error) {
	key, err := h.smartWSTurnKey(ctx, c, conn)
	if err != nil {
		return smartWSFrame{}, err
	}
	models := wsFrameModelCandidates(model, payload)
	if err := checkWSFrameAllowlist(c, key, models); err != nil {
		return smartWSFrame{}, err
	}
	if !service.GroupAllowsImageGeneration(key.Group) && service.IsExplicitImageGenerationIntent("/v1/responses", model, payload) {
		return smartWSFrame{}, service.NewOpenAIWSClientCloseError(coderws.StatusPolicyViolation, service.ImageGenerationPermissionMessage(), nil)
	}
	return smartWSFrame{turn: turn, key: key, models: models}, nil
}

func (h *OpenAIGatewayHandler) confirmSmartWSFrame(ctx context.Context, c *gin.Context, frame smartWSFrame, turn int) (*service.APIKey, error) {
	if frame.key == nil || frame.turn != turn {
		return nil, service.NewOpenAIWSClientCloseError(coderws.StatusPolicyViolation, "missing selected group for turn", nil)
	}
	// The initial attempt is already checked after acquiring both slots.
	if turn == 1 {
		return frame.key, nil
	}
	// A later turn can wait up to openAIWSUserSlotWait after the audit.
	// Ignore any earlier price and reject a changed concurrency contract.
	key, err := h.smartWSTurnKey(ctx, c, frame.key)
	if err != nil {
		return nil, err
	}
	if key.User.Concurrency != frame.key.User.Concurrency {
		return nil, service.NewOpenAIWSClientCloseError(coderws.StatusTryAgainLater, "user concurrency changed; reconnect", nil)
	}
	if err := checkWSFrameAllowlist(c, key, frame.models); err != nil {
		return nil, err
	}
	return key, nil
}

// Check both the effective session model and every model in the raw frame.
func wsFrameModelCandidates(model string, payload []byte) []string {
	return append([]string{model}, requestmodel.FromBodyCandidates("", "application/json", payload)...)
}

func checkWSFrameAllowlist(c *gin.Context, key *service.APIKey, candidates []string) error {
	if blocked := blockedModelAllowlistCandidate(key.Group, candidates); blocked != "" {
		service.MarkOpsClientBusinessLimited(c, service.OpsClientBusinessLimitedReasonLocalModelConfiguration)
		middleware.MarkIngressRejected(c, middleware.IngressRejectModelNotAllowed)
		return service.NewOpenAIWSClientCloseError(coderws.StatusPolicyViolation, fmt.Sprintf("Model %q is not available for this group", blocked), nil)
	}
	return nil
}
