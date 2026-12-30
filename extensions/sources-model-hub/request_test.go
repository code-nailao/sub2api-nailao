package hub

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func requestModel(capability string, p Params) Model {
	return Model{ID: "test-model", Capability: capability, Enabled: true, Available: true, Verified: true, MaxCost: "1", Params: p}
}

func TestRequestRejectsUnpublishedModels(t *testing.T) {
	for _, change := range []func(*Model){
		func(m *Model) { m.ID = "" },
		func(m *Model) { m.ID = "TEST-MODEL" },
		func(m *Model) { m.Capability = Speech },
		func(m *Model) { m.Enabled = false },
		func(m *Model) { m.Available = false },
		func(m *Model) { m.Verified = false },
		func(m *Model) { m.MaxCost = "" },
	} {
		m := requestModel(Video, Params{Durations: []int{4}})
		change(&m)
		if body, err := Prepare("/videos", []byte(`{"model":"test-model","prompt":"hello"}`), m); err == nil || body != nil {
			t.Fatal("accepted unpublished or mismatched model")
		}
	}
}

func TestCapabilityExactSubmissionPaths(t *testing.T) {
	for path, capability := range map[string]string{
		"/chat/completions": Text, "/decisions": Decisions, "/systemone": Decisions,
		"/embeddings": Embeddings, "/rerank": Rerank, "/audio/transcriptions": Transcription,
		"/audio/speech": Speech, "/audio/speech/jobs": Speech, "/videos": Video,
		"/images/generations": Image, "/images/jobs": Image,
	} {
		if got := Capability(path); got != capability {
			t.Errorf("Capability(%q) = %q", path, got)
		}
	}
	for _, path := range []string{"", "videos", "/v1/videos", "/Videos", "/videos/", "/videos?id", "/videos/x", "/images/jobs/x", "/responses", "/models"} {
		if got := Capability(path); got != "" {
			t.Errorf("unexpected paid route %q", path)
		}
		if out, err := Prepare(path, []byte(`{"model":"test-model","prompt":"x"}`), requestModel("", Params{})); err == nil || out != nil {
			t.Errorf("accepted unknown route %q", path)
		}
	}
}

func TestPrepareRejectsAmbiguousJSON(t *testing.T) {
	m := requestModel(Image, Params{Inputs: []string{Text, Image}})
	for _, body := range []string{
		"", "null", "[]", "true", "1", `"string"`, "{}",
		`{"model":"test-model","prompt":"x"} {}`,
		`{"model":"test-model","prompt":"x"} false`,
		`{"model":"test-model","prompt":"x"} !`,
		`{"model":"different","model":"test-model","prompt":"x"}`,
		`{"m\u006fdel":"different","model":"test-model","prompt":"x"}`,
		`{"MODEL":"different","model":"test-model","prompt":"x"}`,
		`{"model":"test-model","prompt":"x","prompt":"y"}`,
		`{"model":"test-model","prompt":"x","n":NaN}`,
		`{"model":"test-model","prompt":"x","n":1e999}`,
		`{"model":"test-model","prompt":"\ud800"}`,
		`{"model":"test-model","prompt":"` + string([]byte{0xff}) + `"}`,
		`{"model":"test-model","prompt":"x","input_references":[{"type":"image_url","image_url":{"url":"x","url":"https://cdn.example/p"}}]}`,
	} {
		if out, err := Prepare("/images/generations", []byte(body), m); err != errInvalidRequest || out != nil {
			t.Error("accepted invalid or ambiguous JSON")
		}
	}
	if !validJSON([]byte(`{"x":1}`), 7, 4) || validJSON([]byte(`{"x":1}`), 6, 4) || validJSON([]byte(`{"x":1}`), 7, 3) ||
		validJSON([]byte(strings.Repeat("[", 33)+strings.Repeat("]", 33)), 100, 100) ||
		validJSON([]byte(`{"x":1e999}`), 64, 64) {
		t.Error("JSON structure budgets not enforced")
	}
}

func mediaRequest(t *testing.T, path string, p Params, fields string, wantValid bool) map[string]any {
	t.Helper()
	body := []byte(`{"model":"test-model",` + fields + `}`)
	model := requestModel(Capability(path), p)
	out, err := Prepare(path, body, model)
	if wantValid != (err == nil) || (!wantValid && out != nil) {
		t.Fatalf("unexpected admission for %s fields %.128q (error %v)", path, fields, err)
	}
	if !wantValid {
		return nil
	}
	var obj map[string]any
	if json.Unmarshal(out, &obj) != nil || obj["model"] != model.ID {
		t.Fatal("lost selected model")
	}
	again, err := Prepare(path, out, model)
	if err != nil || !bytes.Equal(out, again) {
		t.Errorf("normalization was not stable for %s", path)
	}
	return obj
}

