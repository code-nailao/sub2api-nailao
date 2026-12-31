package hub

import (
	"encoding/json"
	"strings"
	"testing"
)

const (
	imagePart  = `{"type":"image_url","image_url":{"url":"https://media.example/p"}}`
	videoPart  = `{"type":"video_url","video_url":{"url":"https://media.example/v"}}`
	audioPart  = `{"type":"audio_url","audio_url":{"url":"https://media.example/a"}}`
	firstFrame = `{"type":"image_url","frame_type":"first_frame","image_url":{"url":"https://media.example/start"}}`
	lastFrame  = `{"type":"image_url","frame_type":"last_frame","image_url":{"url":"https://media.example/end"}}`
)

func TestPrepareImage(t *testing.T) {
	const path = "/images/generations"
	const prompt = `"prompt":"x"`
	p := Params{
		Inputs: []string{Text, Image}, MaxImages: 2, Sizes: []string{"512x512"},
		Qualities: []string{"medium", "high"}, Formats: []string{"png", "webp"}, MaxInput: 1,
	}
	out := mediaRequest(t, path, p, prompt+`,"image_urls":[`+languageImageURL+`,"https://media.example/p"],"quality":"high","n":1`, true)
	refs, _ := json.Marshal(out["input_references"])
	if out["image_urls"] != nil || out["size"] != "512x512" || out["quality"] != "high" ||
		out["n"] != float64(1) || out["response_format"] != "b64_json" || out["output_format"] != "png" ||
		string(refs) != `[{"image_url":{"url":`+languageImageURL+`},"type":"image_url"},{"image_url":{"url":"https://media.example/p"},"type":"image_url"}]` {
		t.Error("canvas reference conversion changed content, count, or order")
	}
	job := mediaRequest(t, "/images/jobs", p, prompt+`,"input_references":[`+imagePart+`],"output_format":"webp"`, true)
	if job["response_format"] != "url" {
		t.Error("image jobs require URL delivery")
	}
	mediaRequest(t, "/images/jobs", p, prompt+`,"response_format":"b64_json"`, false)
	for _, extra := range []string{
		`"n":2`, `"n":0`, `"n":"1"`, `"n":1.1`, `"size":"1024x1024"`, `"quality":null`,
		`"quality":"auto"`, `"response_format":"url"`, `"output_format":"jpeg"`, `"stream":true`,
		`"size":"512x512","aspect_ratio":"1:1"`, `"input_references":[]`, `"image_urls":[]`,
		`"image_urls":["https://media.example/p"],"input_references":[` + imagePart + `]`,
		`"image_urls":["https://media.example/p","https://media.example/q","https://media.example/r"]`,
		`"input_references":[` + videoPart + `]`, `"image_urls":["data:image/png;base64,not-data"]`,
		`"input_references":[{"type":"image_url","image_url":{"url":"https://media.example/p","detail":"high"}}]`,
		`"frame_images":[` + firstFrame + `]`, `"provider":{}`, `"models":[]`, `"callback_url":"x"`, `"trace":{}`,
	} {
		mediaRequest(t, path, p, prompt+","+extra, false)
	}
	mediaRequest(t, path, p, `"prompt":"xy"`, false)
	mediaRequest(t, path, p, `"prompt":" "`, false)
	mediaRequest(t, path, Params{}, prompt+`,"input_references":[`+imagePart+`]`, false)
	p.MinImages = 1
	mediaRequest(t, path, p, prompt, false)
}

func TestPrepareVideo(t *testing.T) {
	const prompt = `"prompt":"go"`
	p := Params{
		Inputs: []string{Text, Image, Video, "audio"}, Durations: []int{4, 8},
		Resolutions: []string{"720p", "1080p"}, AspectRatios: []string{"16:9", "9:16"}, Sizes: []string{"1280x720"},
		GenerateAudio: true, Qualities: []string{"low", "high"}, MaxInput: 2,
	}
	out := mediaRequest(t, "/videos", p, prompt, true)
	if out["duration"] != float64(4) || out["resolution"] != "720p" || out["aspect_ratio"] != "16:9" ||
		out["generate_audio"] != false || out["size"] != nil || out["quality"] != "low" {
		t.Error("upstream defaults could bypass a configured limit")
	}
	out = mediaRequest(t, "/videos", p, prompt+`,"duration":8,"size":"1280x720","generate_audio":true,"quality":"high"`, true)
	if out["duration"] != float64(8) || out["resolution"] != nil || out["aspect_ratio"] != nil || out["generate_audio"] != true {
		t.Error("lost caller's video choices")
	}
	for _, extra := range []string{
		`"callback_url":"x"`, `"previous_job_id":"x"`, `"provider":{"options":{}}`, `"user":"id"`, `"model_alias":"x"`,
		`"task":"edit"`, `"task":"extend"`, `"duration":-1`, `"duration":1`, `"duration":4.1`, `"duration":"4"`,
		`"resolution":"4K"`, `"aspect_ratio":"1:1"`, `"quality":"medium"`, `"generate_audio":1`, `"duration":null`,
		`"size":"1280x720","resolution":"720p"`, `"size":"1280x720","aspect_ratio":"16:9"`, `"size":"512x512"`,
		`"frame_images":[` + firstFrame + `]`, `"input_references":[]`, `"input_references":[` + firstFrame + `]`,
		`"input_references":[{"type":"audio_url","audio_url":{"url":"data:audio/wav;base64,YQ=="}}]`,
		`"input_references":[{"type":"video_url","video_url":{"url":"https://localhost/path"}}]`,
		`"input_references":[{"type":"video_url","video_url":{"url":"https://media.example/v"},"callback_url":"x"}]`,
		`"input_references":[{"type":"other"}]`, `"input_references":[{"type":"video_url","image_url":{"url":"https://media.example/p"}}]`,
	} {
		mediaRequest(t, "/videos", p, prompt+","+extra, false)
	}
	mediaRequest(t, "/videos", p, `"prompt":"abc"`, false)
	p.GenerateAudio = false
	mediaRequest(t, "/videos", p, prompt+`,"generate_audio":true`, false)
}

