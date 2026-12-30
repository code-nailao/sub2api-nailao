package hub

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
)

func responseImageFixtures(t *testing.T) (string, string) {
	t.Helper()
	src := image.NewRGBA(image.Rect(0, 0, 1, 1))
	var p, j bytes.Buffer
	if err := png.Encode(&p, src); err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(&j, src, nil); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(p.Bytes()), base64.StdEncoding.EncodeToString(j.Bytes())
}

func TestResponseImages(t *testing.T) {
	p, j := responseImageFixtures(t)
	// Synthetic container header, sufficient to check the WebP signature.
	w := base64.StdEncoding.EncodeToString([]byte("RIFF\x08\x00\x00\x00WEBPVP8L"))
	for _, tc := range []struct {
		name, body, want string
		count            int
	}{
		{
			"chat",
			`{"id":"private","created":123,"choices":[{"message":{"images":[{"image_url":{"url":"data:image/png;base64,` + p + `","private":true}}]}},{"message":{"images":[{"image_url":{"url":"data:image/jpeg;base64,` + j + `"}}]}}]}`,
			`{"created":123,"data":[{"b64_json":"` + p + `"},{"b64_json":"` + j + `"}]}`, 2,
		},
		{
			"images",
			`{"created":"private","data":[{"url":"data:image/webp;base64,` + w + `","detail":"private"},{"b64_json":"` + p + `","url":null},{"b64_json":"data:image/jpeg;base64,` + j + `"}]}`,
			`{"data":[{"b64_json":"` + w + `"},{"b64_json":"` + p + `"},{"b64_json":"` + j + `"}]}`, 3,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var body map[string]any
			decoder := json.NewDecoder(strings.NewReader(tc.body))
			decoder.UseNumber()
			if err := decoder.Decode(&body); err != nil {
				t.Fatal(err)
			}
			out, n, err := responseImages(body)
			if err != nil || n != tc.count {
				t.Fatalf("count = %d, err = %v", n, err)
			}
			if b, err := json.Marshal(out); err != nil || string(b) != tc.want {
				t.Error("unexpected public image response")
			}
		})
	}
}

func TestResponseImagesRejectInvalid(t *testing.T) {
	p, _ := responseImageFixtures(t)
	uri := "data:image/png;base64," + p
	for name, raw := range map[string]string{
		"empty":                `{"data":[]}`,
		"unconfirmed":          `{"choices":[{"message":{"images":[]}}]}`,
		"not an item":          `{"data":[false]}`,
		"not a string":         `{"data":[{"b64_json":true}]}`,
		"external":             `{"data":[{"url":"https://private.invalid/image?private"}]}`,
		"chat external":        `{"choices":[{"message":{"images":[{"image_url":{"url":"https://private.invalid/image?private"}}]}}]}`,
		"bare url field":       `{"data":[{"url":"` + p + `"}]}`,
		"ambiguous":            `{"data":[{"b64_json":"` + p + `","url":"` + uri + `"}]}`,
		"chat ambiguous":       `{"choices":[{"message":{"images":[{"b64_json":"` + p + `","image_url":{"url":"` + uri + `"}}]}}]}`,
		"conflicting error":    `{"data":[{"error":{},"b64_json":"` + p + `"}]}`,
		"bad encoding":         `{"data":[{"b64_json":"!!!!"}]}`,
		"mixed shapes":         `{"data":[{"b64_json":"` + p + `"}],"choices":[]}`,
		"unexpected MIME":      `{"data":[{"url":"data:image/svg+xml;base64,` + p + `"}]}`,
		"MIME mismatch":        `{"data":[{"url":"data:image/jpeg;base64,` + p + `"}]}`,
		"unexpected signature": `{"data":[{"b64_json":"` + base64.StdEncoding.EncodeToString([]byte("<svg>private</svg>")) + `"}]}`,
		"extra parameters":     `{"data":[{"url":"data:image/png;private;base64,` + p + `"}]}`,
		"partial batch":        `{"data":[{"b64_json":"` + p + `"},{}]}`,
		"truncated":            `{"data":[{"b64_json":"` + p[:len(p)-1] + `"}]}`,
		"trailing corruption":  `{"data":[{"b64_json":"` + p[:len(p)-4] + `!!!!"}]}`,
		"line break":           `{"data":[{"b64_json":"` + p + `\n"}]}`,
		"interior padding":     `{"data":[{"b64_json":"` + p[:18] + `==` + p + `"}]}`,
	} {
		t.Run(name, func(t *testing.T) {
			var body map[string]any
			if err := json.Unmarshal([]byte(raw), &body); err != nil {
				t.Fatal(err)
			}
			if out, n, err := responseImages(body); err != errResponseImage || out != nil || n != 0 {
				t.Error("invalid image response must fail as a whole")
			}
		})
	}
}
