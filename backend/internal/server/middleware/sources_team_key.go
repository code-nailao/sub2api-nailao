package middleware

import (
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// New endpoints must opt in only after implementing the same reservation,
// transport and transactional settlement contract. In particular, /usage
// describes an entire user account and cannot safely expose the wallet.
func teamRouteSupported(method, path string) bool {
	if method == http.MethodGet {
		return path == "/v1/models" || path == "/models"
	}
	if method != http.MethodPost {
		return false
	}
	switch path {
	case "/v1/messages", "/v1/chat/completions", "/v1/responses", "/responses", "/v1/embeddings":
		return true
	}
	if model, ok := strings.CutPrefix(path, "/v1beta/models/"); ok {
		name, action, found := strings.Cut(model, ":")
		return found && name != "" && !strings.Contains(name, "/") && (action == "generateContent" || action == "streamGenerateContent")
	}
	return false
}

func admitTeamRoute(c *gin.Context, k *service.APIKey, cfg *config.Config, google bool) bool {
	if !k.IsTeamKey() {
		return true
	}
	idem := strings.TrimSpace(c.GetHeader("Idempotency-Key"))
	if cfg == nil || cfg.RunMode == config.RunModeSimple || !teamRouteSupported(c.Request.Method, c.Request.URL.Path) ||
		len(idem) > 256 || len(c.Request.Header.Values("Idempotency-Key")) > 1 || c.GetHeader("Upgrade") != "" {
		const message = "This endpoint or mode is not available for team keys"
		if google {
			abortWithGoogleError(c, http.StatusForbidden, message)
		} else {
			AbortWithError(c, http.StatusForbidden, "TEAM_ENDPOINT_UNAVAILABLE", message)
		}
		return false
	}
	if c.Request.Method == http.MethodPost {
		c.Request = c.Request.WithContext(k.WithTeamRequest(c.Request.Context(), idem))
	}
	return true
}

func personalSpendRequest(c *gin.Context, key *service.APIKey) bool {
	if key.IsTeamKey() || (key.Group != nil && key.Group.IsSubscriptionType()) {
		return false
	}
	switch c.Request.Method {
	case http.MethodGet:
		return strings.EqualFold(c.GetHeader("Upgrade"), "websocket")
	case http.MethodPost:
		path := c.Request.URL.Path
		return !strings.HasSuffix(path, "/messages/count_tokens") && !strings.HasSuffix(path, ":countTokens")
	}
	return false
}

func teamRequestBodySupported(body []byte) bool {
	if !gjson.ValidBytes(body) {
		return false
	}
	root := gjson.ParseBytes(body)
	if !root.IsObject() {
		return false
	}
	valid := true
	root.ForEach(func(key, v gjson.Result) bool {
		switch strings.ToLower(key.Str) {
		case "background", "deferred", "async":
			valid = v.Type == gjson.False || v.Type == gjson.Null
		case "tools", "functions", "modalities", "audio", "cachedcontent", "cached_content", "previous_response_id", "conversation", "video_read":
			valid = v.Type == gjson.Null || (v.IsArray() && len(v.Array()) == 0)
		case "generationconfig", "generation_config":
			valid = !v.Get("responseModalities").Exists() && !v.Get("response_modalities").Exists()
		}
		return valid
	})
	return valid
}
