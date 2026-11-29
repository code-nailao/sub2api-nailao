package service

import (
	"strconv"
	"strings"
	"unicode"
)

// ParseKeyRecommendedGroupIDs turns the stored value of SettingKeyKeyRecommendedGroupIDs
// into a normalized ID list. ASCII commas, Chinese commas and whitespace separate
// entries; duplicates are dropped keeping the first occurrence; anything that is not
// a positive integer is ignored. The result is never nil, so it encodes as [] and not null.
func ParseKeyRecommendedGroupIDs(raw string) []int64 {
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == '，' || unicode.IsSpace(r)
	})
	ids := make([]int64, 0, len(fields))
	for _, field := range fields {
		if id, err := strconv.ParseInt(field, 10, 64); err == nil {
			ids = append(ids, id)
		}
	}
	return NormalizeKeyRecommendedGroupIDs(ids)
}

// NormalizeKeyRecommendedGroupIDs drops non-positive and duplicate IDs, keeping the
// order of first occurrence. The result is never nil.
func NormalizeKeyRecommendedGroupIDs(ids []int64) []int64 {
	out := make([]int64, 0, len(ids))
	seen := make(map[int64]struct{}, len(ids))
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

// FormatKeyRecommendedGroupIDs renders the normalized list as the comma-separated
// string that is stored in settings.
func FormatKeyRecommendedGroupIDs(ids []int64) string {
	normalized := NormalizeKeyRecommendedGroupIDs(ids)
	parts := make([]string, len(normalized))
	for i, id := range normalized {
		parts[i] = strconv.FormatInt(id, 10)
	}
	return strings.Join(parts, ",")
}

// NormalizeKeyRecommendedLabel trims the admin-entered switch label; empty means the
// frontend built-in text.
func NormalizeKeyRecommendedLabel(label string) string {
	return strings.TrimSpace(label)
}
