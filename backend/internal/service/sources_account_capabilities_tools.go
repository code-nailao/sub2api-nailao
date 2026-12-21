package service

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"regexp"
	"slices"
	"time"

	"github.com/tidwall/gjson"
)

// This private transition is never a report verdict. It authorizes the next
// distinct turn only after a complete, unambiguous tool call.
const capabilityContinue = "continue_with_receipt"

var capabilityItemID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

func capabilityFields(item gjson.Result, allowed ...string) bool {
	if !item.IsObject() {
		return false
	}
	ok := true
	item.ForEach(func(key, _ gjson.Result) bool {
		ok = slices.Contains(allowed, key.Str)
		return ok
	})
	return ok
}

// Deliberately narrower than gateway replay. No opaque arguments, links,
// file references, server execution or arbitrary time ranges are accepted.
func (q capabilityChallenge) validCall(call gjson.Result) bool {
	if !capabilityItemID.MatchString(call.Get("call_id").Str) {
		return false
	}
	if id := call.Get("id"); id.Exists() && !capabilityItemID.MatchString(id.Str) {
		return false
	}
	switch call.Get("type").Str {
	case "clock_call":
		return (q.kind == "clock" || q.kind == "clock_call") && capabilityFields(call, "type", "id", "call_id", "status")
	case "video_metadata_call", "video_read_call":
		if q.videoID == "" || call.Get("video_id").Str != q.videoID {
			return false
		}
		// The only possible source for this exact ID is our own client clip.
		if execution := call.Get("execution"); execution.Str != "client" && (execution.Exists() || q.kind == "video_read_call") {
			return false
		}
	default:
		return false
	}
	if call.Get("type").Str == "video_metadata_call" {
		return q.stage == "" && capabilityFields(call, "type", "id", "call_id", "status", "execution", "video_id")
	}
	if !capabilityFields(call, "type", "id", "call_id", "status", "execution", "video_id", "start_seconds", "end_seconds", "modalities", "frames", "compression") ||
		call.Get("start_seconds").Type != gjson.Number || call.Get("start_seconds").Float() != 0 ||
		call.Get("end_seconds").Type != gjson.Number || call.Get("end_seconds").Float() != 1 {
		return false
	}
	if value := call.Get("compression"); value.Exists() && (value.Type != gjson.Number || value.Float() < 0 || value.Float() > 1) {
		return false
	}
	if frames := call.Get("frames"); frames.Exists() {
		fps := frames.Get("fps")
		if !capabilityFields(frames, "fps") || fps.Type != gjson.Number || fps.Float() <= 0 || fps.Float() > 60 || (q.kind != "video_read_call" && fps.Float() != 4) {
			return false
		}
	}
	modes := call.Get("modalities")
	if !modes.IsArray() || !modes.Get(`#(=="frames")`).Exists() {
		return false
	}
	withAudio := modes.Get("#").Int() == 2 && modes.Get(`#(=="audio")`).Exists()
	return (modes.Get("#").Int() == 1 && q.kind != "video_audio") || (withAudio && q.kind != "video")
}

func (q *capabilityChallenge) toolReceipt(call gjson.Result) string {
	if !q.validCall(call) {
		return "wrong_answer"
	}
	// Rebuild history solely from the server's question, validated native
	// calls and our own results. Never append the upstream response verbatim.
	var payload map[string]any
	if json.Unmarshal(q.body, &payload) != nil {
		return "unknown"
	}
	input, ok := payload["input"].([]any)
	if !ok {
		return "unknown"
	}
	for _, previous := range gjson.GetBytes(q.body, "input").Array() {
		if previous.Get("call_id").Str == call.Get("call_id").Str ||
			(call.Get("id").Exists() && previous.Get("id").Str == call.Get("id").Str) {
			return "unknown"
		}
	}
	kind := call.Get("type").Str
	replay := map[string]any{"type": kind, "call_id": call.Get("call_id").Str}
	for _, field := range []string{"id", "status", "start_seconds", "end_seconds", "modalities", "frames", "compression"} {
		if v := call.Get(field); v.Exists() {
			replay[field] = v.Value()
		}
	}
	receipt := map[string]any{"type": kind + "_output", "call_id": call.Get("call_id").Str}
	if q.videoID != "" {
		replay["video_id"], replay["execution"], receipt["execution"] = q.videoID, "client", "client"
	}
	switch kind {
	case "clock_call":
		var seed [4]byte
		_, _ = rand.Read(seed[:])
		reading := time.Date(2000, 1, 1, 0, 0, int(binary.BigEndian.Uint32(seed[:])%86400), 0, time.UTC)
		receipt["output"] = reading.Format(time.RFC3339)
		q.answer, q.stage = reading.Format("150405"), "client_clock"
	case "video_metadata_call":
		receipt["output"] = map[string]any{"width": 64, "height": 64, "duration_seconds": 1, "source_fps": 4, "has_audio": q.kind == "video_audio"}
		q.stage = "metadata"
	case "video_read_call":
		var frames []any
		for i := range 4 {
			img, code := capabilityImage(1)
			frames = append(frames, map[string]any{"timestamp_seconds": (float64(i) + 0.5) / 4, "image_url": img})
			q.answer += code
		}
		output := map[string]any{"frames": frames}
		if q.kind == "video_audio" {
			data, code := capabilityAudio("wav", 4)
			output["audio"] = map[string]any{"start_seconds": 0, "audio_url": "data:audio/wav;base64," + data}
			q.answer += "-" + code
		}
		receipt["output"], receipt["status"] = output, "completed"
		q.stage = "frames"
	default:
		return "unknown"
	}
	payload["input"] = append(input, replay, receipt)
	body, err := json.Marshal(payload)
	if err != nil {
		return "unknown"
	}
	q.body = body
	return capabilityContinue
}

// Hosted clocks may return the call, result and answer in a single response.
// A time guessed from the prompt, a stale clock or an unrelated result is not evidence.
func (q *capabilityChallenge) hostedClock(call, output gjson.Result) bool {
	if !q.validCall(call) || output.Get("type").Str != "clock_call_output" ||
		!capabilityFields(output, "type", "id", "call_id", "status", "output") || output.Get("call_id").Str != call.Get("call_id").Str {
		return false
	}
	reading, err := time.Parse(time.RFC3339, output.Get("output").Str)
	if err != nil || time.Since(reading).Abs() > 2*time.Minute {
		return false
	}
	q.answer, q.stage = reading.UTC().Format("150405"), "hosted_clock"
	return true
}

// A correct short answer alone can also come from an ordinary fixed-effort
// turn. Require the native activation item, not a request/config echo.
func (q capabilityChallenge) activated(items []gjson.Result) bool {
	if len(items) < 1 || len(items) > 2 || !sourcesVerifyAstraStreamID(q.model, q.body) ||
		items[0].Get("type").Str != "reasoning_deadline" || items[0].Get("reason").Str != "activated" {
		return false
	}
	deadline, err := time.Parse(time.RFC3339, items[0].Get("deadline").Str)
	remaining := time.Until(deadline)
	const skew = 2 * time.Minute
	if err != nil || remaining <= 0 || remaining > sourcesAstraWaitLimit+skew ||
		q.kind == "persistent" && remaining < sourcesAstraWaitLimit-skew {
		return false
	}
	if len(items) == 2 {
		now, err := time.Parse(time.RFC3339, items[1].Get("current_time").Str)
		if err != nil || items[1].Get("type").Str != "current_time_reminder" || time.Since(now).Abs() > skew || !now.Before(deadline) {
			return false
		}
	}
	return true
}
