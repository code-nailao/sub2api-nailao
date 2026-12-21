//go:build unit

package service

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"image/png"
	"os/exec"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func capabilityFrame(data string) string { return "data: " + data + "\n\n" }
func capabilityTerminal(output string) string {
	return capabilityFrame(`{"type":"response.completed","response":{"id":"resp_mock","status":"completed","output":[` + output + `]}}`)
}
func capabilityText(text string) string {
	return capabilityTerminal(fmt.Sprintf(`{"role":"assistant","type":"message","content":[{"type":"output_text","text":%q}]}`, text))
}

func TestAccountCapabilityResponsesEvidence(t *testing.T) {
	q := capabilityChallenge{kind: "image", protocol: APIProtocolResponses, model: "mock", answer: "BBYR"}
	ok := capabilityText(q.answer)
	delta := capabilityFrame(`{"type":"response.output_text.delta","delta":"BBYR"}`)
	failed := capabilityFrame(`{"type":"response.failed","response":{"status":"failed"}}`)
	for _, tc := range []struct{ name, body, want string }{
		{"exact", ok, "passed"},
		{"full stream", "event: response.output_text.delta\r\n" + delta + ok + capabilityFrame("[DONE]"), "passed"},
		{"incorrect", capabilityText("BBYG"), "wrong_answer"},
		{"partial match", capabilityText("BBYR or BBBB"), "wrong_answer"},
		{"empty", "{}", "unknown"},
		{"embedded JSON failure", `{"error":{"message":"upstream error"}}`, "error"},
		{"empty event", capabilityFrame("{}"), "unknown"},
		{"no output", capabilityTerminal(""), "unknown"},
		{"empty answer", capabilityText("  "), "unknown"},
		{"no terminal", delta + capabilityFrame("[DONE]"), "unknown"},
		{"terminal only by type", capabilityFrame(`{"type":"response.completed"}`), "unknown"},
		{"missing status", strings.Replace(ok, `"status":"completed",`, "", 1), "unknown"},
		{"missing role", strings.Replace(ok, `"role":"assistant",`, "", 1), "unknown"},
		{"failed after answer", delta + failed, "error"},
		{"late failure", ok + failed, "error"},
		{"incomplete", strings.Replace(ok, `"status":"completed"`, `"status":"incomplete"`, 1), "unknown"},
		{"error embedded", strings.Replace(ok, `"status":`, `"error":{"code":"failed"},"status":`, 1), "error"},
		{"not our model", strings.Replace(ok, `"status":`, `"model":"other","status":`, 1), "unknown"},
		{"event contradicts type", "event: response.failed\n" + ok, "unknown"},
		{"refusal", strings.Replace(ok, "output_text", "refusal", 1), "unknown"},
		{"refusal mixed with text", strings.Replace(ok, `"text":`, `"refusal":"declined","text":`, 1), "unknown"},
		{"content error", strings.Replace(ok, `"text":`, `"error":"failed","text":`, 1), "unknown"},
		{"conflicting initial part", capabilityFrame(`{"type":"response.content_part.added","part":{"type":"output_text","text":"other"}}`) + ok, "unknown"},
		{"wrong id", capabilityFrame(`{"type":"response.created","response":{"id":"resp_other","status":"in_progress"}}`) + ok, "unknown"},
		{"bad delta", strings.Replace(delta, q.answer, "BBBB", 1) + ok, "unknown"},
		{"duplicate status", strings.Replace(ok, `"status":`, `"status":"completed","status":`, 1), "unknown"},
		{"two answers", ok + ok, "unknown"},
		{"truncated", ok + `data: {"type":`, "unknown"},
		{"non stream", strings.TrimPrefix(ok, "data: "), "unknown"},
		{"invalid UTF-8", ok + "\xff", "unknown"},
		{"done before answer", capabilityFrame("[DONE]") + ok, "unknown"},
		{"empty error event", ok + "event: error\n\n", "unknown"},
		{"dangling event", ok + "event: response.failed", "unknown"},
		{"failed item", strings.Replace(ok, `"role":`, `"error":"failed","role":`, 1), "unknown"},
		{"part contradicts terminal", capabilityFrame(`{"type":"response.content_part.done","part":{"type":"output_text","text":"other"}}`) + ok, "unknown"},
		{"item contradicts terminal", capabilityFrame(`{"type":"response.output_item.done","item":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"other"}]}}`) + ok, "unknown"},
		{"matching item", capabilityFrame(`{"type":"response.output_item.done","item":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"BBYR"}]}}`) + ok, "passed"},
	} {
		t.Run(tc.name, func(t *testing.T) { require.Equal(t, tc.want, q.grade(200, []byte(tc.body))) })
	}
}

