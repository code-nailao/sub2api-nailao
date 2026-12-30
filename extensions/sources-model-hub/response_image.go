package hub

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
)

var errResponseImage = errors.New("invalid inline image result")

// Rebuild the public payload from confirmed image bytes only. Mixing response
// shapes or accepting a partial batch would make the output count ambiguous.
func responseImages(body map[string]any) (map[string]any, int, error) {
	items, _ := body["data"].([]any)
	choices, chat := body["choices"].([]any)
	if body["choices"] != nil {
		if !chat || body["data"] != nil {
			return nil, 0, errResponseImage
		}
		for _, raw := range choices {
			choice, _ := raw.(map[string]any)
			message, _ := choice["message"].(map[string]any)
			images, _ := message["images"].([]any)
			if choice["error"] != nil || message["error"] != nil || len(images) == 0 {
				return nil, 0, errResponseImage
			}
			items = append(items, images...)
		}
	}
	if len(items) == 0 {
		return nil, 0, errResponseImage
	}

	data := make([]map[string]string, 0, len(items))
	for _, raw := range items {
		item, _ := raw.(map[string]any)
		if item["error"] != nil {
			return nil, 0, errResponseImage
		}
		var value string
		fromURL := chat || item["url"] != nil
		switch {
		case chat:
			if item["url"] != nil || item["b64_json"] != nil {
				return nil, 0, errResponseImage
			}
			ref, _ := item["image_url"].(map[string]any)
			value, _ = ref["url"].(string)
		case item["image_url"] != nil || fromURL && item["b64_json"] != nil:
			return nil, 0, errResponseImage
		case fromURL:
			value, _ = item["url"].(string)
		default:
			value, _ = item["b64_json"].(string)
		}
		payload := responseImageBase64(value, fromURL)
		if payload == "" {
			return nil, 0, errResponseImage
		}
		data = append(data, map[string]string{"b64_json": payload})
	}

	out := map[string]any{"data": data}
	if created, ok := body["created"].(json.Number); ok {
		if seconds, err := created.Int64(); err == nil && seconds >= 0 {
			out["created"] = seconds
		}
	}
	return out, len(data), nil
}

func responseImageBase64(value string, requireURI bool) string {
	header, payload, uri := strings.Cut(value, ",")
	if !uri {
		if requireURI {
			return ""
		}
		payload = value
	}

	// Validate the entire encoding with bounded memory, without decompressing
	// image pixels. The streaming decoder alone permits line breaks and may
	// accept an interior padding sequence on a read boundary.
	if len(payload) < 4 || strings.ContainsAny(payload, "\r\n") || strings.Contains(payload[:len(payload)-2], "=") {
		return ""
	}
	decoder := base64.NewDecoder(base64.StdEncoding.Strict(), strings.NewReader(payload))
	var signature [16]byte
	if _, err := io.ReadFull(decoder, signature[:]); err != nil {
		return ""
	}
	mime := http.DetectContentType(signature[:])
	switch mime {
	case "image/png", "image/jpeg", "image/webp":
	default:
		return ""
	}
	if uri && !strings.EqualFold(header, "data:"+mime+";base64") {
		return ""
	}
	if _, err := io.Copy(io.Discard, decoder); err != nil {
		return ""
	}
	return payload
}
