package apicompat

import (
	"bytes"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unsafe"

	"github.com/tidwall/gjson"
)

// ErrInvalidInputAudio means changing accounts cannot fix the request.
var ErrInvalidInputAudio = errors.New("invalid input_audio")

// ErrInputAudioRequiresResponses means a valid Responses audio input cannot
// be sent through Chat Completions without dropping or changing its content.
var ErrInputAudioRequiresResponses = errors.New("input_audio requires a compatible Responses upstream")

// The Responses audio_url limit includes the data URL header and base64 text.
const maxInlineAudioURLBytes = 50 << 20

// ResponsesInputAudioInfo describes native audio requirements before routing.
type ResponsesInputAudioInfo struct {
	HasAudio          bool
	RequiresResponses bool
	HasFileReference  bool
}

// InspectChatInputAudio validates the audio parts of a syntactically valid Chat
// request body. It does not interpret audio-looking JSON inside text.
func InspectChatInputAudio(body []byte) (bool, error) {
	if !mayContainInputAudio(body) {
		return false, nil
	}
	var found bool
	var err error
	audioJSONView(body).Get("messages").ForEach(func(_, msg gjson.Result) bool {
		var hasAudio bool
		hasAudio, err = inspectChatAudioContent(msg.Get("content"), msg.Get("role").String())
		found = found || hasAudio
		return err == nil
	})
	return found, err
}

func inspectChatAudioContent(content gjson.Result, role string) (bool, error) {
	var found bool
	err := visitAudioParts(content, true, func(part gjson.Result) error {
		found = true
		if role != "user" || !content.IsArray() {
			return invalidInputAudio("Chat audio must be a part of a user message content array")
		}
		fields, err := readAudioFields(part, "type", "input_audio", "prompt_cache_breakpoint")
		if err != nil {
			return err
		}
		if fields["type"].Str != "input_audio" {
			return invalidInputAudio("audio content part type must be input_audio")
		}
		audio := fields["input_audio"]
		if !audio.IsObject() {
			return invalidInputAudio("Chat requires an input_audio object with data and format")
		}
		payload, err := readAudioFields(audio, "data", "format")
		if err != nil {
			return err
		}
		mediaType := chatAudioMediaType(payload["format"].Str)
		if mediaType == "" {
			return invalidInputAudio("Chat format must be wav or mp3")
		}
		data := payload["data"]
		if data.Type != gjson.String {
			return invalidInputAudio("Chat data must be a base64 string")
		}
		return validateInlineAudio("data:"+mediaType+";base64,", data.Str)
	})
	return found, err
}

// InspectResponsesInputAudio validates the audio parts of a syntactically valid
// Responses request body and reports features the Chat wire format cannot carry.
// Native audio and structured tool outputs stay in the original body.
func InspectResponsesInputAudio(body []byte) (ResponsesInputAudioInfo, error) {
	if !mayContainInputAudio(body) {
		return ResponsesInputAudioInfo{}, nil
	}
	return inspectResponsesInputAudio(audioJSONView(body).Get("input"))
}

func inspectResponsesInputAudio(input gjson.Result) (info ResponsesInputAudioInfo, err error) {
	inspectPart := func(part gjson.Result) error {
		info.HasAudio = true
		file, chatFormat, partErr := inspectResponsesAudioPart(part)
		info.HasFileReference = info.HasFileReference || file
		info.RequiresResponses = info.RequiresResponses || chatFormat == ""
		return partErr
	}
	inspectToolPart := func(part gjson.Result) error {
		info.RequiresResponses = true
		return inspectPart(part)
	}
	if !input.IsArray() {
		return info, nil
	}
	input.ForEach(func(_, item gjson.Result) bool {
		if !item.IsObject() {
			return true
		}
		if isAudioPart(item, false) {
			err = inspectPart(item)
			return err == nil
		}
		typ := item.Get("type").Str
		content := item.Get("content")
		role := item.Get("role").Str
		if role == "tool" || typ == "tool_search_output" || strings.HasSuffix(typ, "_call_output") {
			if err = visitAudioParts(content, false, inspectToolPart); err == nil {
				err = visitAudioParts(item.Get("output"), false, inspectToolPart)
			}
		} else {
			err = visitAudioParts(content, false, func(part gjson.Result) error {
				if (role != "" && role != "user") || (typ != "" && typ != "message") {
					info.HasAudio = true
					return invalidInputAudio("Responses audio must be in user content or a structured tool output")
				}
				return inspectPart(part)
			})
		}
		return err == nil
	})
	return info, err
}

