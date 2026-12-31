package hub

import (
	"encoding/json"
	"strings"
	"testing"
)

const (
	languageMessage   = `"messages":[{"role":"user","content":"甲乙"}]`
	languageImageURL  = `"data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII="`
	languageImagePart = `{"type":"image_url","image_url":{"url":` + languageImageURL + `}}`
)

func languageRequest(t *testing.T, path string, p Params, fields string, wantOK bool) map[string]any {
	t.Helper()
	model := requestModel(Capability(path), p)
	raw := []byte(`{"model":"test-model",` + fields + `}`)
	if !json.Valid(raw) {
		t.Fatal("invalid test fixture")
	}
	body, err := Prepare(path, raw, model)
	if !wantOK {
		if err != errInvalidRequest || body != nil {
			t.Fatalf("expected local rejection on %s", path)
		}
		return nil
	}
	if err != nil {
		t.Fatalf("unexpected rejection on %s: %v", path, err)
	}
	var obj map[string]any
	if err := json.Unmarshal(body, &obj); err != nil || obj["model"] != model.ID {
		t.Fatal("invalid output envelope")
	}
	return obj
}

func TestHubLanguageChatLimitsAndUsage(t *testing.T) {
	const path = "/chat/completions"
	p := Params{MaxTokens: 24, MaxInput: 2, Stream: true}
	for _, opts := range []string{"", `,"stream_options":{}`, `,"stream_options":{"include_usage":false}`, `,"stream_options":{"include_usage":true}`} {
		out := languageRequest(t, path, p, languageMessage+`,"stream":true`+opts, true)
		options, _ := out["stream_options"].(map[string]any)
		if options["include_usage"] != true || out["max_tokens"] != float64(24) || out["stream"] != true {
			t.Fatal("a stream needs usage reporting and an output limit")
		}
	}
	out := languageRequest(t, path, Params{}, languageMessage, true)
	if out["max_tokens"] != float64(4096) || out["stream_options"] != nil {
		t.Fatal("non-streaming default")
	}
	out = languageRequest(t, path, p, languageMessage+`,"max_completion_tokens":17,"temperature":0.7,"top_p":1,"stop":["\n"],"modalities":["text"],"response_format":{"type":"json_object"}`, true)
	if out["max_tokens"] != nil || out["max_completion_tokens"] != float64(17) || out["temperature"] != 0.7 {
		t.Fatal("allowed arguments were lost")
	}
	for _, extra := range []string{
		`"max_tokens":25`, `"max_completion_tokens":25`, `"max_tokens":0`, `"max_tokens":1.5`, `"max_tokens":1,"max_completion_tokens":1`,
		`"stream":"true"`, `"stream_options":{"include_usage":true}`, `"stream":true,"stream_options":{"include_usage":0}`,
		`"stream":true,"stream_options":{"include_usage":true,"extra":false}`,
		`"temperature":3`, `"temperature":1e999`, `"top_p":-1`, `"frequency_penalty":3`, `"stop":[1]`,
		`"modalities":["image"]`, `"response_format":{"type":"text","extra":true}`, `"provider":{}`, `"models":["other"]`,
		`"tools":[]`, `"plugins":[]`, `"route":"other"`, `"webhook":"other"`, `"usage":{"include":false}`,
	} {
		languageRequest(t, path, p, languageMessage+","+extra, false)
	}
	languageRequest(t, path, Params{}, languageMessage+`,"stream":true`, false)
	languageRequest(t, path, Params{}, languageMessage+`,"max_tokens":4097`, false)
	languageRequest(t, path, p, `"messages":[{"role":"user","content":"甲"},{"role":"assistant","content":"乙"}],"max_tokens":24`, true)
	for _, fields := range []string{
		`"messages":[]`, `"messages":[{"role":"user","content":" " }]`, `"messages":[{"role":"user","content":"A","extra":true}]`,
		`"messages":[{"role":"tool","content":"A"}]`, `"messages":[{"role":"user","content":"甲"},{"role":"user","content":"乙丙"}]`,
		`"messages":[{"role":"user","content":[{"type":"text","text":"A","cache_control":{}}]}]`,
		`"messages":[{"role":"user","content":[{"type":"input_audio","input_audio":{"data":"AAAA"}}]}]`,
	} {
		languageRequest(t, path, p, fields, false)
	}
}