func TestAccountCapabilityChatEvidence(t *testing.T) {
	q := capabilityChallenge{kind: "image", protocol: APIProtocolChatCompletions, model: "mock", answer: "BGYR"}
	chunk := capabilityFrame(`{"choices":[{"index":0,"delta":{"content":"BGYR"},"finish_reason":null}]}`)
	end := capabilityFrame(`{"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`)
	done := capabilityFrame("[DONE]")
	for _, tc := range []struct{ name, body, want string }{
		{"full", chunk + end + done, "passed"},
		{"usage after stop", chunk + end + capabilityFrame(`{"choices":[],"usage":{"completion_tokens":3}}`) + done, "passed"},
		{"wrong answer", strings.Replace(chunk, q.answer, "OK", 1) + end + done, "wrong_answer"},
		{"empty", end + done, "unknown"},
		{"missing stop", chunk + done, "unknown"},
		{"missing done", chunk + end, "unknown"},
		{"missing choice", capabilityFrame("{}") + chunk + end + done, "unknown"},
		{"wrong choice", strings.Replace(chunk, "index\":0", "index\":1", 1) + end + done, "unknown"},
		{"length", chunk + strings.Replace(end, "stop", "length", 1) + done, "unknown"},
		{"refused", strings.Replace(chunk, `"content"`, `"refusal":"no","content"`, 1) + end + done, "unknown"},
		{"late failure", chunk + end + capabilityFrame(`{"error":{"message":"not available"}}`) + done, "error"},
		{"late output", chunk + end + chunk + done, "unknown"},
		{"other protocol", capabilityText(q.answer) + done, "unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) { require.Equal(t, tc.want, q.grade(200, []byte(tc.body))) })
	}
}

func TestAccountCapabilityRejectsOnlyMatchingValidationErrors(t *testing.T) {
	for _, proto := range []string{APIProtocolChatCompletions, APIProtocolResponses} {
		q := newCapabilityChallenge("mock", proto, "audio_wav")
		param := "input[0].content[0].type"
		if proto == APIProtocolChatCompletions {
			param = "messages[0].content[0].type"
		}
		reject := fmt.Sprintf(`{"error":{"type":"invalid_request_error","message":"Unsupported content type: input_audio","param":%q}}`, param)
		require.Equal(t, "rejected", q.grade(400, []byte(reject)))
		mp3 := newCapabilityChallenge("mock", proto, "audio_mp3")
		require.Equal(t, "rejected", mp3.grade(400, []byte(reject)))
		for _, b := range []string{
			`{"error":{"type":"invalid_request_error","message":"bad audio"}}`,
			strings.Replace(reject, "[0].type", "[1].type", 1),
			strings.Replace(reject, "input_audio", "clock", 1),
			strings.Replace(reject, `"error":`, `"usage":{},"error":`, 1),
			strings.Replace(reject, `"type":`, `"code":"policy","type":`, 1),
			reject + "{}",
		} {
			require.Equal(t, "error", q.grade(400, []byte(b)))
		}
		require.Equal(t, "error", q.grade(429, []byte(reject)))
		require.Equal(t, "unknown", q.grade(408, []byte(reject)))
		require.Equal(t, "unknown", q.grade(502, []byte(reject)))
		require.Equal(t, "error", q.grade(200, []byte(capabilityFrame(reject))))
		img := newCapabilityChallenge("mock", proto, "image")
		require.Equal(t, "error", img.grade(400, []byte(reject)))
		require.Equal(t, "rejected", img.grade(400, []byte(`{"error":{"type":"invalid_request_error","message":"This model does not support image input."}}`)))
	}
}

func TestAccountCapabilityToolCallEvidence(t *testing.T) {
	clock := newCapabilityChallenge("mock", APIProtocolResponses, "clock_call")
	require.Equal(t, "clock", gjson.GetBytes(clock.body, "tools.0.type").Str)
	require.Equal(t, "unknown", clock.grade(200, []byte(capabilityFrame(`{"type":"response.output_item.done","item":{"type":"clock_call","call_id":"call_other"}}`)+capabilityTerminal(`{"type":"clock_call","call_id":"call_time"}`))))
	require.Equal(t, "passed", clock.grade(200, []byte(capabilityTerminal(`{"type":"clock_call","call_id":"call_time"}`))))
	require.Equal(t, "wrong_answer", clock.grade(200, []byte(capabilityText("The time is noon"))))
	require.Equal(t, "wrong_answer", clock.grade(200, []byte(capabilityTerminal(`{"type":"clock_call","id":"missing-call-id"}`))))
	require.Equal(t, "rejected", clock.grade(400, []byte(`{"error":{"type":"invalid_request_error","message":"Unsupported tool type: clock"}}`)))
	video := newCapabilityChallenge("mock", APIProtocolResponses, "video_read_call")
	require.Equal(t, video.videoID, gjson.GetBytes(video.body, "input.0.content.0.video_id").Str)
	require.Equal(t, "client", gjson.GetBytes(video.body, "tools.0.execution").Str)
	call := fmt.Sprintf(`{"type":"video_read_call","execution":"client","call_id":"call_read","video_id":%q,"start_seconds":0,"end_seconds":1,"modalities":["frames"]}`, video.videoID)
	require.Equal(t, "passed", video.grade(200, []byte(capabilityTerminal(call))))
	for _, field := range []string{"client", video.videoID, "frames", "video_read_call", "start_seconds", "end_seconds"} {
		require.Equal(t, "wrong_answer", video.grade(200, []byte(capabilityTerminal(strings.Replace(call, field, "other", 1)))))
	}
}

// Read the pixels and sample crossings independently of the challenge's answer.
func readCapabilityImage(t *testing.T, src string, tiles int) string {
	t.Helper()
	require.True(t, strings.HasPrefix(src, "data:image/png;base64,"))
	data, err := base64.StdEncoding.DecodeString(strings.Split(src, ",")[1])
	require.NoError(t, err)
	img, err := png.Decode(bytes.NewReader(data))
	require.NoError(t, err)
	require.Equal(t, tiles*64, img.Bounds().Dx())
	require.Equal(t, 64, img.Bounds().Dy())
	code := ""
	for x := 32; x < tiles*64; x += 64 {
		r, g, b, _ := img.At(x, 32).RGBA()
		switch {
		case r > 0 && g > 0:
			code += "Y"
		case r > 0:
			code += "R"
		case g > 0:
			code += "G"
		case b > 0:
			code += "B"
		default:
			t.Fatal("blank tile")
		}
	}
	return code
}

func readCapabilityPCM(t *testing.T, encoded string, raw bool, tones int) string {
	t.Helper()
	data, err := base64.StdEncoding.DecodeString(encoded)
	require.NoError(t, err)
	if !raw {
		require.Equal(t, "RIFF", string(data[:4]))
		require.Equal(t, uint32(16000), binary.LittleEndian.Uint32(data[24:]))
		require.Equal(t, uint32(len(data)-44), binary.LittleEndian.Uint32(data[40:]))
		data = data[44:]
	}
	require.Len(t, data, tones*8000)
	code := ""
	for offset := 0; offset < len(data); offset += 8000 {
		crossings := 0
		for j := offset + 2; j < offset+8000; j += 2 {
			if int16(binary.LittleEndian.Uint16(data[j-2:])) <= 0 && int16(binary.LittleEndian.Uint16(data[j:])) > 0 {
				crossings++
			}
		}
		switch {
		case crossings == 53:
			code += "L"
		case crossings == 210:
			code += "H"
		default:
			t.Fatalf("unexpected pitch, crossings=%d", crossings)
		}
	}
	return code
}

func TestAccountCapabilitySyntheticMedia(t *testing.T) {
	for _, protocol := range []string{APIProtocolResponses, APIProtocolChatCompletions} {
		for _, kind := range []string{"image", "audio_wav", "audio_pcm", "image_wav"} {
			if protocol == APIProtocolChatCompletions && kind == "audio_pcm" {
				continue
			}
			t.Run(protocol+"/"+kind, func(t *testing.T) {
				q := newCapabilityChallenge("mock", protocol, kind)
				root := gjson.ParseBytes(q.body)
				require.True(t, root.Get("stream").Bool())
				require.Equal(t, "false", root.Get("store").Raw)
				require.False(t, root.Get("tools").Exists())
				parts := root.Get("input.0.content")
				if protocol == APIProtocolChatCompletions {
					parts = root.Get("messages.0.content")
					require.Equal(t, int64(96), root.Get("max_completion_tokens").Int())
				} else {
					require.Equal(t, int64(96), root.Get("max_output_tokens").Int())
					info, err := apicompat.InspectResponsesInputAudio(q.body)
					require.NoError(t, err)
					require.Equal(t, kind != "image", info.HasAudio)
					require.Equal(t, kind == "audio_pcm", info.RequiresResponses)
				}
				var answers []string
				for _, part := range parts.Array() {
					switch part.Get("type").Str {
					case "input_image", "image_url":
						src := part.Get("image_url").Str + part.Get("image_url.url").Str
						answers = append(answers, readCapabilityImage(t, src, 4))
					case "input_audio":
						_, encoded, ok := strings.Cut(part.Get("audio_url").Str, ",")
						if !ok {
							require.Equal(t, "wav", part.Get("input_audio.format").Str)
							encoded = part.Get("input_audio.data").Str
						}
						answers = append(answers, readCapabilityPCM(t, encoded, kind == "audio_pcm", 6))
					case "input_text", "text":
						require.NotContains(t, part.Get("text").Str, q.answer)
					default:
						t.Fatal("unexpected input part")
					}
				}
				require.NotEmpty(t, answers)
				require.Equal(t, q.answer, strings.Join(answers, "-"))
				if kind == "image_wav" {
					require.Len(t, answers, 2)
					for _, partial := range answers {
						require.Equal(t, "wrong_answer", q.score(partial))
					}
				}
			})
		}
	}
}

func TestAccountCapabilityMP3(t *testing.T) {
	for _, protocol := range []string{APIProtocolChatCompletions, APIProtocolResponses} {
		q := newCapabilityChallenge("mock", protocol, "audio_mp3")
		root := gjson.ParseBytes(q.body)
		var encoded string
		if protocol == APIProtocolChatCompletions {
			audio := root.Get("messages.0.content.0")
			require.Equal(t, "input_audio", audio.Get("type").Str)
			require.Equal(t, "mp3", audio.Get("input_audio.format").Str)
			encoded = audio.Get("input_audio.data").Str
		} else {
			info, err := apicompat.InspectResponsesInputAudio(q.body)
			require.NoError(t, err)
			require.True(t, info.HasAudio)
			require.False(t, info.RequiresResponses)
			url := root.Get("input.0.content.0.audio_url").Str
			var ok bool
			encoded, ok = strings.CutPrefix(url, "data:audio/mpeg;base64,")
			require.True(t, ok)
		}
		data, err := base64.StdEncoding.DecodeString(encoded)
		require.NoError(t, err)
		require.Regexp(t, "^[LH]{6}$", q.answer)
		const burstBytes = 7 * 144
		require.Len(t, data, 6*burstBytes)
		require.NotEqual(t, capabilityLowMP3, capabilityHighMP3)
		for i, code := range q.answer {
			expected := capabilityLowMP3
			if code == 'H' {
				expected = capabilityHighMP3
			}
			require.Equal(t, expected, data[i*burstBytes:(i+1)*burstBytes])
		}
		answer := func(text string) []byte {
			if protocol == APIProtocolChatCompletions {
				return []byte(capabilityFrame(fmt.Sprintf(`{"choices":[{"index":0,"delta":{"content":%q},"finish_reason":"stop"}]}`, text)) + capabilityFrame("[DONE]"))
			}
			return []byte(capabilityText(text))
		}
		require.Equal(t, "passed", q.grade(200, answer(q.answer)))
		require.Equal(t, "wrong_answer", q.grade(200, answer(q.answer[:5])))
		for i := 0; i < len(data); i += 144 {
			// MPEG-2 Layer III, 32 kb/s, 16 kHz, mono; no references to earlier frames.
			require.Equal(t, []byte{0xff, 0xf3, 0x48, 0xc4, 0}, data[i:i+5])
		}
		t.Run(protocol+"/decoded", func(t *testing.T) {
			if _, err := exec.LookPath("ffmpeg"); err != nil {
				t.Skip("ffmpeg unavailable for independent pitch verification")
			}
			cmd := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error", "-f", "mp3", "-i", "pipe:0", "-f", "s16le", "pipe:1")
			cmd.Stdin = bytes.NewReader(data)
			pcm, err := cmd.Output()
			require.NoError(t, err)
			const slot = 7 * 576
			require.Len(t, pcm, 6*slot*2)
			var tones strings.Builder
			for i := range 6 {
				// Count positive crossings in the middle 125 ms, excluding encoder delay and silence.
				crossings := 0
				for j := i*slot + 1301; j < i*slot+3300; j++ {
					if int16(binary.LittleEndian.Uint16(pcm[2*j-2:])) <= 0 && int16(binary.LittleEndian.Uint16(pcm[2*j:])) > 0 {
						crossings++
					}
				}
				switch {
				case crossings >= 43 && crossings <= 44:
					tones.WriteByte('L')
				case crossings >= 174 && crossings <= 175:
					tones.WriteByte('H')
				default:
					t.Fatalf("unexpected pitch, crossings=%d", crossings)
				}
			}
			require.Equal(t, q.answer, tones.String())
		})
	}
}
