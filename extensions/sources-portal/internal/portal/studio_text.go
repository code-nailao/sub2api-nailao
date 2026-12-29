package portal

import (
	"context"
	"net/http"
	"regexp"
	"time"
)

const mainCanvasModelsPath = "/api/v1/model-plaza"

// The group picker is authoritative for access. The signed-in model plaza
// only describes models attached to those groups. Never infer a capability
// from the group name, its marketing copy, or the user's other keys.
type canvasPlazaGroup struct {
	ID       int64  `json:"id"`
	Platform string `json:"platform"`
	Models   []struct {
		Name     string `json:"name"`
		Platform string `json:"platform"`
		Pricing  struct {
			BillingMode string `json:"billing_mode"`
		} `json:"pricing"`
	} `json:"models"`
}

// Main accepts the Responses schema on the compatible text gateway and
// the messages bridge. A composite entry must identify a concrete target.
func canvasResponsesPlatform(platform string) bool {
	switch platform {
	case "openai", "anthropic", "gemini", "antigravity", "grok", "deepseek", "kimi", "minimax", "zhipu", "opencode_go", "command_code", "cline", "ollama_cloud":
		return true
	}
	return false
}

// Token billing alone also covers non-chat models (including image tokens).
var canvasNonTextModel = regexp.MustCompile(`(?i)(image|imagine|imagen|dall[._-]?e|flux|banana|seedream|video|sora|veo[0-9]*|seedance|audio|voice|speech|transcri|whisper|realtime|embedding|moderation|rerank|(^|[./_:@+-])(tts|stt|asr|music|live|search)([./_:@+-]|$))`)

func (g canvasPlazaGroup) textModels() []string {
	var models []string
	seen := make(map[string]bool)
	for _, model := range g.Models {
		if model.Pricing.BillingMode != "token" || !canvasResponsesPlatform(model.Platform) ||
			(g.Platform != "composite" && model.Platform != g.Platform) ||
			!studioModelID.MatchString(model.Name) || canvasNonTextModel.MatchString(model.Name) || seen[model.Name] {
			continue
		}
		seen[model.Name] = true
		models = append(models, model.Name)
		// Match the maximum number of models in one Canvas capability.
		if len(models) == 256 {
			break
		}
	}
	return models
}

func (s *Server) canvasTextCatalog(r *http.Request, available []StudioGroup, optional bool) (studioCatalog, error) {
	out := studioCatalog{Groups: []StudioGroup{}, ByID: map[int64]StudioCapability{}}
	candidates := make(map[int64]string)
	for _, g := range available {
		if g.Status == "active" && g.ID > 0 && g.ID < studioReservedGroupID && !g.ClaudeCodeOnly &&
			(g.Platform == "composite" || canvasResponsesPlatform(g.Platform)) && !s.Studio.mediaEngineGroup(g.ID) {
			candidates[g.ID] = g.Platform
		}
	}
	if len(candidates) == 0 {
		return out, nil
	}
	if optional {
		// Keep image and video entry usable when the optional catalog is slow.
		// Explicit text authorization uses the ordinary Main timeout.
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		r = r.WithContext(ctx)
	}
	var plaza struct {
		Groups []canvasPlazaGroup `json:"groups"`
	}
	if err := s.mainAPI(r, http.MethodGet, mainCanvasModelsPath, nil, "", &plaza); err != nil {
		return out, err
	}
	if plaza.Groups == nil {
		return out, ErrResponse
	}
	for _, group := range plaza.Groups {
		if platform, ok := candidates[group.ID]; !ok || platform != group.Platform {
			continue
		}
		if models := group.textModels(); len(models) > 0 {
			out.ByID[group.ID] = StudioCapability{GroupID: group.ID, Models: models, Protocol: "openai_text", Engine: "sub2api"}
		}
	}
	// Use the same names, descriptions and order as Main's key picker.
	for _, group := range available {
		if capability, ok := out.ByID[group.ID]; ok {
			capability.DisplayName = group.Name
			out.ByID[group.ID] = capability
			out.Groups = append(out.Groups, group)
		}
	}
	return out, nil
}