func TestHubLanguageModalities(t *testing.T) {
	image := Params{Inputs: []string{Text, Image}, RequiredInputs: []string{Image}}
	for _, tc := range []struct{ path, body string }{
		{"/chat/completions", `"messages":[{"role":"user","content":[` + languageImagePart + `]}]`},
		{"/embeddings", `"input":[{"content":[{"type":"text","text":"A"},` + languageImagePart + `]}]`},
		{"/rerank", `"query":"A","documents":["B",{"image":` + languageImageURL + `}]`},
		{"/decisions", `"state":[` + languageImagePart + `],"questions":{"q":{"type":"box","instructions":"A"}}`},
	} {
		languageRequest(t, tc.path, image, tc.body, true)
		languageRequest(t, tc.path, Params{}, tc.body, false)
		languageRequest(t, tc.path, image, strings.Replace(tc.body, languageImageURL, `"data:image/png;base64,!"`, 1), false)
	}
	const path = "/chat/completions"
	languageRequest(t, path, image, languageMessage, false)
	languageRequest(t, path, image, `"messages":[{"role":"system","content":[`+languageImagePart+`]}]`, false)
	double := `"messages":[{"role":"user","content":[` + languageImagePart + `]},{"role":"user","content":[` + languageImagePart + `]}]`
	languageRequest(t, path, image, double, true)
	image.MaxImages = 1
	languageRequest(t, path, image, double, false)
	image.MaxImages = 2
	languageRequest(t, path, image, double, true)
	image.RequiredInputs = []string{Text}
	languageRequest(t, path, image, double, false)
}

func TestHubLanguageImageCounts(t *testing.T) {
	many := strings.TrimSuffix(strings.Repeat(languageImagePart+",", 65), ",")
	images := strings.TrimSuffix(strings.Repeat(languageImagePart+",", 257), ",")
	docs := strings.TrimSuffix(strings.Repeat(`{"image":`+languageImageURL+`},`, 65), ",")
	const questions = `],"questions":{"q":{"type":"box","instructions":"A"}}`
	for _, tc := range []struct {
		path, body string
		count      int
	}{
		{"/chat/completions", `"messages":[{"role":"user","content":[` + many + `]}]`, 65},
		{"/embeddings", `"input":[{"content":[` + many + `]}]`, 65},
		{"/rerank", `"query":"A","documents":[` + docs + `]`, 65},
		{"/decisions", `"state":[` + images + questions, 257},
	} {
		for _, maxImages := range []int{-1, 0, tc.count - 1, tc.count} {
			p := Params{Inputs: []string{Text, Image}, MaxImages: maxImages}
			languageRequest(t, tc.path, p, tc.body, maxImages == 0 || maxImages == tc.count)
		}
	}
	p := Params{Inputs: []string{Text, Image}}
	for _, n := range []int{64, 65} {
		parts := strings.Repeat(`{"type":"text","text":"A"},`, n) + many
		languageRequest(t, "/embeddings", p, `"input":[{"content":[`+parts+`]}]`, n == 64)
	}
	for _, n := range []int{256, 257} {
		parts := strings.Repeat(`"A",`, n) + many
		languageRequest(t, "/decisions", p, `"state":[`+parts+questions, n == 256)
	}
}

func TestHubLanguageDecisionSchema(t *testing.T) {
	const base = `"state":"A","questions":`
	for _, path := range []string{"/decisions", "/systemone"} {
		languageRequest(t, path, Params{}, `"state":{"a":[true,1,"B"]},"questions":{"q":{"type":"noul","criteria":{"false":"A"}},"r":{"type":"choice","criteria":{"x":"X","y":"Y"}},"s":{"type":"score","criteria":["X","Y"]},"m":{"type":"multi_choice","criteria":{"a":"A"}}}`, true)
		for _, questions := range []string{
			`{}`, `[]`, `{"":{"type":"noul"}}`, `{"q":{"type":"other"}}`, `{"q":{"type":"noul","callback":"x"}}`,
			`{"q":{"type":"choice","criteria":[]}}`, `{"q":{"type":"score","criteria":[]}}`, `{"q":{"type":"box","instructions":"A"}}`,
			`{"q":{"type":"noul","criteria":{"true":"A","extra":"B"}}}`, `{"q":{"type":"noul","instructions":null}}`,
		} {
			languageRequest(t, path, Params{}, base+questions, false)
		}
		const predicate = `{"q":{"type":"predicate"}}`
		const extraction = `{"q":{"type":"extract_number","criteria":{"integer":true,"null_threshold":0.1}}}`
		languageRequest(t, path, Params{}, base+predicate, path == "/decisions")
		languageRequest(t, path, Params{}, base+extraction, false)
		languageRequest(t, path, Params{MaxInput: 2}, base+`{"q":{"type":"noul","instructions":"B"}}`, false)
	}
	for _, fields := range []string{
		base + `{"q":{"type":"noul"}},"assets":{}`,
		`"state":[` + languageImagePart + `],"questions":{"q":{"type":"extract_text"}}`,
		`"state":{"data":[{"type":"file","file":{"url":"A"}}]},"questions":{"q":{"type":"noul"}}`,
		`"state":{"input_audio":{"data":"AA"}},"questions":{"q":{"type":"noul"}}`,
	} {
		languageRequest(t, "/decisions", Params{Inputs: []string{Text, Image}}, fields, false)
	}
}