func TestPrepareFramePositions(t *testing.T) {
	const frames = `"prompt":"x","frame_images":[`
	p := Params{
		Inputs: []string{Text}, RequiredInputs: []string{Text, Image},
		Frames: []string{"first_frame", "last_frame"}, Durations: []int{4},
	}
	mediaRequest(t, "/videos", p, frames+firstFrame+"]", true)
	mediaRequest(t, "/videos", p, frames+firstFrame+","+lastFrame+"]", true)
	for _, fields := range []string{
		`"prompt":"x"`, `"prompt":"x","input_references":[` + imagePart + `]`,
		frames + "]", frames + lastFrame + "]", frames + lastFrame + "," + firstFrame + "]", frames + firstFrame + "," + firstFrame + "]",
		frames + firstFrame + "," + lastFrame + "," + lastFrame + "]", frames + imagePart + "]", frames + audioPart + "]",
		frames + firstFrame + `],"input_references":[` + imagePart + `]`,
	} {
		mediaRequest(t, "/videos", p, fields, false)
	}
	p.Frames = []string{"first_frame"}
	mediaRequest(t, "/videos", p, frames+firstFrame+","+lastFrame+"]", false)
}

func TestPrepareReferenceLimits(t *testing.T) {
	const refs = `"prompt":"x","input_references":[`
	p := Params{Inputs: []string{Text, Image, Video, "audio"}, Durations: []int{6}}
	out := mediaRequest(t, "/videos", p, refs+strings.Join([]string{imagePart, videoPart, audioPart}, ",")+"]", true)
	if out["task"] != "generate" {
		t.Fatal("a clip could be treated as an edit")
	}
	for _, part := range []string{imagePart, videoPart, audioPart} {
		mediaRequest(t, "/videos", p, refs+part+","+part+"]", true)
	}
	p.MaxImages, p.MaxVideos, p.MaxAudios = 1, 1, 1
	for _, part := range []string{imagePart, videoPart, audioPart} {
		mediaRequest(t, "/videos", p, refs+part+","+part+"]", false)
	}
	p.MaxImages, p.MaxVideos, p.MaxAudios = 2, 2, 2
	for _, part := range []string{imagePart, videoPart, audioPart} {
		mediaRequest(t, "/videos", p, refs+part+","+part+"]", true)
		mediaRequest(t, "/videos", p, refs+part+","+part+","+part+"]", false)
	}
	p.RequiredInputs = []string{Image, "audio"}
	mediaRequest(t, "/videos", p, refs+imagePart+"]", false)
	mediaRequest(t, "/videos", p, refs+imagePart+","+audioPart+"]", true)
	p.Inputs = []string{Text, Image}
	mediaRequest(t, "/videos", p, refs+imagePart+","+audioPart+"]", false)
}

func TestPrepareVideoFixedBounds(t *testing.T) {
	const body = `{"model":"test-model","prompt":"x"}`
	for _, p := range []Params{
		{}, {Durations: []int{-1}}, {Durations: []int{121}},
		{Durations: []int{4}, Sizes: []string{"9200x9200"}},
	} {
		mediaRequest(t, "/videos", p, `"prompt":"x"`, false)
	}
	m := requestModel(Video, Params{Durations: []int{4}})
	m.DisableAudio = true
	for _, fields := range []string{body, `{"model":"test-model","prompt":"x","generate_audio":false}`} {
		out, err := Prepare("/videos", []byte(fields), m)
		if err != nil || !strings.Contains(string(out), `"generate_audio":false`) {
			t.Error("audio was not forced off")
		}
	}
	if _, err := Prepare("/videos", []byte(`{"model":"test-model","prompt":"x","generate_audio":true}`), m); err == nil {
		t.Error("caller could enable audio despite operator restriction")
	}
}
