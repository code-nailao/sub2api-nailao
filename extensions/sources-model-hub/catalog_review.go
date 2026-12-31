package hub

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// IDs may occur on more than one endpoint. Review and revocation are scoped
// to the pair, never to an alias or to the ID alone.
type catalogKey struct {
	id, capability string
}

func (m Model) key() catalogKey {
	return catalogKey{m.ID, m.Capability}
}

func (m Model) discovered() Params {
	if m.DiscoveredParams != nil {
		return *m.DiscoveredParams
	}
	return m.Params
}

// Compare the persisted representation. An empty optional list and a nil
// list both disappear in a saved snapshot, while order and actual limits
// still matter because the first option may be a request default.
func sameCatalogParams(a, b Params) bool {
	left, err := json.Marshal(a)
	if err != nil {
		return false
	}
	right, err := json.Marshal(b)
	return err == nil && bytes.Equal(left, right)
}

func sameOffer(a, b Model) bool {
	return a.Available && b.Available && maps.Equal(a.Pricing, b.Pricing) &&
		sameCatalogParams(a.discovered(), b.discovered())
}

// CommonCatalog keeps only interchangeable offers. An account added to a
// group must not let the scheduler silently switch prices or constraints.
func CommonCatalog(first, next []Model) []Model {
	byKey := make(map[catalogKey]Model, len(next))
	for _, model := range next {
		byKey[model.key()] = model
	}
	return slices.DeleteFunc(first, func(m Model) bool { return !sameOffer(m, byKey[m.key()]) })
}

func (m Model) videoReferenceOffer() bool {
	return m.Capability == Video && videoReferenceProfile(m.discovered()) &&
		positiveVideoRate(m.Pricing["video_tokens"]) && positiveVideoRate(m.Pricing["video_tokens_with_video_input"])
}

// Compare the exact projection made by older parsers. Discovery can now
// describe more options for the same upstream record. Only the prior grant
// survives, and only under an unchanged raw fingerprint and full price map.
// Account intersection deliberately continues to use strict sameOffer.
func sameLegacyOffer(previous, current Model) bool {
	if previous.DiscoveredParams == nil || !previous.Available || !current.Available ||
		!maps.Equal(previous.Pricing, current.Pricing) {
		return false
	}
	digest, err := hex.DecodeString(current.Pricing["_digest"])
	if err != nil || len(digest) != sha256.Size {
		return false
	}
	p := current.discovered()
	switch current.Capability {
	case Image:
		p.MaxImages = min(8, p.MaxImages) // Historical discovery only.
	case Video:
		if !slices.Contains(previous.DiscoveredParams.Inputs, Image) {
			p.Inputs = slices.DeleteFunc(slices.Clone(p.Inputs), func(input string) bool { return input == Image })
		}
		if current.videoReferenceOffer() {
			p.Durations = fixedDurations(p.Durations)
		}
	default:
		return false
	}
	return sameCatalogParams(previous.discovered(), p)
}

// MergeCatalog carries a review forward only while the complete upstream
// offer is unchanged. Keep withdrawn offers for the following review cycle
// so an operator can see why an entry disappeared.
func MergeCatalog(stored, observed []Model, sameSource bool) []Model {
	old := make(map[catalogKey]Model, len(stored))
	for _, model := range stored {
		old[model.key()] = model
	}
	models := make([]Model, 0, len(observed))
	for _, model := range observed {
		previous := old[model.key()]
		delete(old, model.key())
		source := model.Params
		model.DiscoveredParams = &source
		model.Enabled, model.Verified, model.MaxCost = false, false, ""
		if sameSource && (sameOffer(previous, model) || sameLegacyOffer(previous, model)) {
			model.Enabled, model.Verified, model.MaxCost = previous.Enabled, previous.Verified, previous.MaxCost
			model.Params = previous.Params
		} else if slices.Contains(source.Durations, -1) {
			model.Params.Durations = fixedDurations(source.Durations)
		}
		models = append(models, model)
	}
	for _, model := range stored {
		if _, removed := old[model.key()]; removed && model.Available {
			model.Available, model.Enabled, model.Verified = false, false, false
			models = append(models, model)
		}
	}
	return models
}

