package portal

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

var (
	errCanvasTextCatalogUnavailable        = errors.New("canvas_text_catalog_unavailable")
	errStudioKeyListUnavailable            = errors.New("studio_key_list_unavailable")
	errStudioExistingKeyAvailable          = errors.New("studio_existing_key_available")
	errStudioKeyCreationBlocked            = errors.New("studio_key_creation_blocked")
	errStudioExistingAuthorizationRequired = errors.New("existing_authorization_required")
)

type studioGuideKey struct {
	ID         int64      `json:"id"`
	Name       string     `json:"name"`
	Hint       string     `json:"hint"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
}

type studioGuideGroup struct {
	StudioGroup
	Recommended   bool             `json:"recommended"`
	Models        []string         `json:"models"`
	Keys          []studioGuideKey `json:"keys"`
	BoundKeyID    int64            `json:"bound_key_id,omitempty"`
	CreateBlocked bool             `json:"create_blocked,omitempty"`
}

func (key studioKey) displayName() string {
	if len(key.Key) >= 12 {
		// A key can be pasted into its own name in Main. Keep that secret
		// out of the guide and the client's display label too.
		return strings.ReplaceAll(key.Name, key.Key, "••••")
	}
	return key.Name
}

func (key studioKey) guideKey() studioGuideKey {
	out := studioGuideKey{ID: key.ID, Name: key.displayName(), LastUsedAt: key.LastUsedAt}
	if n := len(key.Key); n >= 12 {
		out.Hint = key.Key[n-4:]
	}
	return out
}

// The personal key API excludes team keys. Confirm ownership and routing
// metadata before using any returned credential with this guide.
func (key studioKey) studioDirect(userID, groupID int64, now time.Time, restoreOnly bool) bool {
	const maxSafeKeyID = 1<<53 - 1
	if key.ID < 1 || key.ID > maxSafeKeyID || key.UserID != userID ||
		key.TeamID != 0 || groupID < 1 || key.GroupID != groupID || key.Key == "" ||
		(key.RouteMode != "" && key.RouteMode != "single") ||
		len(key.GroupIDs) > 1 || (len(key.GroupIDs) == 1 && key.GroupIDs[0] != groupID) ||
		(key.Status != "active" && (!restoreOnly || key.Status != "quota_exhausted")) ||
		(key.ExpiresAt != nil && !key.ExpiresAt.After(now)) {
		return false
	}
	if restoreOnly {
		// Reading already accepted work remains possible after its charge
		// exhausts the key. The gateway still enforces its own access checks.
		return true
	}
	// The model gateway can see a different client IP than Portal. The
	// guide cannot establish whether a restricted key will work there.
	return len(key.IPWhitelist) == 0 && len(key.IPBlacklist) == 0 &&
		(key.Quota <= 0 || key.QuotaUsed < key.Quota) &&
		(key.RateLimit5h <= 0 || key.Usage5h < key.RateLimit5h) &&
		(key.RateLimit1d <= 0 || key.Usage1d < key.RateLimit1d) &&
		(key.RateLimit7d <= 0 || key.Usage7d < key.RateLimit7d)
}

// The existing personal API returns full credentials. Inspect each native page
// in memory and keep only display metadata in the guide response.
func (s *Server) studioVisitKeys(r *http.Request, groupID int64, visit func(studioKey)) error {
	const pageSize = 100
	var total, previousID int64
	for page := 1; ; page++ {
		var list struct {
			Items    []studioKey `json:"items"`
			Total    int64       `json:"total"`
			Page     int         `json:"page"`
			PageSize int         `json:"page_size"`
			Pages    int         `json:"pages"`
		}
		path := fmt.Sprintf("/api/v1/keys?page=%d&page_size=%d&status=active&sort_by=id&sort_order=asc", page, pageSize)
		if groupID > 0 {
			path += "&group_id=" + strconv.FormatInt(groupID, 10)
		}
		if err := s.mainAPI(r, http.MethodGet, path, nil, "", &list); err != nil {
			return err
		}
		if page == 1 {
			total = list.Total
		}
		pages := int64(1)
		if total > 0 {
			pages = (total-1)/pageSize + 1
		}
		offset := int64(page-1) * pageSize
		if list.Items == nil || list.Page != page || list.PageSize != pageSize ||
			list.Total != total || total < 0 || int64(list.Pages) != pages ||
			int64(len(list.Items)) != min(pageSize, total-offset) {
			return ErrResponse
		}
		for _, key := range list.Items {
			if key.ID <= previousID {
				return ErrResponse
			}
			previousID = key.ID
			visit(key)
		}
		if int64(page) == pages {
			return nil
		}
	}
}

func (s *Server) studioGuide(w http.ResponseWriter, r *http.Request) {
	user := r.Context().Value(identityKey{}).(Identity)
	canvas := r.URL.Path == "/api/canvas/guide"
	scope := "image"
	if canvas {
		scope = "canvas"
	}
	catalogs, err := s.studioCatalogs(r, scope, nil)
	if err != nil {
		apiError(w, err)
		return
	}
	images, videos, audios, texts := catalogs.images, catalogs.videos, catalogs.audios, catalogs.texts
	// Read keys once even if a group is on several lists. The combined slice
	// is fully built before we collect pointers to its entries.
	st := s.Studio
	guide := make([]studioGuideGroup, 0, len(images.Groups)+len(videos.Groups)+len(audios.Groups)+len(texts.Groups))
	st.mu.Lock()
	for _, catalog := range []studioCatalog{images, videos, audios, texts} {
		for _, group := range catalog.Groups {
			binding := st.bindings[studioBindingIndex(user.ID, group.ID)]
			guide = append(guide, studioGuideGroup{
				StudioGroup: group, Models: catalog.ByID[group.ID].Models, Keys: []studioGuideKey{},
				Recommended: slices.Contains(catalog.recommended, group.ID),
				BoundKeyID:  binding.KeyID, CreateBlocked: st.failed != nil || (binding.Attempted && binding.KeyID == 0),
			})
		}
	}
	st.mu.Unlock()
	byID := make(map[int64][]*studioGuideGroup, len(guide))
	for i := range guide {
		id := guide[i].ID
		byID[id] = append(byID[id], &guide[i])
	}
	custom := s.studioCustomInfo(user)
	custom["usable"] = false
	customBinding, configured := st.customBinding(user.ID)
	customEnabled := custom["enabled"] == true && configured
	if len(guide) > 0 || customEnabled {
		now := time.Now()
		err = s.studioVisitKeys(r, 0, func(key studioKey) {
			if matches := byID[key.GroupID]; len(matches) > 0 && key.studioDirect(user.ID, key.GroupID, now, false) {
				for _, group := range matches {
					group.Keys = append(group.Keys, key.guideKey())
				}
			}
			if customEnabled && key.ID == customBinding.KeyID && key.UserID == user.ID &&
				key.GroupID > 0 && key.Key != "" && key.Status == "active" &&
				(key.ExpiresAt == nil || key.ExpiresAt.After(now)) && !st.mediaEngineGroup(key.GroupID) && !key.modelHubGroup() {
				if _, err := studioCustomCurrent(customBinding, studioKeyPlatform(key)); err == nil {
					custom["usable"] = true
					custom["key"] = key.guideKey()
					custom["models"] = customBinding.Models
					if key.Group != nil {
						custom["group_name"] = key.Group.Name
						custom["platform"] = key.Group.Platform
					}
				}
			}
		})
		if err != nil {
			studioConnectionError(w, errStudioKeyListUnavailable, studioConnectionRequest{})
			return
		}
	}
	for i := range guide {
		group := &guide[i]
		if group.BoundKeyID > 0 && !slices.ContainsFunc(group.Keys, func(key studioGuideKey) bool {
			return key.ID == group.BoundKeyID
		}) {
			group.CreateBlocked = true
		}
		slices.SortFunc(group.Keys, func(a, b studioGuideKey) int {
			if a.LastUsedAt != nil && b.LastUsedAt != nil {
				if order := b.LastUsedAt.Compare(*a.LastUsedAt); order != 0 {
					return order
				}
			} else if a.LastUsedAt != nil {
				return -1
			} else if b.LastUsedAt != nil {
				return 1
			}
			return cmp.Compare(a.ID, b.ID)
		})
	}
	out := map[string]any{
		"user_id": user.ID, "groups": guide[:len(images.Groups)], "custom": custom, "display_ordered": catalogs.ordered,
		"studio_url": s.StudioURL, "canvas_url": s.CanvasURL, "main_origin": s.SubOrigin,
		"viewer": studioViewer(user), "can_manage": user.Role == "admin", "manage_id": studioManageID,
	}
	if canvas {
		end := len(images.Groups) + len(videos.Groups)
		out["video_groups"] = guide[len(images.Groups):end]
		out["audio_groups"] = guide[end : end+len(audios.Groups)]
		// A paused model does not remove the owner's access to a paid
		// video. Never use these IDs as candidates for new authorizations.
		if len(catalogs.hubVideoHistory) > 0 {
			out["hub_video_history_groups"] = catalogs.hubVideoHistory
		}
		out["text_groups"] = guide[end+len(audios.Groups):]
		if catalogs.textUnavailable {
			out["text_groups_unavailable"] = true
		}
	}
	jsonResponse(w, 200, out)
}

func (s *Server) studioPersonalConnection(r *http.Request, in studioConnectionRequest) (studioKey, string, error) {
	user := r.Context().Value(identityKey{}).(Identity)
	var key studioKey
	if err := s.mainAPI(r, http.MethodGet, "/api/v1/keys/"+strconv.FormatInt(int64(in.KeyID), 10), nil, "", &key); err != nil {
		return studioKey{}, "", err
	}
	if key.ID != int64(in.KeyID) || !key.studioDirect(user.ID, in.GroupID, time.Now(), in.RestoreOnly) {
		return studioKey{}, "", ErrCredential
	}

	st := s.Studio
	st.mu.Lock()
	binding := st.bindings[studioBindingIndex(user.ID, in.GroupID)]
	st.mu.Unlock()
	if !in.RestoreOnly && binding.KeyID == key.ID {
		return key, fmt.Sprintf("group-%d", in.GroupID), nil
	}
	// Keep each explicit key's history distinct. Old tasks still resolve
	// group-<id> through their original Portal binding; alias restores always
	// resolve the explicit key even if a later reconciliation binds that key.
	return key, fmt.Sprintf("group-%d-key-%d", in.GroupID, key.ID), nil
}

func studioConnectionError(w http.ResponseWriter, err error, in studioConnectionRequest) {
	status := http.StatusServiceUnavailable
	code := "studio_authorization_unavailable"
	message := "连接暂时无法确认。请稍后重试，或在主站 API 密钥页面核对授权。"
	switch {
	case errors.Is(err, errCanvasTextCatalogUnavailable):
		code = errCanvasTextCatalogUnavailable.Error()
		message = "暂时读不到主站的文本模型，请刷新列表后再试。"
	case errors.Is(err, errStudioKeyListUnavailable):
		code = errStudioKeyListUnavailable.Error()
		message = "暂时读不到你的 API 密钥，请重试。"
	case errors.Is(err, errStudioExistingKeyAvailable):
		status, code = http.StatusConflict, errStudioExistingKeyAvailable.Error()
		message = "这个分组已有可用密钥，请选一把继续。"
	case errors.Is(err, errStudioKeyCreationBlocked), in.CreateKey && errors.Is(err, ErrConflict):
		status, code = http.StatusConflict, errStudioKeyCreationBlocked.Error()
		message = "这个分组已有需要检查的授权。请在 API 密钥页面检查旧密钥，或创建一把后返回选择。"
	case errors.Is(err, errStudioExistingAuthorizationRequired):
		status, code = http.StatusForbidden, errStudioExistingAuthorizationRequired.Error()
		message = "当前分组需要连接一把 API 密钥。"
	case errors.Is(err, ErrCredential), errors.Is(err, ErrNotFound):
		status = http.StatusForbidden
		if in.KeyID > 0 {
			code = "studio_key_unavailable"
			message = "这把密钥当前无法连接。请重新选择，或前往 API 密钥页面查看。"
		} else {
			message = "分组或密钥已不可用。请选择可用密钥，或前往 API 密钥页面核对。"
		}
	case errors.Is(err, ErrConflict):
		status = http.StatusConflict
	}
	jsonResponse(w, status, map[string]string{"error": code, "message": message})
}
