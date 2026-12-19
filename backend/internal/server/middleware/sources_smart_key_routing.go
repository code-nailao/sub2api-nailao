package middleware

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// The picker is installed on inference routes only. Identity, user status and
// address checks run before it; subscription, rate and balance gates run after
// it against a request-local key. No handler is re-entered for a fallback.
type SmartKeyPicker func(*gin.Context, *service.APIKey, []byte) (*service.APIKey, func(), error)

const smartKeyPickerContext = "sources.smart_key_picker"
const smartWSKeyContext = "sources.smart_ws_key"

func WithSmartKeyRouting(auth gin.HandlerFunc, picker SmartKeyPicker) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Set(smartKeyPickerContext, picker)
		auth(c)
	}
}

type smartWSKey struct {
	key     *service.APIKey
	service *service.APIKeyService
	picker  SmartKeyPicker
}

// Check key-level limits before any catalog lookups. A primary changed to a
// subscription after creation can never turn a spent balance key into a pass.
func smartKeyAdmission(c *gin.Context, keys *service.APIKeyService, key *service.APIKey, cfg *config.Config, google bool) (*service.APIKey, func()) {
	if cfg.RunMode != config.RunModeSimple {
		status, code, message := 0, "", ""
		switch {
		case key.Status == service.StatusAPIKeyExpired || key.IsExpired():
			status, code, message = http.StatusForbidden, "API_KEY_EXPIRED", "API key 已过期"
		case key.Status == service.StatusAPIKeyQuotaExhausted || key.IsQuotaExhausted():
			if !google {
				abortWithAPIKeyQuotaError(c)
				return nil, nil
			}
			status, code, message = http.StatusTooManyRequests, "API_KEY_QUOTA_EXHAUSTED", "API key 额度已用完"
		case apiKeyBalanceBelowAuthThreshold(key.User.Balance, cfg):
			status, code, message = http.StatusForbidden, "INSUFFICIENT_BALANCE", "Insufficient account balance"
		}
		if status != 0 {
			if google {
				abortWithGoogleError(c, status, message)
			} else {
				AbortWithError(c, status, code, message)
			}
			return nil, nil
		}
	}
	selected, finish := pickSmartKey(c, keys, key)
	if selected != nil && (selected.Group == nil || selected.Group.SubscriptionType != service.SubscriptionTypeStandard) {
		writeSmartRouteError(c, http.StatusForbidden, "Smart routing requires an active balance group")
		c.Abort()
		return nil, nil
	}
	return selected, finish
}

func pickSmartKey(c *gin.Context, keys *service.APIKeyService, key *service.APIKey) (*service.APIKey, func()) {
	value, ok := c.Get(smartKeyPickerContext)
	if !ok {
		return key, nil
	}
	picker, ok := value.(SmartKeyPicker)
	if !ok || picker == nil {
		return key, nil
	}
	routed, finish, err := picker(c, key, nil)
	if c.IsAborted() {
		return nil, nil
	}
	if err != nil || routed == nil {
		status, message := http.StatusServiceUnavailable, "No available route for this API key"
		switch {
		case errors.Is(err, service.ErrGroupNotAllowed):
			status, message = http.StatusForbidden, "No authorized route for this API key"
			service.MarkOpsClientBusinessLimited(c, service.OpsClientBusinessLimitedReasonAPIKeyGroupUnavailable)
			MarkIngressRejected(c, IngressRejectGroupNotAllowed)
		case errors.Is(err, service.ErrSmartRouteModel):
			rejectUnavailableGroupModel(c, "Model or endpoint is not available on this API key")
			return nil, nil
		case errors.Is(err, service.ErrSmartRouteState):
			status, message = http.StatusConflict, "The original group is unavailable. Start a new conversation without stored references."
			service.MarkOpsRequestScopedError(c, "route_state_unavailable")
		}
		writeSmartRouteError(c, status, message)
		c.Abort()
		return nil, nil
	}
	if isResponsesWebSocketRoute(c) {
		c.Set(smartWSKeyContext, smartWSKey{key, keys, picker})
	}
	SetOpsFallbackAPIKey(c, routed)
	return routed, finish
}

// Model rejection uses the original allow-list writer. Other failures need
// their own code instead of returning model_not_found for outages or conflicts.
func writeSmartRouteError(c *gin.Context, status int, message string) {
	switch {
	case strings.HasPrefix(c.Request.URL.Path, "/v1beta/"):
		GoogleErrorWriter(c, status, message)
	case strings.Contains(c.Request.URL.Path, "/messages"):
		AnthropicErrorWriter(c, status, message)
	default:
		typ, code := "server_error", "route_unavailable"
		if status == http.StatusForbidden {
			typ, code = "permission_error", "route_not_allowed"
		}
		if status == http.StatusConflict {
			typ, code = "invalid_request_error", "route_state_unavailable"
		}
		c.JSON(status, gin.H{"error": gin.H{"message": message, "type": typ, "code": code}})
	}
}

func keyRequestSpeedContext(ctx context.Context, keys *service.APIKeyService, key *service.APIKey) (context.Context, error) {
	speed, err := service.ResolveAPIKeyRequestSpeed(key)
	if err != nil || speed == "" {
		return ctx, err
	}
	keyID, groupID := key.ID, key.Group.ID
	ctx = service.WithRequestSpeed(ctx, groupID, speed)
	return service.WithRequestSpeedValidator(ctx, func(checkCtx context.Context) error {
		latest, err := keys.GetByID(checkCtx, keyID)
		if err != nil || latest == nil || !latest.IsActive() || latest.GroupID == nil || latest.UserID != key.UserID {
			return service.ErrRequestSpeedInvalid
		}
		if key.SmartRoutePrimaryID != 0 {
			if !latest.IsSmartRouting() || *latest.GroupID != key.SmartRoutePrimaryID {
				return service.ErrRequestSpeedInvalid
			}
			groups, err := keys.SmartRouteGroups(checkCtx, latest)
			if err != nil {
				return service.ErrRequestSpeedInvalid
			}
			var matched *service.Group
			for _, g := range groups {
				if g.ID == groupID {
					matched = g
					break
				}
			}
			latest, err = latest.ForSmartRoute(matched)
			if err != nil {
				return service.ErrRequestSpeedInvalid
			}
		}
		if latest.Group == nil || !latest.Group.IsActive() || *latest.GroupID != groupID {
			return service.ErrRequestSpeedInvalid
		}
		current, err := service.ResolveAPIKeyRequestSpeed(latest)
		if err != nil || current != speed {
			return service.ErrRequestSpeedInvalid
		}
		return nil
	}), nil
}