func TestHubLanguageRetrieval(t *testing.T) {
	const embed = "/embeddings"
	p := Params{MaxInput: 3, Formats: []string{"base64"}}
	out := languageRequest(t, embed, p, `"input":["甲乙","丙"],"dimensions":8,"input_type":"search_document"`, true)
	if out["encoding_format"] != "base64" {
		t.Fatal("operator encoding restriction bypassed")
	}
	languageRequest(t, embed, Params{}, `"input":"A","encoding_format":"float"`, true)
	for _, input := range []string{
		`[]`, `[1,2]`, `" "`, `["甲乙","丙丁"]`, `[{"content":[] }]`, `["A",{"content":[]}]`, `"A","encoding_format":"float"`,
		`"A","dimensions":0`, `"A","input_type":"other"`, `"A","stream":true`, `"A","provider":{}`,
	} {
		languageRequest(t, embed, p, `"input":`+input, false)
	}
	const rank = "/rerank"
	const query = `"query":"甲","documents":`
	languageRequest(t, rank, p, query+`["乙",{"text":"丙"}],"top_n":2`, true)
	for _, docs := range []string{`[]`, `[""]`, `["甲乙","丙"]`, `["A"],"top_n":2`, `["A"],"top_n":1.2`, `[{}]`, `[{"text":"A","extra":1}]`, `["A"],"provider":{}`} {
		languageRequest(t, rank, p, query+docs, false)
	}
	tooMany := "[" + strings.Repeat(`"A",`, 128) + `"A"]`
	languageRequest(t, rank, Params{}, query+tooMany, false)
	languageRequest(t, embed, Params{}, `"input":`+tooMany, false)
}

func TestHubLanguageEndpointBinding(t *testing.T) {
	for _, tc := range []struct{ path, capability, fields string }{
		{"/chat/completions", Text, languageMessage},
		{"/decisions", Decisions, `"state":"A","questions":{"q":{"type":"noul"}}`},
		{"/systemone", Decisions, `"state":"A","questions":{"q":{"type":"noul"}}`},
		{"/embeddings", Embeddings, `"input":"A"`},
		{"/rerank", Rerank, `"query":"A","documents":["B"]`},
	} {
		if Capability(tc.path) != tc.capability {
			t.Fatalf("unexpected capability for %s", tc.path)
		}
		for _, capability := range []string{Text, Decisions, Embeddings, Rerank} {
			model := requestModel(capability, Params{})
			body := []byte(`{"model":"test-model",` + tc.fields + `}`)
			if _, err := Prepare(tc.path, body, model); (err == nil) != (capability == tc.capability) {
				t.Fatalf("unexpected admission of %s on %s", capability, tc.path)
			}
		}
	}
}

func TestHubLanguageBatchBounds(t *testing.T) {
	for _, n := range []int{65536, 65537} {
		languageRequest(t, "/embeddings", Params{}, `"input":"`+strings.Repeat("甲", n)+`"`, n == 65536)
	}
	for _, n := range []int{256, 257} {
		messages := strings.TrimSuffix(strings.Repeat(`{"role":"user","content":"a"},`, n), ",")
		languageRequest(t, "/chat/completions", Params{}, `"messages":[`+messages+`]`, n == 256)
	}
	for _, n := range []int{64, 65} {
		parts := strings.TrimSuffix(strings.Repeat(`{"type":"text","text":"a"},`, n), ",")
		languageRequest(t, "/embeddings", Params{}, `"input":[{"content":[`+parts+`]}]`, n == 64)
	}
}
