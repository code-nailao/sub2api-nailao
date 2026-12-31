package hub

import (
	"slices"
	"strings"
)

// The general catalog has price metadata but lacks typed media constraints.
// Only a matching detail record on the corresponding endpoint is actionable.
type catalogDetail struct {
	ID     string `json:"id"`
	Inputs []struct {
		Type          string `json:"type"`
		MaxCharacters int    `json:"max_characters"`
		Supported     struct {
			References catalogRange `json:"references"`
			Role       catalogEnum  `json:"role"`
		} `json:"supported_inputs"`
	} `json:"input_modalities"`
	Outputs []struct {
		Type       string `json:"type"`
		Parameters struct {
			Voice  catalogEnum `json:"voice"`
			Format catalogEnum `json:"response_format"`
			Speed  struct {
				Min float64 `json:"min"`
				Max float64 `json:"max"`
			} `json:"speed"`
		} `json:"supported_parameters"`
	} `json:"output_modalities"`
	Image struct {
		Resolution  catalogEnum  `json:"resolution"`
		AspectRatio catalogEnum  `json:"aspect_ratio"`
		Format      catalogEnum  `json:"output_format"`
		Quality     catalogEnum  `json:"quality"`
		Size        catalogEnum  `json:"size"`
		References  catalogRange `json:"input_references"`
	} `json:"supported_parameters"`
	Durations     []int          `json:"supported_durations"`
	Resolutions   []string       `json:"supported_resolutions"`
	Qualities     []string       `json:"supported_qualities"`
	AspectRatios  []string       `json:"supported_aspect_ratios"`
	Sizes         []string       `json:"supported_sizes"`
	Frames        []string       `json:"supported_frame_images"`
	Tasks         []string       `json:"supported_tasks"`
	GenerateAudio bool           `json:"generate_audio"`
	Required      []string       `json:"required_input_modalities"`
	SKUs          map[string]any `json:"pricing_skus"`
}

type catalogRange struct {
	Min int `json:"min"`
	Max int `json:"max"`
}

type catalogEnum struct {
	Type   string   `json:"type"`
	Values []string `json:"values"`
}

func catalogSubset(values []string, allowed ...string) []string {
	var result []string
	for _, v := range values {
		if slices.Contains(allowed, v) && !slices.Contains(result, v) {
			result = append(result, v)
		}
	}
	return result
}

func catalogFormats(kind string, values []string) []string {
	var result []string
	for _, v := range values {
		if catalogFormat(kind, v) && !slices.Contains(result, v) {
			result = append(result, v)
		}
	}
	return result
}

func positiveVideoRate(raw any) bool {
	v, _ := raw.(string)
	return catalogNumber.MatchString(v) && strings.Trim(v, "0.") != ""
}

func videoReferenceProfile(p Params) bool {
	return slices.Contains(p.Inputs, Text) && slices.Contains(p.Inputs, Image) &&
		slices.Contains(p.Inputs, Video) && slices.Contains(p.Inputs, "audio") &&
		slices.Contains(p.Frames, "first_frame") && slices.Contains(p.Frames, "last_frame")
}

func (d catalogDetail) parameters(kind string) (Params, bool) {
	var p Params
	var frameInput bool
	output := d.Outputs[0].Parameters
	for _, input := range d.Inputs {
		switch input.Type {
		case Text:
			p.MaxInput = min(max(input.MaxCharacters, 0), 32000)
		case Image:
			r := input.Supported.References
			if kind == Image {
				if r.Max == 0 {
					r.Max = d.Image.References.Max
				}
				r.Min = max(r.Min, d.Image.References.Min)
			}
			p.MinImages, p.MaxImages = r.Min, r.Max
			// Role names describe frame placement. The image modality also
			// permits general references, subject to upstream validation.
			if roles := input.Supported.Role.Values; kind == Video && len(roles) > 0 &&
				!slices.Contains(roles, "reference") {
				frameInput = true
				continue
			}
		case Video:
			if kind == Video {
				p.MaxVideos = input.Supported.References.Max
			}
		case "audio":
			if kind == Video {
				p.MaxAudios = input.Supported.References.Max
			}
		default:
			continue
		}
		p.Inputs = append(p.Inputs, input.Type)
	}
	switch kind {
	case Image:
		p.Inputs = catalogSubset(p.Inputs, Text, Image)
		p.Resolutions = d.Image.Resolution.Values
		p.AspectRatios = d.Image.AspectRatio.Values
		p.Qualities = d.Image.Quality.Values
		p.Formats = catalogFormats(kind, d.Image.Format.Values)
		p.AllowSize = d.Image.Size.Type == "boolean"
		p.Sizes = d.Image.Size.Values
		if len(d.Image.Format.Values) > 0 && len(p.Formats) == 0 {
			return p, false
		}
	case Video:
		if len(d.Tasks) > 0 && !slices.Contains(d.Tasks, "generate") {
			return p, false
		}
		p.Frames = catalogSubset(d.Frames, "first_frame", "last_frame")
		if frameInput {
			// Preserve the previous ordering of every existing input.
			p.Inputs = append(p.Inputs, Image)
		}
		references := videoReferenceProfile(p) && positiveVideoRate(d.SKUs["video_tokens"]) &&
			positiveVideoRate(d.SKUs["video_tokens_with_video_input"])
		auto := references && slices.Contains(d.Durations, -1)
		for _, seconds := range d.Durations {
			if seconds > 0 && seconds <= 120 {
				p.Durations = append(p.Durations, seconds)
			} else if seconds != -1 {
				auto = false // The fixed choices do not bound automatic duration.
			}
		}
		if len(p.Durations) == 0 {
			return p, false
		}
		if auto {
			p.Durations = append(p.Durations, -1) // Never make it the implicit default.
		}
		p.RequiredInputs = catalogSubset(d.Required, Text, Image, Video, "audio")
		if len(p.RequiredInputs) != len(d.Required) {
			return p, false
		}
		p.Resolutions = d.Resolutions
		p.Qualities = d.Qualities
		p.AspectRatios = d.AspectRatios
		p.Sizes = d.Sizes
		p.GenerateAudio = d.GenerateAudio
	case Speech:
		p.Inputs = catalogSubset(p.Inputs, Text)
		p.Formats = catalogFormats(kind, output.Format.Values)
		if len(p.Formats) == 0 {
			return p, false
		}
		for _, voice := range output.Voice.Values {
			if optionName(voice) {
				p.Voices = append(p.Voices, voice)
			}
		}
		if len(p.Voices) == 0 {
			return p, false
		}
		p.MinSpeed, p.MaxSpeed = output.Speed.Min, output.Speed.Max
	case Transcription:
		// response_format concerns the transcript, not the uploaded audio.
		if !slices.Contains(output.Format.Values, "json") || !slices.Contains(p.Inputs, "audio") {
			return p, false
		}
		p.Inputs = []string{"audio"}
		return p, true
	}
	return p, slices.Contains(p.Inputs, Text)
}
