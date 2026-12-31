package portal

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"time"
)

const mainCanvasModelsPath = "/api/v1/model-plaza"

// A pre-existing registry with no visibility rule shows every eligible group.
// An explicit empty include list, however, shows none. Never turn a malformed
// or partial rule into either of these choices.
type canvasTextVisibility struct {
	Mode     string  `json:"mode"`
	GroupIDs []int64 `json:"group_ids"`
}

func (v *canvasTextVisibility) UnmarshalJSON(data []byte) error {
	type rule canvasTextVisibility
	var next rule
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&next) != nil || next.GroupIDs == nil || !validStudioIDs(next.GroupIDs) {
		return ErrStudioRegistry
	}
	switch next.Mode {
	case "all":
		if len(next.GroupIDs) != 0 {
			return ErrStudioRegistry
		}
	case "include", "exclude":
	default:
		return ErrStudioRegistry
	}
	*v = canvasTextVisibility(next)
	return nil
}

// Narrow the signed-in user's available groups before looking up text models.
// This also restricts authorizations and restores, without changing image or
// video access to a shared group or filtering the administrator's editor.
func (v canvasTextVisibility) filter(available []StudioGroup) []StudioGroup {
	if v.Mode == "" || v.Mode == "all" {
		return available
	}
	selected := make(map[int64]bool, len(v.GroupIDs))
	for _, id := range v.GroupIDs {
		selected[id] = true
	}
	var groups []StudioGroup
	for _, g := range available {
		if v.Mode == "include" && selected[g.ID] || v.Mode == "exclude" && !selected[g.ID] {
			groups = append(groups, g)
		}
	}
	return groups
}

// The group picker is authoritative for access. The signed-in model plaza
// only describes models attached to those groups. Never infer a capability
// from the group name, its marketing copy, or the user's other keys.
type canvasPlazaGroup struct {
	ModelHub *struct{} `json:"model_hub,omitempty"`
	ID       int64     `json:"id"`
	Platform string    `json:"platform"`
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
		if g.ModelHub == nil && g.Status == "active" && g.ID > 0 && g.ID < studioReservedGroupID && !g.ClaudeCodeOnly &&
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
		if platform, ok := candidates[group.ID]; !ok || group.ModelHub != nil || platform != group.Platform {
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