func TestRequestSpeech(t *testing.T) {
	p := Params{Voices: []string{"voice-1", "voice-2"}, Formats: []string{"wav", "mp3"}, MinSpeed: 0.5, MaxSpeed: 2, MaxInput: 2}
	out := mediaRequest(t, "/audio/speech", p, `"input":"中文"`, true)
	if out["voice"] != "voice-1" || out["response_format"] != "wav" {
		t.Fatal("speech defaults bypassed published options")
	}
	mediaRequest(t, "/audio/speech/jobs", p, `"input":"hi","voice":"voice-2","speed":0.75,"response_format":"mp3","output_delivery":"url"`, true)
	for _, fields := range []string{
		`"input":"abc"`, `"input":" "`, `"input":[]`, `"input":"a","voice":"other"`, `"input":"a","response_format":"pcm"`,
		`"input":"a","speed":2.1`, `"input":"a","speed":0.499`, `"input":"a","speed":"1"`, `"input":"a","speed":null`,
		`"input":"a","stream_format":"sse"`, `"input":"a","output_delivery":"url"`, `"input":"a","input_references":[]`,
		`"input":"a","provider":{}`, `"input":"a","timestamp_granularities":[]`, `"input":"a","callback_url":"x"`,
	} {
		mediaRequest(t, "/audio/speech", p, fields, false)
	}
	mediaRequest(t, "/audio/speech/jobs", p, `"input":"a","output_delivery":"stream"`, false)
	fast := Params{MinSpeed: 1.25, MaxSpeed: 2}
	if out := mediaRequest(t, "/audio/speech", fast, `"input":"a"`, true); out["speed"] != 1.25 {
		t.Error("default speech rate bypassed operator bounds")
	}
	mediaRequest(t, "/audio/speech", Params{}, `"input":"a","voice":"unlisted"`, false)
	mediaRequest(t, "/audio/speech", Params{}, `"input":"a","speed":1`, false)
	mediaRequest(t, "/audio/speech", Params{RequiredInputs: []string{"audio"}}, `"input":"a"`, false)
}

func TestRequestTranscription(t *testing.T) {
	const audio = `"input_audio":{"format":"wav","data":"YWI="}`
	const path = "/audio/transcriptions"
	p := Params{Formats: []string{"wav"}, MaxInput: 2}
	mediaRequest(t, path, p, audio+`,"language":"zh","temperature":1,"prompt":"phrase"`, true)
	for _, fields := range []string{
		`"input_audio":{"format":"wav","data":"YWJj"}`,
		`"input_audio":{"format":"mp3","data":"YWI="}`,
		`"input_audio":{"format":"wav","data":"YWL="}`,
		`"input_audio":{"format":"wav","data":""}`,
		`"input_audio":{"format":"wav","data":"Y\r\nWI="}`,
		`"input_audio":{"format":"wav","data":"data:audio/wav;base64,YWI="}`,
		`"input_audio":{"format":"wav","data":"YWI=","url":"x"}`, `"input_audio":{"url":"x"}`,
		audio + `,"language":"zh-CN"`, audio + `,"temperature":-1`, audio + `,"response_format":"text"`,
	} {
		mediaRequest(t, path, p, fields, false)
	}
	mediaRequest(t, path, Params{Inputs: []string{Text}}, audio, false)
}

func TestRequestReferenceURL(t *testing.T) {
	for _, s := range []string{"https://media.example/signed?x=a%26b", "https://media.example:443/clip"} {
		if !mediaURL(s, Video) {
			t.Error("rejected valid HTTPS URL")
		}
	}
	for _, s := range []string{
		"http://media.example/p", "https://localhost/x", "https://test.localhost/", "https://a.internal/x",
		"https://127.1/x", "https://127.0.0.1/x", "https://[::1]/x", "https://0x7f000001/x", "https://127.0.0.1./x",
		"https://a@media.example/p", "https://media.example:8080/p", "https://media.example/#p",
		"https://media.example/?x=%ZZ", "https://host.corp/file",
		"https://media.example/a b", "https://media.example\\x", "https://media.example/" + strings.Repeat("x", 4096),
		"data:video/mp4;base64,YQ==", "data:audio/wav;base64,YQ==", "data:image/png;base64,YQ==",
	} {
		if mediaURL(s, Video) || mediaURL(s, Image) || mediaURL(s, "audio") {
			t.Error("unexpected media URL admission")
		}
	}
}