var errReview = errors.New("invalid model review")

// ReviewCatalog is a full-snapshot edit. Discovery owns every field other than
// the switches, the operator's ceiling, and narrower parameter selections.
func ReviewCatalog(stored, edits []Model) ([]Model, error) {
	if len(stored) != len(edits) {
		return nil, errReview
	}
	byKey := make(map[catalogKey]Model, len(edits))
	for _, edit := range edits {
		byKey[edit.key()] = edit
	}
	out := slices.Clone(stored)
	for i := range out {
		m := &out[i]
		edit, ok := byKey[m.key()]
		if !ok || edit.Enabled && !edit.Verified || edit.Verified && !m.Available ||
			(edit.Verified || edit.MaxCost != "") && !ValidCeiling(edit.MaxCost) {
			return nil, errReview
		}
		delete(byKey, m.key())
		// An unchanged unreviewed entry should not block pausing the group.
		if edit.Verified || !sameCatalogParams(edit.Params, m.Params) {
			p, valid := reviewParams(m.Capability, m.discovered(), edit.Params)
			if !valid || (slices.Contains(p.Durations, -1) && !m.videoReferenceOffer()) {
				return nil, errReview
			}
			m.Params = p
		}
		m.Enabled, m.Verified, m.MaxCost = edit.Enabled, edit.Verified, edit.MaxCost
	}
	return out, nil
}

// Empty selections restore the discovered limit. A missing upstream enum
// can be supplied manually, subject to the protocol's own safety limits.
func restrictEnum[T comparable](values *[]T, source []T, maxLen int, valid func(T) bool) bool {
	if len(*values) == 0 {
		*values = source
	}
	if len(*values) > maxLen {
		return false
	}
	allowed := make(map[T]bool, len(source))
	for _, v := range source {
		allowed[v] = true
	}
	seen := make(map[T]bool, len(*values))
	for _, v := range *values {
		if seen[v] || len(source) != 0 && !allowed[v] || !valid(v) {
			return false
		}
		seen[v] = true
	}
	return true
}

func optionName(s string) bool {
	if s == "" || len(s) > 128 || strings.TrimSpace(s) != s {
		return false
	}
	for _, ch := range s {
		if !unicode.IsLetter(ch) && !unicode.IsDigit(ch) && !strings.ContainsRune(" -_.:()+", ch) {
			return false
		}
	}
	return true
}

func restrictMaximum(limit *int, source, hard int) bool {
	if *limit == 0 {
		*limit = source
	}
	return *limit >= 0 && *limit <= hard && (source == 0 || *limit <= source)
}

func catalogDimensions(size string) bool {
	w, h, found := strings.Cut(size, "x")
	if !found {
		return false
	}
	for _, axis := range []string{w, h} {
		n, err := strconv.Atoi(axis)
		if err != nil || n < 1 || n > 8192 || strconv.Itoa(n) != axis {
			return false
		}
	}
	return true
}

func catalogFormat(capability, format string) bool {
	switch capability {
	case Image:
		return slices.Contains([]string{"png", "jpeg", "webp"}, format)
	case Speech:
		return slices.Contains([]string{"mp3", "pcm", "wav", "flac", "opus"}, format)
	case Transcription:
		return slices.Contains([]string{"wav", "mp3", "flac", "m4a", "ogg", "webm", "aac"}, format)
	case Embeddings:
		return format == "float" || format == "base64"
	default:
		return false
	}
}

func fixedDurations(source []int) []int {
	return slices.DeleteFunc(slices.Clone(source), func(n int) bool { return n == -1 })
}

// Automatic duration is opt-in and always accompanied by a fixed default.
func reviewDurations(kind string, source []int, selected *[]int) bool {
	auto := kind == Video && slices.Contains(source, -1)
	if auto && len(*selected) == 0 {
		*selected = fixedDurations(source)
	}
	return restrictEnum(selected, source, 121, func(n int) bool {
		return (n > 0 && n <= 120) || (n == -1 && auto)
	}) && (kind != Video || len(*selected) > 0 && (*selected)[0] > 0)
}

