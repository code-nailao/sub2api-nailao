package service

import (
	"bytes"
	"crypto/rand"
	_ "embed"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"slices"
	"strings"
)

// Only the server supplies content. Answers are independent for the two parts
// of a mixed challenge and are never sent as instructions or retained.
type capabilityChallenge struct {
	kind, protocol, model string
	answer, videoID       string
	stage                 string
	body                  []byte
}

func newCapabilityChallenge(model, protocol, kind string) capabilityChallenge {
	q := capabilityChallenge{kind: kind, protocol: protocol, model: model}
	chat := protocol == APIProtocolChatCompletions
	payload := map[string]any{"model": model, "stream": true, "store": false}
	var parts []map[string]any
	var prompt string
	switch kind {
	case "health":
		q.answer = rand.Text()[:6]
		prompt = "Repeat this code exactly, with no other text: " + q.answer
	case "clock_call", "clock":
		prompt = "Call the clock tool once for the current time. Do not answer in text."
		if kind == "clock" {
			prompt = "Call the clock once. From its result, reply with only the UTC time as six digits HHMMSS (24-hour clock, include leading zeros)."
		}
		payload["tools"] = []any{map[string]string{"type": "clock"}}
	case "video_read_call", "video", "video_audio":
		q.videoID = "clip_" + rand.Text()
		parts = append(parts, map[string]any{"type": "input_video_reference", "execution": "client", "video_id": q.videoID})
		payload["tools"] = []any{map[string]string{"type": "video_read", "execution": "client"}}
		prompt = "Use video_read once to request frames from the first second of the given client video. Do not answer in text."
		if kind != "video_read_call" {
			prompt = "Read the given one-second client clip with video_read (0 to 1 seconds, frames at 4 fps"
			if kind == "video_audio" {
				prompt += " and audio"
			}
			prompt += "). Give the four frame colors in time order: R red, G green, B blue, Y yellow. Colors may repeat. "
			if kind == "video_audio" {
				prompt += "Append a hyphen and the four audio tones in order: L low (350 Hz), H high (1400 Hz). "
			}
			prompt += "Reply with only the code."
		}
	case "persistent", "persistent_disabled":
		if kind == "persistent" {
			payload["reasoning"] = map[string]any{"experimental": map[string]any{"persistent": map[string]string{"deadline": "24h"}}}
			payload["tools"] = []any{map[string]string{"type": "clock"}}
		} else {
			payload["reasoning"] = map[string]string{"effort": "disabled"}
		}
		// Short activation check, not a request to wait or run in the background.
		var digits [6]byte
		_, _ = rand.Read(digits[:])
		for i := range digits {
			digits[i] = '0' + digits[i]%10
		}
		if digits[0] == digits[5] {
			digits[5] = '0' + (digits[5]-'0'+1)%10
		}
		prompt = "Reverse these six digits, preserving zeros. Reply immediately with only the reversed digits. Do not use tools. Digits: " + string(digits[:])
		slices.Reverse(digits[:])
		q.answer = string(digits[:])
	default:
		if kind == "image" || kind == "image_wav" {
			img, answer := capabilityImage(4)
			q.answer = answer
			prompt = "Read the four colored tiles left to right. Use R for red, G for green, B for blue, Y for yellow. Colors may repeat. "
			if chat {
				parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]string{"url": img, "detail": "low"}})
			} else {
				parts = append(parts, map[string]any{"type": "input_image", "image_url": img, "detail": "low"})
			}
		}
		if kind == "audio_wav" || kind == "audio_pcm" || kind == "audio_mp3" || kind == "image_wav" {
			format := strings.TrimPrefix(kind, "audio_")
			if kind == "image_wav" {
				format = "wav"
				q.answer += "-"
				prompt += "After the color letters put one hyphen, then the audio letters. "
			}
			data, answer := capabilityAudio(format, 6)
			q.answer += answer
			prompt += "Classify the six tones in order. Use L for low (350 Hz), H for high (1400 Hz). "
			part := map[string]any{"type": "input_audio"}
			switch {
			case chat:
				part["input_audio"] = map[string]string{"format": format, "data": data}
			case format == "pcm":
				part["audio_url"] = "data:audio/pcm;base64," + data
				part["format"] = map[string]any{"type": "audio/pcm", "sample_rate": capabilitySampleRate}
			case format == "mp3":
				part["audio_url"] = "data:audio/mpeg;base64," + data
			default:
				part["audio_url"] = "data:audio/wav;base64," + data
			}
			parts = append(parts, part)
		}
		prompt += "Reply with only the code, without spaces or extra punctuation."
	}
	field, textType := "input", "input_text"
	if chat {
		field, textType = "messages", "text"
		payload["max_completion_tokens"] = 96
	} else {
		payload["max_output_tokens"] = 96
	}
	parts = append(parts, map[string]any{"type": textType, "text": prompt})
	payload[field] = []any{map[string]any{"role": "user", "content": parts}}
	q.body, _ = json.Marshal(payload)
	return q
}

func capabilityImage(tiles int) (string, string) {
	palette := []color.RGBA{{255, 0, 0, 255}, {0, 210, 0, 255}, {0, 0, 255, 255}, {255, 255, 0, 255}}
	img := image.NewRGBA(image.Rect(0, 0, 64*tiles, 64))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	code := make([]byte, tiles)
	_, _ = rand.Read(code)
	for i, b := range code {
		k := b & 3
		code[i] = "RGBY"[k]
		draw.Draw(img, image.Rect(i*64+4, 4, i*64+60, 60), image.NewUniform(palette[k]), image.Point{}, draw.Src)
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), string(code)
}

const capabilitySampleRate = 16000

// Two synthetic sine bursts, each seven independent MPEG-2 Layer III frames
// without tags, seek tables or a bit reservoir. No runtime files or encoder.
//
//go:embed sources_account_capabilities/350.mp3
var capabilityLowMP3 []byte

//go:embed sources_account_capabilities/1400.mp3
var capabilityHighMP3 []byte

func capabilityAudio(format string, tones int) (string, string) {
	const slot = capabilitySampleRate / 4
	code := make([]byte, tones)
	_, _ = rand.Read(code)
	if format == "mp3" {
		var clip bytes.Buffer
		for i, b := range code {
			_, _ = clip.Write([...][]byte{capabilityLowMP3, capabilityHighMP3}[b&1])
			code[i] = "LH"[b&1]
		}
		return base64.StdEncoding.EncodeToString(clip.Bytes()), string(code)
	}
	wav := silentMonoPCM16WAV(capabilitySampleRate, len(code)*slot)
	samples := wav[44:]
	for i, b := range code {
		freq := [...]float64{350, 1400}[b&1]
		code[i] = "LH"[b&1]
		for j := 0; j < slot*3/5; j++ {
			sample := int16(14000 * math.Sin(2*math.Pi*freq*float64(j)/capabilitySampleRate))
			binary.LittleEndian.PutUint16(samples[2*(i*slot+j):], uint16(sample))
		}
	}
	if format == "pcm" {
		wav = samples
	}
	return base64.StdEncoding.EncodeToString(wav), string(code)
}
