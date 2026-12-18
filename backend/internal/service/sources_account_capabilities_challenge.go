package service

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
)

// Only the server supplies content. Answers are independent for the two parts
// of a mixed challenge and are never sent as instructions or retained.
type capabilityChallenge struct {
	kind, protocol, model string
	answer, videoID       string
	body                  []byte
}

func newCapabilityChallenge(model, protocol, kind string) capabilityChallenge {
	q := capabilityChallenge{kind: kind, protocol: protocol, model: model}
	chat := protocol == APIProtocolChatCompletions
	payload := map[string]any{"model": model, "stream": true, "store": false}
	var parts []map[string]any
	var prompt string
	switch kind {
	case "clock_call":
		prompt = "Call the clock tool once for the current time. Do not answer in text."
		payload["tools"] = []any{map[string]string{"type": "clock"}}
	case "video_read_call":
		q.videoID = "clip_" + rand.Text()
		parts = append(parts, map[string]any{"type": "input_video_reference", "execution": "client", "video_id": q.videoID})
		payload["tools"] = []any{map[string]string{"type": "video_read", "execution": "client"}}
		prompt = "Use video_read once to request frames from the first second of the given client video. Do not answer in text."
	default:
		if kind == "image" || kind == "image_wav" {
			img, answer := capabilityImage()
			q.answer = answer
			prompt = "Read the four colored tiles left to right. Use R for red, G for green, B for blue, Y for yellow. Colors may repeat. "
			if chat {
				parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]string{"url": img, "detail": "low"}})
			} else {
				parts = append(parts, map[string]any{"type": "input_image", "image_url": img, "detail": "low"})
			}
		}
		if kind == "audio_wav" || kind == "audio_pcm" || kind == "image_wav" {
			pcm := kind == "audio_pcm"
			data, answer := capabilityAudio(pcm)
			if kind == "image_wav" {
				q.answer += "-"
				prompt += "After the color letters put one hyphen, then the audio letters. "
			}
			q.answer += answer
			prompt += "Classify the six tones in order. Use L for low (350 Hz), H for high (1400 Hz). "
			part := map[string]any{"type": "input_audio"}
			switch {
			case chat:
				part["input_audio"] = map[string]string{"format": "wav", "data": data}
			case pcm:
				part["audio_url"] = "data:audio/pcm;base64," + data
				part["format"] = map[string]any{"type": "audio/pcm", "sample_rate": capabilitySampleRate}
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

func capabilityImage() (string, string) {
	palette := []color.RGBA{{255, 0, 0, 255}, {0, 210, 0, 255}, {0, 0, 255, 255}, {255, 255, 0, 255}}
	img := image.NewRGBA(image.Rect(0, 0, 256, 64))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	var code [4]byte
	_, _ = rand.Read(code[:])
	for i, b := range code {
		k := b & 3
		code[i] = "RGBY"[k]
		draw.Draw(img, image.Rect(i*64+4, 4, i*64+60, 60), image.NewUniform(palette[k]), image.Point{}, draw.Src)
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), string(code[:])
}

const capabilitySampleRate = 16000

func capabilityAudio(rawPCM bool) (string, string) {
	const slot = capabilitySampleRate / 4
	var code [6]byte
	_, _ = rand.Read(code[:])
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
	if rawPCM {
		wav = samples
	}
	return base64.StdEncoding.EncodeToString(wav), string(code[:])
}
