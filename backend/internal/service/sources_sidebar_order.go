package service

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

const (
	SettingKeyUserSidebarOrder  = "user_sidebar_order"
	SettingKeyAdminSidebarOrder = "admin_sidebar_order"
	maxSidebarOrderBytes        = 16 << 10
	maxSidebarPaths             = 128
)

// SidebarOrder only ranks existing menu entries. Permission and feature filters
// are still applied by the sidebar before it uses these hints.
type SidebarOrder struct {
	Sections []string            `json:"sections"`
	Items    map[string][]string `json:"items"`
	Children map[string][]string `json:"children"`
}

func emptySidebarOrder() SidebarOrder {
	return SidebarOrder{Sections: []string{}, Items: map[string][]string{}, Children: map[string][]string{}}
}

// Accept partial objects (including {} to reset), but never interpret a typo,
// a null list or an unexpected object as a request to clear the saved order.
func (order *SidebarOrder) UnmarshalJSON(data []byte) error {
	if len(data) > maxSidebarOrderBytes {
		return errors.New("sidebar order is too large")
	}
	type wire SidebarOrder
	next := emptySidebarOrder()
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode((*wire)(&next)); err != nil {
		return err
	}
	if next.Sections == nil || next.Items == nil || next.Children == nil {
		return errors.New("sidebar sections, items and children cannot be null")
	}
	*order = next
	return nil
}

var (
	userSidebarSections  = []string{"workspace", "tools", "billing", "personal", "more"}
	adminSidebarSections = []string{"adminCore", "adminResources", "adminBusiness", "adminSystem", "adminMore"}
	customSidebarPath    = regexp.MustCompile(`^/custom/[a-zA-Z0-9_-]{1,32}$`)
	// Only user menu paths can be published. Keep labels, grouping and ordering in the frontend.
	userSidebarPath  = regexp.MustCompile(`^/(dashboard|keys|usage|settings/mcp|model-plaza|monitor|subscriptions|purchase|orders|invoices|redeem|affiliate|profile|tickets)$`)
	adminSidebarPath = regexp.MustCompile(`^/admin/[a-z][a-z0-9-]{0,62}$`)
	adminParentPath  = regexp.MustCompile(`^/admin/(channels|orders|affiliates|security-audit)$`)
	adminChildPath   = regexp.MustCompile(`^/admin/[a-z][a-z0-9-]{0,62}/[a-z][a-z0-9-]{0,62}$`)
)

func validSidebarItem(path string, admin bool) bool {
	if customSidebarPath.MatchString(path) {
		return true
	}
	if admin {
		// Simple mode also shows these two personal entries in management.
		return path == "/keys" || path == "/settings/mcp" || adminSidebarPath.MatchString(path)
	}
	return userSidebarPath.MatchString(path)
}

func validSidebarChild(parent, path string) bool {
	// The audit menu groups sibling routes. Orders includes its own root.
	if parent == "/admin/security-audit" {
		return path == "/admin/risk-control" || path == "/admin/prompt-audit"
	}
	return (parent == "/admin/orders" && path == parent) ||
		(strings.HasPrefix(path, parent+"/") && adminChildPath.MatchString(path))
}

func (order SidebarOrder) valid(admin bool) bool {
	groups := userSidebarSections
	if admin {
		groups = adminSidebarSections
	}
	if len(order.Sections) > len(groups) || len(order.Items) > len(groups) || (!admin && len(order.Children) != 0) {
		return false
	}
	for i, name := range order.Sections {
		if !slices.Contains(groups, name) || slices.Contains(order.Sections[:i], name) {
			return false
		}
	}
	seen := make(map[string]bool)
	for group, paths := range order.Items {
		if !slices.Contains(groups, group) || paths == nil || len(seen)+len(paths) > maxSidebarPaths {
			return false
		}
		for _, path := range paths {
			if seen[path] || !validSidebarItem(path, admin) {
				return false
			}
			seen[path] = true
		}
	}
	count := len(seen)
	for parent, paths := range order.Children {
		count += len(paths)
		if !adminParentPath.MatchString(parent) || paths == nil || count > maxSidebarPaths {
			return false
		}
		for i, path := range paths {
			if !validSidebarChild(parent, path) || slices.Contains(paths[:i], path) {
				return false
			}
		}
	}
	return true
}

func parseSidebarOrder(settings map[string]string, key string, public bool) SidebarOrder {
	raw := settings[key]
	var order SidebarOrder
	if raw == "" || len(raw) > maxSidebarOrderBytes || json.Unmarshal([]byte(raw), &order) != nil || !order.valid(key == SettingKeyAdminSidebarOrder) {
		return emptySidebarOrder()
	}
	order.filterCustomItems(settings[SettingKeyCustomMenuItems], key, public)
	return order
}

func sidebarMenuVisibility(raw string) map[string]string {
	var menus []struct {
		ID         string `json:"id"`
		Visibility string `json:"visibility"`
	}
	visibility := make(map[string]string)
	if json.Unmarshal([]byte(raw), &menus) == nil {
		for _, menu := range menus {
			path := "/custom/" + menu.ID
			if _, duplicate := visibility[path]; duplicate {
				menu.Visibility = "" // Ambiguous legacy IDs belong to neither role.
			}
			visibility[path] = menu.Visibility
		}
	}
	return visibility
}

// Menus can change visibility in the same PUT as the order, or independently.
// Keep unresolved IDs editable by admins, but publish only confirmed user links.
func (order *SidebarOrder) filterCustomItems(raw, key string, public bool) {
	role := "user"
	if key == SettingKeyAdminSidebarOrder {
		role = "admin"
	}
	var visibility map[string]string
	hidden := func(path string) bool {
		if !strings.HasPrefix(path, "/custom/") {
			return false
		}
		if visibility == nil {
			visibility = sidebarMenuVisibility(raw)
		}
		actual, known := visibility[path]
		return actual != role && (known || public)
	}
	// The previous settings used for audit may still reference the same maps.
	var filtered map[string][]string
	for group, paths := range order.Items {
		if !slices.ContainsFunc(paths, hidden) {
			continue
		}
		if filtered == nil {
			filtered = maps.Clone(order.Items)
		}
		filtered[group] = slices.DeleteFunc(slices.Clone(paths), hidden)
	}
	if filtered != nil {
		order.Items = filtered
	}
}

func addSidebarOrderUpdate(updates map[string]string, key string, order *SidebarOrder, customMenus string) error {
	if order.Sections == nil && order.Items == nil && order.Children == nil {
		return nil // Older Go callers have no sidebar settings. An explicit {} is non-nil.
	}
	if order.Sections == nil {
		order.Sections = []string{}
	}
	if order.Items == nil {
		order.Items = map[string][]string{}
	}
	if order.Children == nil {
		order.Children = map[string][]string{}
	}
	if !order.valid(key == SettingKeyAdminSidebarOrder) {
		return infraerrors.BadRequest("INVALID_SIDEBAR_ORDER", "Invalid "+key+" sections or menu paths")
	}
	order.filterCustomItems(customMenus, key, false)
	data, err := json.Marshal(order)
	if err != nil || len(data) > maxSidebarOrderBytes {
		return infraerrors.BadRequest("INVALID_SIDEBAR_ORDER", "Invalid or oversized "+key)
	}
	updates[key] = string(data)
	return nil
}
