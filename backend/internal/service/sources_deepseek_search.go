package service

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Wei-Shaw/sub2api/internal/util/urlvalidator"
	"github.com/tidwall/gjson"
	_ "golang.org/x/image/webp"
)

const (
	deepSeekSearchMaxBody  = 48 << 20
	deepSeekSearchMaxImage = 32 << 20
	deepSeekSearchMaxChars = 10_000
	deepSeekTextToImage    = "text_to_image"
	deepSeekImageToImage   = "image_to_image"
)

// Read from the ingress buffer. Keep spans into the original body, not the
// decoder's transient values. In particular, never unmarshal image into a map
// of copied RawMessages or marshal a second full-size base64 envelope.
func searchObject(body []byte, allowed ...string) (map[string]json.RawMessage, error) {
	invalid := deepSeekInputError("expected a single JSON object with unique fields")
	dec := jsontext.NewDecoder(bytes.NewBuffer(body))
	if tok, err := dec.ReadToken(); err != nil || tok.Kind() != '{' {
		return nil, invalid
	}
	out := make(map[string]json.RawMessage, len(allowed))
	for dec.PeekKind() != '}' {
		key, err := dec.ReadValue()
		if err != nil || key.Kind() != '"' || len(key) > 128 {
			return nil, invalid
		}
		var name string
		if json.Unmarshal(key, &name) != nil || !slices.Contains(allowed, name) {
			return nil, deepSeekInputError("unsupported search field")
		}
		raw, err := dec.ReadValue()
		if err != nil {
			return nil, invalid
		}
		end := int(dec.InputOffset())
		out[name] = body[end-len(raw) : end]
	}
	if _, err := dec.ReadToken(); err != nil {
		return nil, invalid
	}
	if _, err := dec.ReadToken(); err != io.EOF {
		return nil, invalid
	}
	return out, nil
}

// Keep the standalone Search contract separate from the model-generated
// query/count schema. Legacy text requests retain the original normalization.
func prepareDeepSeekSearch(body []byte) (*DeepSeekToolRequest, error) {
	fields, err := searchObject(body, "type", "query", "count", "ori_question", "localization", "need_content", "image")
	if err != nil {
		return nil, err
	}
	kind := "text"
	if raw, ok := fields["type"]; ok {
		if len(raw) > 96 || raw[0] != '"' || json.Unmarshal(raw, &kind) != nil {
			return nil, deepSeekInputError("invalid search type")
		}
	}
	switch kind {
	case "text", deepSeekTextToImage:
		if fields["image"] != nil {
			return nil, deepSeekInputError("image is only allowed for image_to_image")
		}
	case deepSeekImageToImage:
		if fields["image"] == nil {
			return nil, deepSeekInputError("image is required for image_to_image")
		}
	default:
		return nil, deepSeekInputError("invalid search type")
	}
	if kind == "text" && len(body) > deepSeekJSONToolMaxBody {
		return nil, searchTooLarge("text search request too large")
	}
	var query, question string
	if raw := fields["query"]; raw != nil || kind != deepSeekImageToImage {
		if !validSearchString(raw, &query, deepSeekSearchMaxChars) || strings.TrimSpace(query) == "" {
			return nil, deepSeekInputError("query must contain 1 to 10000 characters")
		}
		query = strings.TrimSpace(query)
	}
	if raw := fields["ori_question"]; raw != nil && !bytes.Equal(raw, []byte("null")) {
		if !validSearchString(raw, &question, deepSeekSearchMaxChars) {
			return nil, deepSeekInputError("ori_question must contain 1 to 10000 characters or be null")
		}
	}
	count := 10
	if raw := fields["count"]; raw != nil && (len(raw) > 2 || json.Unmarshal(raw, &count) != nil || count < 1 || count > 50) {
		return nil, deepSeekInputError("count must be an integer from 1 to 50")
	}
	if raw := fields["need_content"]; raw != nil && raw[0] != 't' && raw[0] != 'f' {
		return nil, deepSeekInputError("need_content must be a boolean")
	}
	if raw := fields["localization"]; raw != nil {
		var address string
		if len(raw) > 300 || raw[0] != '"' || json.Unmarshal(raw, &address) != nil {
			return nil, deepSeekInputError("localization must be an IP address or an empty string")
		}
		if ip, e := netip.ParseAddr(address); address != "" && (e != nil || ip.Zone() != "") {
			return nil, deepSeekInputError("localization must be an IP address or an empty string")
		}
	}
	if kind == deepSeekImageToImage {
		if err := validateSearchImage(fields["image"]); err != nil {
			return nil, err
		}
	}
	if fields["type"] == nil {
		fields["query"], _ = json.Marshal(query)
		fields["count"], _ = json.Marshal(count)
		if question == "" {
			delete(fields, "ori_question")
		}
		body, err = json.Marshal(fields)
		if err != nil {
			return nil, deepSeekInputError("invalid search request")
		}
	}
	audit := query
	if question != "" && question != query {
		if audit != "" {
			audit += "\n"
		}
		audit += question
	}
	return &DeepSeekToolRequest{Operation: DeepSeekToolSearch, searchType: kind, Body: body, ContentType: "application/json", AuditText: audit, EstimateUnits: 1, MaxUnits: 1}, nil
}

func validSearchString(raw []byte, dest *string, limit int) bool {
	// A surrogate pair can occupy twelve bytes in escaped JSON.
	return len(raw) >= 2 && len(raw) <= 12*limit+2 && raw[0] == '"' && json.Unmarshal(raw, dest) == nil && *dest != "" && utf8.RuneCountInString(*dest) <= limit
}

func searchTooLarge(message string) error {
	return &DeepSeekToolInputError{Status: http.StatusRequestEntityTooLarge, Message: message}
}

