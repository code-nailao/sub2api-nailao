package hub

import (
	"encoding/base64"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

const (
	audioInput   = "audio"
	maxMediaText = 32000
)

var (
	mediaHost    = regexp.MustCompile(`^([a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?\.)+[a-zA-Z]{2,63}$`)
	languageCode = regexp.MustCompile(`^[a-z]{2}$`)
)

func inlineData(value any, maxBytes int) ([]byte, bool) {
	s, ok := value.(string)
	if !ok || maxBytes < 1 || s == "" || len(s) > base64.StdEncoding.EncodedLen(maxBytes) || strings.ContainsAny(s, "\r\n") {
		return nil, false
	}
	data, err := base64.StdEncoding.Strict().DecodeString(s)
	return data, err == nil && len(data) <= maxBytes
}

// Remote references are forwarded to the media service, never fetched by
// this process. Accept public HTTPS hostnames only, with no IP literals,
// credentials, alternative ports or local suffixes. DNS and redirect checks
// belong at the point of download.
func mediaURL(value any, kind string) bool {
	s, ok := value.(string)
	if !ok {
		return false
	}
	if kind == Image && strings.HasPrefix(s, "data:") {
		mime, encoded, found := strings.Cut(s[5:], ";base64,")
		if !found || (mime != "image/jpeg" && mime != "image/png" && mime != "image/webp") {
			return false
		}
		data, valid := inlineData(encoded, 10<<20)
		return valid && http.DetectContentType(data) == mime
	}
	if len(s) > 4096 || !strings.HasPrefix(s, "https://") || strings.ContainsAny(s, " \\#") {
		return false
	}
	u, err := url.Parse(s)
	if err != nil || u.User != nil || u.Host == "" || (u.Port() != "" && u.Port() != "443") || strings.HasSuffix(u.Host, ":") {
		return false
	}
	if _, err := url.QueryUnescape(u.RawQuery); err != nil {
		return false
	}
	host := u.Hostname()
	if len(host) > 253 || !mediaHost.MatchString(host) {
		return false
	}
	host = strings.ToLower(host)
	for _, suffix := range []string{".localhost", ".local", ".localdomain", ".internal", ".lan", ".home", ".corp", ".intranet", ".arpa", ".onion"} {
		if strings.HasSuffix(host, suffix) {
			return false
		}
	}
	return true
}

func prepareSpeech(path string, obj map[string]any, p Params) bool {
	if !allowed(obj, "model", "input", "voice", "response_format", "speed", "output_delivery", "stream_format") ||
		!accepts(p, Text, Text) || !boundedText(obj["input"], limit(p.MaxInput, maxMediaText)) ||
		!choose(obj, "voice", p.Voices) || !choose(obj, "response_format", p.Formats) {
		return false
	}
	for _, required := range p.RequiredInputs {
		if required != Text {
			return false
		}
	}
	if format, present := obj["response_format"].(string); present && !catalogFormat(Speech, format) {
		return false
	}
	if value, present := obj["stream_format"]; present && value != "audio" {
		return false
	}
	delivery := "stream"
	if path == "/audio/speech/jobs" {
		delivery = "url"
	}
	if value, present := obj["output_delivery"]; present && value != delivery {
		return false
	}
	if speed, present := obj["speed"]; present {
		return p.MinSpeed >= 0.25 && p.MaxSpeed <= 4 && numberInRange(speed, p.MinSpeed, p.MaxSpeed)
	}
	if p.MinSpeed == 0 && p.MaxSpeed == 0 {
		return true
	}
	if p.MinSpeed < 0.25 || p.MaxSpeed > 4 || p.MinSpeed > p.MaxSpeed {
		return false
	}
	if p.MinSpeed > 1 || p.MaxSpeed < 1 {
		obj["speed"] = min(p.MaxSpeed, max(1, p.MinSpeed))
	}
	return true
}

func prepareTranscription(obj map[string]any, p Params) bool {
	if !allowed(obj, "model", "input_audio", "language", "prompt", "temperature", "response_format") ||
		!accepts(p, audioInput, audioInput) || !fixed(obj, "response_format", "json") {
		return false
	}
	for _, required := range p.RequiredInputs {
		if required != audioInput {
			return false
		}
	}
	if value, present := obj["language"]; present {
		code, _ := value.(string)
		if !languageCode.MatchString(code) {
			return false
		}
	}
	if value, present := obj["prompt"]; present && !boundedText(value, 4096) {
		return false
	}
	if value, present := obj["temperature"]; present && !numberInRange(value, 0, 1) {
		return false
	}
	audio, _ := obj["input_audio"].(map[string]any)
	if !allowed(audio, "format", "data") {
		return false
	}
	format, _ := audio["format"].(string)
	if !catalogFormat(Transcription, format) || len(p.Formats) != 0 && !slices.Contains(p.Formats, format) {
		return false
	}
	_, valid := inlineData(audio["data"], limit(p.MaxInput, 25<<20))
	return valid
}
