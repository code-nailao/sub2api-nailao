package hub

import "strings"

func (b *referenceBuilder) nonVideo(m Model) {
	p := m.Pricing
	switch m.Capability {
	case Image:
		// The catalog's output quote is per image token. A fixed price
		// per output image would require separate endpoint tier data.
		b.add("million_tokens", "output", "", "", p["image_output"], 1_000_000, false)
		if accepts(m.Params, Image, Text) {
			b.add("image", "reference_image", "", "", p["image"], 1, false)
		}
	case Speech, Transcription:
		// Only the single-meter audio tariff uses the prompt field for
		// character or time units. Mixed token tariffs cannot be converted.
		if !singleAudioMeter(p) {
			return
		}
		if m.Capability == Speech {
			b.add("million_characters", "input", "", "", p["prompt"], 1_000_000, false)
		} else {
			b.add("second", "audio", "", "", p["prompt"], 1, false)
		}
	case Text, Decisions, Embeddings, Rerank:
		if accepts(m.Params, Text, Text) {
			b.add("million_tokens", "input", "", "", p["prompt"], 1_000_000, false)
		}
		if m.Capability == Text || m.Capability == Decisions {
			b.add("million_tokens", "output", "", "", p["completion"], 1_000_000, false)
		}
		unit := "request"
		if m.Capability == Rerank {
			unit = "search_unit"
		}
		b.add(unit, "", "", "", p["request"], 1, false)
	}
}

func singleAudioMeter(pricing map[string]string) bool {
	if !catalogNumber.MatchString(pricing["completion"]) {
		return false
	}
	for key, price := range pricing {
		if key != "prompt" && catalogPriceKey(key) &&
			(!catalogNumber.MatchString(price) || strings.Trim(price, "0.") != "") {
			return false
		}
	}
	return true
}