// Clearing an operator limit restores the source constraint. A missing
// upstream maximum leaves the count open, even when a minimum is required.
func reviewReferenceLimit(limit *int, source int) bool {
	if *limit == 0 {
		*limit = source
	}
	return *limit >= 0 && referenceCountAllowed(*limit, source)
}

func reviewParams(capability string, source, p Params) (Params, bool) {
	maxInput := 32000
	switch capability {
	case Text, Decisions, Embeddings, Rerank:
		maxInput = 1_000_000
	case Transcription:
		maxInput = 25 << 20
	case Video, Image, Speech:
	default:
		return Params{}, false
	}
	if p.MinImages == 0 {
		p.MinImages = source.MinImages
	}
	if p.MinSpeed == 0 {
		p.MinSpeed = source.MinSpeed
	}
	if p.MaxSpeed == 0 {
		p.MaxSpeed = source.MaxSpeed
	}
	// Required inputs and support for custom dimensions are properties of
	// the endpoint. An edit cannot remove a mandatory reference.
	p.RequiredInputs, p.AllowSize = source.RequiredInputs, source.AllowSize
	valid := restrictMaximum(&p.MaxInput, source.MaxInput, maxInput) &&
		restrictMaximum(&p.MaxTokens, source.MaxTokens, 131072) &&
		reviewReferenceLimit(&p.MaxImages, source.MaxImages) &&
		reviewReferenceLimit(&p.MaxVideos, source.MaxVideos) &&
		reviewReferenceLimit(&p.MaxAudios, source.MaxAudios) &&
		p.MinImages >= 0 && p.MinImages >= source.MinImages && referenceCountAllowed(p.MinImages, p.MaxImages) &&
		(p.MinSpeed == 0 && p.MaxSpeed == 0 || capability == Speech && source.MaxSpeed > 0 && p.MinSpeed >= 0.25 && p.MaxSpeed <= 4) &&
		p.MinSpeed >= source.MinSpeed && p.MinSpeed <= p.MaxSpeed &&
		(source.MaxSpeed == 0 || p.MaxSpeed <= source.MaxSpeed) &&
		(!p.GenerateAudio || source.GenerateAudio) && (!p.Stream || source.Stream) &&
		(source.AllowSize || len(source.Sizes) != 0 || len(p.Sizes) == 0) &&
		reviewDurations(capability, source.Durations, &p.Durations) &&
		restrictEnum(&p.Frames, source.Frames, 2, func(s string) bool { return s == "first_frame" || s == "last_frame" }) &&
		restrictEnum(&p.Inputs, source.Inputs, 4, func(s string) bool { return s == Image || s == Video || s == "audio" || s == Text }) &&
		restrictEnum(&p.Resolutions, source.Resolutions, 64, optionName) &&
		restrictEnum(&p.AspectRatios, source.AspectRatios, 64, optionName) &&
		restrictEnum(&p.Qualities, source.Qualities, 64, optionName) &&
		restrictEnum(&p.Sizes, source.Sizes, 128, catalogDimensions) &&
		restrictEnum(&p.Formats, source.Formats, 32, func(s string) bool { return catalogFormat(capability, s) }) &&
		restrictEnum(&p.Voices, source.Voices, 2048, optionName)
	if !valid || len(p.Frames) > 0 && len(source.Frames) == 0 && !slices.Contains(source.Inputs, Image) {
		return Params{}, false
	}
	if len(p.Inputs) > 0 && (capability == Transcription && !slices.Contains(p.Inputs, "audio") ||
		capability != Transcription && !slices.Contains(p.Inputs, Text)) {
		return Params{}, false
	}
	// Removing an input must not leave an impossible mandatory reference.
	for _, input := range p.RequiredInputs {
		if !slices.Contains(p.Inputs, input) && !(input == Image && slices.Contains(p.Frames, "first_frame")) {
			return Params{}, false
		}
	}
	if p.MinImages > 0 && !slices.Contains(p.Inputs, Image) {
		return Params{}, false
	}
	return p, true
}