func validateSearchImage(raw []byte) error {
	img, err := searchObject(raw, "url", "base64", "region")
	if err != nil || (img["url"] == nil) == (img["base64"] == nil) {
		return deepSeekInputError("image requires exactly one of url or base64")
	}
	if region := img["region"]; region != nil {
		if err := validateSearchRegion(region); err != nil {
			return err
		}
	}
	if value := img["url"]; value != nil {
		var src string
		if !validSearchString(value, &src, 8192) || !publicSearchURL(src) {
			return deepSeekInputError("image.url must be a public HTTP(S) URL without credentials")
		}
		return nil
	}
	return validateSearchBase64(img["base64"])
}

func publicSearchURL(src string) bool {
	u, err := url.Parse(src)
	if err != nil || u.User != nil || strings.TrimSpace(src) != src {
		return false
	}
	_, err = urlvalidator.ValidateHTTPURL(src, true, urlvalidator.ValidationOptions{})
	return err == nil
}

func validateSearchRegion(raw []byte) error {
	coords, err := searchObject(raw, "x_min", "x_max", "y_min", "y_max")
	if err != nil {
		return deepSeekInputError("invalid image.region")
	}
	values := map[string]float64{"x_min": 0, "x_max": 1, "y_min": 0, "y_max": 1}
	for k, v := range coords {
		var n float64
		if len(v) > 128 || v[0] == 'n' || json.Unmarshal(v, &n) != nil || n < 0 || n > 1 {
			return deepSeekInputError("image.region coordinates must be numbers between 0 and 1")
		}
		values[k] = n
	}
	if values["x_min"] >= values["x_max"] || values["y_min"] >= values["y_max"] {
		return deepSeekInputError("image.region must have positive width and height")
	}
	return nil
}

// Base64 is ASCII. Stream JSON-escaped slashes and Unicode escapes into
// the same decoder without copying the whole encoded string. The JSON syntax
// has already been checked. Padding must be final even across Read calls.
type searchBase64Reader struct {
	raw    []byte
	padded bool
}

func (r *searchBase64Reader) Read(dst []byte) (int, error) {
	if len(r.raw) == 0 {
		return 0, io.EOF
	}
	for i := range dst {
		b := r.raw[0]
		r.raw = r.raw[1:]
		if b == '\\' {
			switch {
			case len(r.raw) > 0 && r.raw[0] == '/':
				b = '/'
				r.raw = r.raw[1:]
			case len(r.raw) >= 5 && r.raw[0] == 'u':
				n, err := strconv.ParseUint(string(r.raw[1:5]), 16, 7)
				if err != nil {
					return i, err
				}
				b = byte(n)
				r.raw = r.raw[5:]
			default:
				return i, errors.New("invalid image escape")
			}
		}
		if b == '\r' || b == '\n' || (r.padded && b != '=') {
			return i, errors.New("invalid image data")
		}
		r.padded = b == '='
		dst[i] = b
		if len(r.raw) == 0 {
			return i + 1, io.EOF
		}
	}
	return len(dst), nil
}

func validateSearchBase64(raw []byte) error {
	if len(raw) < 6 || raw[0] != '"' {
		return deepSeekInputError("image.base64 must be a non-empty standard Base64 string")
	}
	data := raw[1 : len(raw)-1]
	src := &searchBase64Reader{raw: data}
	decoded := base64.NewDecoder(base64.StdEncoding.Strict(), src)
	r := &io.LimitedReader{R: decoded, N: deepSeekSearchMaxImage + 1}
	// DecodeConfig reads metadata, not a full raster. The provider remains
	// responsible for validating the complete image, including URL inputs.
	cfg, format, err := image.DecodeConfig(r)
	if err != nil || (format != "gif" && format != "jpeg" && format != "png" && format != "webp") || cfg.Width < 10 || cfg.Height < 10 || cfg.Width > 8192 || cfg.Height > 8192 {
		return deepSeekInputError("expected a JPEG, PNG, GIF or WebP image with sides between 10 and 8192 pixels")
	}
	if _, err = io.Copy(io.Discard, r); err != nil {
		return deepSeekInputError("invalid image.base64")
	}
	if r.N == 0 {
		return searchTooLarge("image.base64 exceeds 32 MiB")
	}
	return nil
}

func (req *DeepSeekToolRequest) isImageSearch() bool {
	return req.Operation == DeepSeekToolSearch && (req.searchType == deepSeekTextToImage || req.searchType == deepSeekImageToImage)
}

// An upstream may ignore the requested image mode and return ordinary pages.
// Such a response is not a confirmed search and must not be billed or retried.
func deepSeekImageSearchUnits(kind string, body []byte) (int, error) {
	invalid := errors.New("unexpected image search response")
	if !jsontext.Value(body).IsValid() || gjson.GetBytes(body, "type").String() != kind || gjson.GetBytes(body, "error").Exists() {
		return 0, invalid
	}
	rows := gjson.GetBytes(body, "results")
	if !rows.IsArray() {
		return 0, invalid
	}
	// Don't allocate one result struct per element of an untrusted array.
	empty, usable := true, false
	rows.ForEach(func(_, row gjson.Result) bool {
		empty = false
		if !row.Get("image").IsObject() || !publicSearchURL(row.Get("url").String()) {
			return true
		}
		for _, name := range []string{"image.url", "image.thumbnail_url", "image.originurl"} {
			if publicSearchURL(row.Get(name).String()) {
				usable = true
				return false
			}
		}
		return true
	})
	switch {
	case usable:
		return 1, nil
	case empty:
		return 0, nil
	default:
		return 0, invalid
	}
}
