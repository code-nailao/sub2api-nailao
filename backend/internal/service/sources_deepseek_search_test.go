//go:build unit

package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func deepSeekSearchPNG(t testing.TB, w, h int) string {
	t.Helper()
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, image.NewGray(image.Rect(0, 0, w, h))))
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

func TestDeepSeekImageSearchInputs(t *testing.T) {
	const img = `"url":"https://example.com/foo.png?q=private"`
	maxText := strings.Repeat("海", 10000)
	for _, tc := range []struct{ name, body, audit string }{
		{"typed_text", `{"type":"text","query":"` + maxText + `","ori_question":null}`, maxText},
		{"text_image", `{"type":"text_to_image","query":"日落","count":50,"need_content":true,"ori_question":"` + maxText + `"}`, "日落\n" + maxText},
		{"url_only", `{"type":"image_to_image","image":{` + img + `}}`, ""},
		{"region", `{"image":{` + img + `,"region":{"x_min":0.3,"y_max":1}},"query":"  blue  ","type":"image_to_image","ori_question":"sky"}`, "blue\nsky"},
		{"base64", `{"type":"image_to_image","image":{"base64":"` + deepSeekSearchPNG(t, 10, 15) + `"},"ori_question":"color"}`, "color"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := []byte(tc.body)
			req, err := PrepareDeepSeekToolRequest("search", "application/json", raw)
			require.NoError(t, err)
			require.Equal(t, tc.audit, req.AuditText)
			require.Equal(t, 1, req.EstimateUnits)
			require.Equal(t, 1, req.MaxUnits)
			if strings.Contains(tc.body, "_to_image") {
				require.Same(t, &raw[0], &req.Body[0])
			}
			require.JSONEq(t, tc.body, string(req.Body))
		})
	}
	_, err := ValidateDeepSeekToolRequest("search", []byte(`{"query":"`+strings.Repeat("x", 129)+`"}`))
	require.Error(t, err, "hosted tools have their own schema")
}

func TestDeepSeekImageSearchMalformed(t *testing.T) {
	const u = `"url":"https://example.com/sample.png"`
	invalid := map[string]string{
		"unknown":          `{"type":"other","query":"docs"}`,
		"null":             `{"type":null,"query":"docs"}`,
		"missing":          `{"type":"text_to_image"}`,
		"smuggled":         `{"type":"text_to_image","query":"docs","image":{}}`,
		"text_with_image":  `{"query":"x","image":{}}`,
		"no_image":         `{"type":"image_to_image","query":"x"}`,
		"blank":            `{"type":"image_to_image","query":" ","image":{` + u + `}}`,
		"null_query":       `{"type":"image_to_image","query":null,"image":{` + u + `}}`,
		"nested_duplicate": `{"type":"image_to_image","image":{` + u + `,` + u + `}}`,
		"case":             `{"query":"a","QUERY":"b"}`,
		"price":            `{"type":"text_to_image","query":"x","model":"other"}`,
		"bad_count":        `{"type":"image_to_image","count":51,"image":{` + u + `}}`,
		"huge_query":       `{"query":"` + strings.Repeat("字", 10001) + `"}`,
		"trailing":         `{"query":"a"}{}`,
	}
	for name, field := range map[string]string{
		"neither": "", "both": u + `,"base64":"AAAA"`, "subkey": u + `,"model":"a"`,
		"private": `"url":"https://127.0.0.1/file"`, "auth": `"url":"https://user@example.com/file"`,
		"malformed": `"base64":"not-a-png"`, "data_uri": `"base64":"data:image/png;base64,AAAA"`,
		"too_small":       `"base64":"` + deepSeekSearchPNG(t, 9, 10) + `"`,
		"too_wide":        `"base64":"` + deepSeekSearchPNG(t, 8193, 10) + `"`,
		"bad_tail":        `"base64":"` + deepSeekSearchPNG(t, 10, 10) + `!!!="`,
		"range":           u + `,"region":{"x_min":0.8,"x_max":0.1}`,
		"out_of_bounds":   u + `,"region":{"y_max":1.1}`,
		"zero_height":     u + `,"region":{"y_max":0}`,
		"null_coordinate": u + `,"region":{"y_min":null}`,
		"bad_axis":        u + `,"region":{"left":0.1}`,
		"bad_region":      u + `,"region":null`,
	} {
		invalid[name] = `{"type":"image_to_image","image":{` + field + `}}`
	}
	for name, raw := range invalid {
		t.Run(name, func(t *testing.T) {
			_, err := PrepareDeepSeekToolRequest("search", "application/json", []byte(raw))
			var bad *DeepSeekToolInputError
			require.ErrorAs(t, err, &bad)
			require.Equal(t, 400, bad.Status)
			require.NotContains(t, bad.Message, "example.com")
		})
	}
}