// Only inspect direct content parts. Nested application JSON inside a tool
// result is opaque and must not trigger a recursive walk.
func visitAudioParts(value gjson.Result, chat bool, visit func(gjson.Result) error) error {
	if value.IsObject() && isAudioPart(value, chat) {
		return visit(value)
	}
	var err error
	if value.IsArray() {
		value.ForEach(func(_, item gjson.Result) bool {
			if item.IsObject() && isAudioPart(item, chat) {
				err = visit(item)
			}
			return err == nil
		})
	}
	return err
}

func isAudioPart(part gjson.Result, chat bool) bool {
	// The typed Chat decoder can bind a differently cased type key; both
	// decoders can see repeated keys. Validate before either lends meaning to
	// ambiguous audio, and catch audio payloads missing their discriminator.
	var found bool
	part.ForEach(func(key, value gjson.Result) bool {
		if chat {
			found = strings.EqualFold(key.Str, "input_audio") || strings.EqualFold(key.Str, "type") && value.Str == "input_audio"
		} else {
			found = key.Str == "audio_url" || key.Str == "type" && value.Str == "input_audio"
		}
		return !found
	})
	return found
}

func readAudioFields(object gjson.Result, names ...string) (map[string]gjson.Result, error) {
	fields := make(map[string]gjson.Result, len(names))
	var bad bool
	object.ForEach(func(key, value gjson.Result) bool {
		for _, name := range names {
			if key.Str == name && !fields[name].Exists() {
				fields[name] = value
				return true
			}
		}
		bad = true
		return false
	})
	if bad {
		return nil, invalidInputAudio("audio fields must be supported and cannot be repeated")
	}
	return fields, nil
}

func inspectResponsesAudioPart(part gjson.Result) (file bool, chatFormat string, err error) {
	fields, err := readAudioFields(part, "type", "audio_url", "file_id", "format", "prompt_cache_breakpoint")
	if err != nil {
		return false, "", err
	}
	if fields["type"].Str != "input_audio" {
		return false, "", invalidInputAudio("audio content part type must be input_audio")
	}
	url := fields["audio_url"]
	fileID := fields["file_id"]
	if url.Exists() == fileID.Exists() {
		return false, "", invalidInputAudio("Responses requires exactly one of audio_url and file_id")
	}
	if fileID.Exists() && (fileID.Type != gjson.String || strings.TrimSpace(fileID.Str) == "") {
		return false, "", invalidInputAudio("file_id must be a non-empty string")
	}
	file = fileID.Exists()
	var mediaType string
	if !file {
		if url.Type != gjson.String || len(url.Str) > maxInlineAudioURLBytes {
			return false, "", invalidInputAudio("audio_url must be a base64 data URL no larger than 50 MiB")
		}
		mime, data := splitInlineAudioURL(url.Str)
		if !supportedResponsesAudioMediaType(mime) {
			return false, "", invalidInputAudio("audio_url must be a base64 data URL for WAV, MP3, M4A, WebM, Ogg or PCM")
		}
		mediaType = mime
		if err := validateInlineAudio(url.Str[:len(url.Str)-len(data)], data); err != nil {
			return false, "", err
		}
	}

	format := fields["format"]
	if format.Exists() {
		if !format.IsObject() {
			return file, "", invalidInputAudio("format must be an object")
		}
		metadata, err := readAudioFields(format, "type", "sample_rate")
		if err != nil {
			return file, "", err
		}
		declared := metadata["type"].Str
		if !supportedResponsesAudioMediaType(declared) || (mediaType != "" && mediaType != declared) {
			return file, "", invalidInputAudio("format.type must match the audio media type")
		}
		sampleRate := metadata["sample_rate"]
		if declared == "audio/pcm" {
			rate, err := strconv.Atoi(sampleRate.Raw)
			if err != nil || rate < 8000 || rate > 48000 {
				return file, "", invalidInputAudio("PCM format.sample_rate must be an integer from 8000 to 48000 Hz")
			}
		} else if sampleRate.Exists() {
			return file, "", invalidInputAudio("format.sample_rate is only valid for raw PCM")
		}
	} else if mediaType == "audio/pcm" {
		return false, "", invalidInputAudio("raw PCM requires format.type and format.sample_rate")
	}
	if file {
		return true, "", nil
	}
	return false, responsesAudioChatFormat(mediaType), nil
}

