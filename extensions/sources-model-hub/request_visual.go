package hub

import "slices"

func prepareVisual(path string, obj map[string]any, model Model) bool {
	p := model.Params
	if !accepts(p, Text, Text) || !boundedText(obj["prompt"], limit(p.MaxInput, maxMediaText)) {
		return false
	}
	video := path == "/videos"
	// Only positive public tariff keys survive the gateway projection.
	// The source shape and limits were checked before publication.
	_, base := model.Pricing["video_tokens"]
	_, reference := model.Pricing["video_tokens_with_video_input"]
	tokenVideo := video && base && reference
	if video {
		if !prepareVideo(obj, p, model.DisableAudio, tokenVideo) {
			return false
		}
	} else if !prepareImage(path, obj, p) {
		return false
	}
	if !choose(obj, "quality", p.Qualities) {
		return false
	}

	_, suppliedAspect := obj["aspect_ratio"]
	// Exact pixels and the resolution/aspect pair are alternative ways to
	// specify dimensions. Never silently discard a conflicting selection.
	if obj["size"] != nil || (obj["resolution"] == nil && obj["aspect_ratio"] == nil &&
		len(p.Resolutions) == 0 && len(p.AspectRatios) == 0) {
		if obj["resolution"] != nil || obj["aspect_ratio"] != nil || !choose(obj, "size", p.Sizes) {
			return false
		}
		if size, present := obj["size"].(string); present && !catalogDimensions(size) {
			return false
		}
	} else if !choose(obj, "resolution", p.Resolutions) || !choose(obj, "aspect_ratio", p.AspectRatios) {
		return false
	}

	counts := map[string]int{Text: 1}
	if frames, supplied := obj["frame_images"]; supplied {
		if obj["input_references"] != nil || !validFrames(frames, p, counts) {
			return false
		}
	} else if refs, supplied := obj["input_references"]; supplied {
		if !validReferences(refs, p, video, referenceBoundsFor(tokenVideo), counts) {
			return false
		}
	}
	for _, kind := range p.RequiredInputs {
		if counts[kind] == 0 {
			return false
		}
	}
	// The complete reviewed ratio set allows the upstream to follow a
	// frame or reference clip. Narrowed lists must still force a safe default.
	if tokenVideo && model.AllowAdaptiveAspect && !suppliedAspect && slices.Contains(p.Inputs, Image) &&
		(obj["frame_images"] != nil || counts[Video] > 0) {
		delete(obj, "aspect_ratio")
	}
	// A lone clip is treated as an edit on some endpoints unless the task
	// is explicit. Editing and continuing old jobs have different costs.
	if counts[Video] != 0 {
		obj["task"] = "generate"
	}
	return counts[Image] >= p.MinImages
}

func prepareVideo(obj map[string]any, p Params, disableAudio, tokenVideo bool) bool {
	if !allowed(obj, "model", "prompt", "task", "duration", "resolution", "aspect_ratio", "size", "quality",
		"generate_audio", "frame_images", "input_references") {
		return false
	}
	if v, present := obj["task"]; present && v != "generate" {
		return false
	}
	if len(p.Durations) == 0 || p.Durations[0] <= 0 || p.Durations[0] > 120 {
		return false
	}
	if v, present := obj["duration"]; present {
		seconds, ok := integer(v, -1, 120)
		if !ok || seconds == 0 || seconds == -1 && !tokenVideo || !slices.Contains(p.Durations, seconds) {
			return false
		}
	} else {
		obj["duration"] = p.Durations[0]
	}
	// If the endpoint supports audio but an operator disabled it, never
	// let an upstream default add a chargeable soundtrack.
	if v, present := obj["generate_audio"]; present {
		audio, ok := v.(bool)
		if !ok || (!p.GenerateAudio && !disableAudio) || (audio && disableAudio) {
			return false
		}
	} else if p.GenerateAudio || disableAudio {
		obj["generate_audio"] = false
	}
	return true
}

func prepareImage(path string, obj map[string]any, p Params) bool {
	if !allowed(obj, "model", "prompt", "n", "size", "resolution", "aspect_ratio", "quality", "output_format",
		"image_urls", "input_references", "response_format", "stream") {
		return false
	}
	if n, present := obj["n"]; present {
		if _, ok := integer(n, 1, 1); !ok {
			return false
		}
	}
	if v, present := obj["stream"]; present && v != false {
		return false
	}
	obj["n"] = 1
	response := "b64_json"
	if path == "/images/jobs" {
		response = "url"
	}
	if !fixed(obj, "response_format", response) || !choose(obj, "output_format", p.Formats) {
		return false
	}
	if format, present := obj["output_format"].(string); present && !catalogFormat(Image, format) {
		return false
	}

	// The canvas uses a flat list. Convert once and apply the same checks
	// to the canonical references that direct API callers submit.
	if v, present := obj["image_urls"]; present {
		urls, _ := v.([]any)
		if obj["input_references"] != nil || len(urls) == 0 || len(urls) > 8 {
			return false
		}
		refs := make([]any, len(urls))
		for i, src := range urls {
			refs[i] = map[string]any{"type": "image_url", "image_url": map[string]any{"url": src}}
		}
		obj["input_references"] = refs
		delete(obj, "image_urls")
	}
	return true
}

func validFrames(v any, p Params, counts map[string]int) bool {
	frames, _ := v.([]any)
	if len(frames) == 0 || len(frames) > 2 {
		return false
	}
	for i, raw := range frames {
		frame, _ := raw.(map[string]any)
		kind := []string{"first_frame", "last_frame"}[i]
		if !allowed(frame, "type", "image_url", "frame_type") || frame["frame_type"] != kind ||
			!slices.Contains(p.Frames, kind) || !validPartURL(frame, Image) {
			return false
		}
	}
	counts[Image] = len(frames)
	return true
}

func validPartURL(part map[string]any, kind string) bool {
	field := kind + "_url"
	source, _ := part[field].(map[string]any)
	return part["type"] == field && allowed(source, "url") && mediaURL(source["url"], kind)
}

func validReferences(v any, p Params, video bool, bounds referenceBounds, counts map[string]int) bool {
	refs, _ := v.([]any)
	if len(refs) == 0 || len(refs) > bounds.images+bounds.videos+bounds.audios {
		return false
	}
	for _, raw := range refs {
		part, _ := raw.(map[string]any)
		var kind string
		var maximum int
		switch part["type"] {
		case "image_url":
			kind, maximum = Image, referenceLimit(p.MaxImages, bounds.images)
		case "audio_url":
			kind, maximum = audioInput, referenceLimit(p.MaxAudios, bounds.audios)
		case "video_url":
			kind, maximum = Video, referenceLimit(p.MaxVideos, bounds.videos)
		default:
			return false
		}
		counts[kind]++
		if (!video && kind != Image) || !slices.Contains(p.Inputs, kind) || counts[kind] > maximum ||
			!allowed(part, "type", kind+"_url") || !validPartURL(part, kind) {
			return false
		}
	}
	return true
}