func TestDeepSeekImageSearchBilling(t *testing.T) {
	const body = `{"type":"text_to_image","query":"blue","count":2,"need_content":true}`
	const result = `{"url":"https://example.com/page","image":{"url":null,"thumbnail_url":"https://example.com/thumb"},"content":[{"type":"text","text":"blue"},{"type":"image","img_url":"https://example.com/logo"}]}`
	for _, tc := range []struct {
		name, response          string
		upstream, status, units int
	}{
		{"multiple", `{"type":"text_to_image","results":[` + result + `,` + result + `]}`, 200, 200, 1},
		{"empty", `{"type":"text_to_image","results":[]}`, 200, 200, 0},
		{"silent_text", `{"type":"text","results":[{"url":"https://example.com"}]}`, 200, 502, 0},
		{"no_image", `{"type":"text_to_image","results":[{"url":"https://example.com"}]}`, 200, 502, 0},
		{"wrong_type", `{"type":"image_to_image","results":[` + result + `]}`, 200, 502, 0},
		{"error", `{"error":{"message":"do not echo"}}`, 200, 502, 0},
		{"invalid", `{"error":{"message":"bad image"}}`, 400, 400, 0},
		{"large", `{"error":{"message":"too big"}}`, 413, 413, 0},
		{"unknown", `{}`, 504, 502, 0},
		{"ambiguous", `{}`, 500, 502, 0},
		{"busy", `{}`, 503, 502, 0},
		{"no_results_array", `{"type":"text_to_image","results":null}`, 200, 502, 0},
		{"bad_link", `{"type":"text_to_image","results":[{"url":"https://example.com","image":{"url":null}}]}`, 200, 502, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key := ratedToolsKey(2)
			require.NoError(t, key.Group.FreezeSmartRouteRate(key.UserID, .5))
			h := newDeepSeekToolsHarness(t, []Account{deepSeekToolsTestAccount(11, true), deepSeekToolsTestAccount(12, true)}, func(c deepSeekToolsCall) (*http.Response, error) {
				require.Equal(t, body, string(c.body))
				return deepSeekJSONResponse(tc.upstream, tc.response), nil
			})
			w := httptest.NewRecorder()
			h.serve(t, context.Background(), w, key, "search", "application/json", []byte(body))
			require.Equal(t, tc.status, w.Code)
			require.Equal(t, 1, h.callCount())
			h.requireReservationReleased(t)
			settled := h.journal.settled(t)
			if tc.status != 200 {
				require.Nil(t, settled)
				require.NotContains(t, w.Body.String(), "bad image")
				require.NotContains(t, w.Body.String(), "do not echo")
				if tc.status == 502 {
					require.Equal(t, "false", w.Header().Get("x-should-retry"))
				}
				return
			}
			require.Equal(t, tc.response, w.Body.String())
			require.NotNil(t, settled)
			require.Equal(t, tc.units, settled.Usage.BillingSnapshot.DeepSeekTools.SearchCount)
			require.InDelta(t, float64(tc.units)*.003, settled.Command.BalanceCost, 1e-12)
		})
	}
}

func BenchmarkDeepSeekImageSearch(b *testing.B) {
	im := image.NewGray(image.Rect(0, 0, 1024, 1024))
	var buf bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.NoCompression}).Encode(&buf, im); err != nil {
		b.Fatal(err)
	}
	body, err := json.Marshal(map[string]any{"type": "image_to_image", "image": map[string]any{"base64": buf.Bytes()}, "query": "sky"})
	if err != nil {
		b.Fatal(err)
	}
	b.SetBytes(int64(len(body)))
	b.ReportAllocs()
	for b.Loop() {
		req, err := PrepareDeepSeekToolRequest("search", "application/json", body)
		if err != nil || req.AuditText != "sky" {
			b.Fatalf("prepare: %v", err)
		}
	}
}

func TestDeepSeekImageSearchBoundaries(t *testing.T) {
	require.EqualValues(t, 48<<20, DeepSeekToolMaxBody("search"))
	require.EqualValues(t, 1<<20, DeepSeekToolMaxBody("fetch"))
	src := deepSeekSearchPNG(t, 10, 10)
	// JSON-escaped base64 must be validated as decoded text, not as a URL or data URI.
	quoted := `"\u0069` + src[1:] + `"`
	require.NoError(t, validateSearchBase64([]byte(quoted)))
	require.Error(t, validateSearchBase64([]byte(`"`+src+`\u000a"`)))
	require.Error(t, validateSearchBase64([]byte(`"`+src+`\u0100"`)))
	require.Error(t, validateSearchBase64([]byte(`"`+src+`AAAA"`)))
	// Exercise the actual decoded byte limit without allocating a 32 MiB raster.
	img, err := base64.StdEncoding.DecodeString(src)
	require.NoError(t, err)
	raw := make([]byte, base64.StdEncoding.EncodedLen(deepSeekSearchMaxImage)+2)
	raw[0], raw[len(raw)-1] = '"', '"'
	copy(raw[1:], base64.StdEncoding.EncodeToString(img[:len(img)/3*3]))
	for i := 1 + len(img)/3*4; i < len(raw)-1; i++ {
		raw[i] = 'A'
	}
	raw[len(raw)-2] = '='
	require.NoError(t, validateSearchBase64(raw))
	raw[len(raw)-2] = 'A'
	var bad *DeepSeekToolInputError
	require.ErrorAs(t, validateSearchBase64(raw), &bad)
	require.Equal(t, http.StatusRequestEntityTooLarge, bad.Status)
}