func splitInlineAudioURL(url string) (mediaType, data string) {
	header, data, ok := strings.Cut(url, ",")
	if !ok || !strings.HasPrefix(header, "data:") || !strings.HasSuffix(header, ";base64") {
		return "", ""
	}
	return strings.TrimSuffix(strings.TrimPrefix(header, "data:"), ";base64"), data
}

func chatAudioMediaType(format string) string {
	switch format {
	case "wav":
		return "audio/wav"
	case "mp3":
		return "audio/mpeg"
	default:
		return ""
	}
}

func responsesAudioChatFormat(mediaType string) string {
	switch mediaType {
	case "audio/wav":
		return "wav"
	case "audio/mpeg":
		return "mp3"
	default:
		return ""
	}
}

func supportedResponsesAudioMediaType(mediaType string) bool {
	switch mediaType {
	case "audio/wav", "audio/mpeg", "audio/mp4", "audio/webm", "audio/ogg", "audio/pcm":
		return true
	default:
		return false
	}
}

func invalidInputAudio(message string) error {
	return fmt.Errorf("%w: %s", ErrInvalidInputAudio, message)
}

func validateInlineAudio(header, data string) error {
	if len(data) > maxInlineAudioURLBytes-len(header) {
		return invalidInputAudio("the inline audio data URL exceeds 50 MiB")
	}
	if len(data) == 0 {
		return invalidInputAudio("the audio payload is empty")
	}
	if !validAudioBase64(data) {
		return invalidInputAudio("the audio payload must use standard base64 encoding")
	}
	return nil
}

// Check the alphabet and padding without decoding or copying a clip. The
// unused bits in the last sextet must also be zero when padding is present.
func validAudioBase64(data string) bool {
	if len(data) < 4 || len(data)%4 != 0 {
		return false
	}
	end := len(data)
	if data[end-1] == '=' {
		end--
		if data[end-1] == '=' {
			end--
		}
	}
	for i := 0; i < end; i++ {
		c := data[i]
		if c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '+' || c == '/' {
			continue
		}
		return false
	}
	if padding := len(data) - end; padding > 0 {
		const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"
		return strings.IndexByte(alphabet, data[end-1])&((1<<(2*padding))-1) == 0
	}
	return true
}

func mayContainInputAudio(raw []byte) bool {
	// Avoid walking ordinary text and image bodies. JSON Unicode escapes
	// can also encode the input_audio discriminator, so inspect those bodies.
	return bytes.Contains(raw, []byte("input_audio")) || bytes.Contains(raw, []byte("audio_url")) || bytes.Contains(raw, []byte(`\u`))
}

func audioJSONView(raw []byte) gjson.Result {
	// This read-only view is used synchronously. Inspecting audio must not
	// allocate another request-sized buffer just to walk the JSON structure.
	return gjson.Parse(unsafe.String(unsafe.SliceData(raw), len(raw)))
}
