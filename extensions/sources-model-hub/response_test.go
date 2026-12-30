package hub

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// Synthetic protocol fixtures. No account, request, or price data.
const receiptFixtureModel = "unit/sample"

func TestResponseModelAndID(t *testing.T) {
	for _, s := range []string{"unit/sample", "unit/sample-2024-02-29", "unit/sample-20240229"} {
		if !MatchModel(receiptFixtureModel, s) {
			t.Error("expected exact alias or dated snapshot")
		}
	}
	for _, s := range []string{"unit/sample-20230229", "unit/sample-2024-02-29-other", "unit/sample-beta", "other/sample", "unit/Sample", "unit/sample:extra", "sample", "unit/sample-1234"} {
		if MatchModel(receiptFixtureModel, s) {
			t.Error("accepted different model")
		}
	}
	if MatchModel("", "") || MatchModel("unit/sample-2024-02-29", receiptFixtureModel) || MatchModel("unit/sample-2024-02-29", "unit/sample-2024-02-29-20240228") {
		t.Fatal("invalid alias fallback")
	}
	if !ValidID("gen-sample_0") {
		t.Fatal("valid ID rejected")
	}
	for _, s := range []string{"", "/", "../gen", "a\nb", "%2f", "a?b", "a#b", "a.b", strings.Repeat("a", 193)} {
		if ValidID(s) {
			t.Error("unsafe ID accepted")
		}
	}
}

func TestResponseUsage(t *testing.T) {
	header := http.Header{"x-generation-id": {"gen-unit"}}
	for raw, want := range map[string]string{
		"null": "", "0": "0", "0.000": "0", "2e-8": "0.00000002", `"9.25e+1"`: "92.5",
		"0.01234567890123456789012345678901": "0.01234567890123456789012345678901",
	} {
		body := []byte(`{"text":"","usage":{"cost":` + raw + `,"input_tokens":7,"output_tokens":2,"total_tokens":9}}`)
		r, b, err := ParseResponse("/audio/transcriptions", receiptFixtureModel, 200, header, body)
		if err != nil || r.ID != "gen-unit" || r.Cost != want || r.InputTokens != 7 || r.OutputTokens != 2 || r.Status != "completed" || strings.Contains(string(b), "cost") {
			t.Error("cost, header receipt or token evidence changed")
		}
	}
	r, err := ParseUsage(header, map[string]any{"usage": nil})
	if err != nil || r.ID != "gen-unit" || r.Cost != "" {
		t.Fatal("missing usage must remain unverified")
	}
	for _, usage := range []string{
		`{"cost":"NaN"}`, `{"cost":-1}`, `{"cost":" 1"}`, `{"cost":true}`, `{"cost":{}}`, `{"cost":"01"}`,
		`{"cost":1e-33}`, `{"cost":1e16}`, `{"cost":"1e999999999"}`, `{"cost":1,"total_cost":0}`, `{"cost":1,"co\u0073t":0}`,
		`{"input_tokens":1.5}`, `{"input_tokens":1,"prompt_tokens":2}`, `{"completion_tokens":-1}`,
		`{"total_tokens":0,"output_tokens":1}`, `{"input_tokens":2147483648}`, `{"is_byok":true}`, `{"is_byok":null}`, `{"byok":"false"}`,
	} {
		b := []byte(`{"text":"","usage":` + usage + `}`)
		if r, out, err := ParseResponse("/audio/transcriptions", receiptFixtureModel, 200, header, b); err == nil || out != nil || r.Cost != "" || r.Status != "" {
			t.Error("accepted ambiguous usage")
		}
	}
}

func TestResponseSynchronous(t *testing.T) {
	p, _ := responseImageFixtures(t)
	for _, tt := range []struct{ path, fields, expected string }{
		{"/chat/completions", `"choices":[{"finish_reason":"length","message":{"role":"assistant","content":"ok","metadata":"private"}}]`, `"content":"ok"`},
		{"/chat/completions", `"choices":[{"message":{"content":[{"type":"text","text":"ok","metadata":"private"}]}}]`, `"text":"ok"`},
		{"/decisions", `"answers":{"flag":{"type":"choice","choice":"a","probabilities":{"a":1,"url":"private"},"evidence":[{"text":"ok","api_key":"private"}]}}`, `"probabilities":{"a":1}`},
		{"/decisions", `"answers":{"flag":{"type":"multi_extract_number","value":[1,2],"spans":[[0,1],[2,3]]}}`, `"spans":[[0,1],[2,3]]`},
		{"/audio/transcriptions", `"text":"ok","segments":[{"id":"private","text":"ok","url":"private"},{"id":1,"tokens":[2,3]}]`, `"id":1`},
		{"/systemone", `"answers":{"flag":{"type":"choice","choice":"x","url":"private"}}`, `"choice":"x"`},
		{"/decisions", `"answers":{"flag":{"type":"predicate","predicate":true}}`, `"predicate":true`},
		{"/embeddings", `"data":[{"index":0,"embedding":[-0.5,0.32],"request_id":"private"}]`, `"embedding":[-0.5,0.32]`},
		{"/embeddings", `"data":[{"index":0,"embedding":"AAAAAA=="}]`, `"embedding":"AAAAAA=="`},
		{"/rerank", `"results":[{"index":0,"relevance_score":0.55,"document":{"text":"ok","headers":"private"}}]`, `"relevance_score":0.55`},
		{"/audio/transcriptions", `"text":"ok","words":[{"word":"ok","url":"private"}]`, `"word":"ok"`},
		{"/images/generations", `"choices":[{"message":{"images":[{"image_url":{"url":"data:image/png;base64,` + p + `"}}]}}]`, `"b64_json":"` + p + `"`},
		{"/images", `"data":[{"b64_json":"` + p + `"}]`, `"b64_json":"` + p + `"`},
	} {
		t.Run(tt.path, func(t *testing.T) {
			body := []byte(`{"id":"gen-private","model":"unit/sample-2024-01-15","polling_url":"private","provider":"private","api_key":"private","usage":{"cost":"1.000","cost_details":{"internal":"private"},"total_tokens":3},` + tt.fields + `}`)
			r, b, err := ParseResponse(tt.path, receiptFixtureModel, 200, nil, body)
			if err != nil || r.ID != "gen-private" || r.Status != "completed" || r.Model != receiptFixtureModel || r.Cost != "1" ||
				!json.Valid(b) || strings.Contains(string(b), "private") || !strings.Contains(string(b), tt.expected) {
				t.Fatal("unexpected public result or receipt")
			}
			if tt.path == "/rerank" && r.InputTokens != 3 || strings.HasPrefix(tt.path, "/images") && r.Outputs != 1 {
				t.Fatal("usage counts lost")
			}
		})
	}
}

func TestResponseRejectsAmbiguity(t *testing.T) {
	const body = `{"id":"gen-x","model":"unit/sample","text":"ok"}`
	for _, tc := range []struct {
		path   string
		status int
		header http.Header
		body   string
	}{
		{"/audio/transcriptions", 202, nil, body},
		{"/audio/transcriptions", 500, nil, body},
		{"/audio/transcriptions", 200, nil, body + body},
		{"/audio/transcriptions", 200, nil, `{"id":"gen-x","id":"gen-y","text":"ok"}`},
		{"/audio/transcriptions", 200, nil, `{"id":"gen-x","generation_id":"gen-y","text":"ok"}`},
		{"/audio/transcriptions", 200, nil, `{"id":"gen-x","model":"other/sample","text":"ok"}`},
		{"/audio/transcriptions", 200, nil, `{"id":"gen-x","byok":true,"text":"ok"}`},
		{"/audio/transcriptions", 200, nil, `{"id":"gen-x","cost":1,"text":"ok","usage":{"cost":0}}`},
		{"/audio/transcriptions", 200, http.Header{"X-Generation-Id": {"gen-y"}}, body},
		{"/audio/transcriptions", 200, http.Header{"X-Generation-Id": {"gen-x", "gen-x"}}, body},
		{"/audio/transcriptions", 200, http.Header{"X-Request-Id": {"gen-x"}}, `{"text":"ok"}`},
		{"/embeddings", 200, nil, `{"id":"gen-x","data":[]}`},
		{"/chat/completions", 200, nil, body},
		{"/chat/completions", 200, nil, `{"id":"gen-x","model":"unit/sample","choices":[{"message":{"content":[{"type":"image_url","url":"private"}],"reasoning":"ok"}}]}`},
		{"/chat/completions", 200, nil, `{"id":"gen-x","model":"unit/sample","choices":[{"message":{"content":"ok"},"finish_reason":null}]}`},
		{"/chat/completions", 200, nil, `{"id":"gen-x","model":"unit/sample","status":"running","error":"private"}`},
		{"/chat/completions", 200, nil, `{"id":"gen-x","model":"unit/sample","choices":[{"message":{"role":"user","content":"ok"}}]}`},
		{"/decisions", 200, nil, `{"id":"gen-x","model":"unit/sample","answers":{}}`},
		{"/embeddings", 200, nil, `{"id":"gen-x","model":"unit/sample","data":[{"embedding":[1,"private"]}]}`},
		{"/rerank", 200, nil, `{"id":"gen-x","model":"unit/sample","results":[null]}`},
		{"/audio/transcriptions", 200, nil, `{"id":"gen-x","text":{"api_key":"private"}}`},
		{"/unknown", 200, nil, body},
	} {
		if r, b, err := ParseResponse(tc.path, receiptFixtureModel, tc.status, tc.header, []byte(tc.body)); err == nil || b != nil || r.Cost != "" || r.Status != "" {
			t.Error("ambiguous identity, incomplete result or wrong status accepted")
		}
	}
}

func TestResponseGenerationLookup(t *testing.T) {
	const data = `{"data":{"id":"gen-unit","model":"unit/sample-20240414","is_byok":false,"total_cost":1e-7,"upstream_inference_cost":9,"native_tokens_prompt":5,"tokens_prompt":7,"tokens_completion":2,"cancelled":true}}`
	r, b, err := ParseResponse("/generation", receiptFixtureModel, 200, nil, []byte(data))
	if err != nil || b != nil || r.Status != "cancelled" || r.Cost != "0.0000001" || r.InputTokens != 5 || r.OutputTokens != 2 || r.ID != "gen-unit" {
		t.Fatal("generation lookup did not use the confirmed amount and native counts")
	}
	for _, changed := range []string{
		strings.Replace(data, "unit/sample", "other/sample", 1),
		strings.Replace(data, "false", "true", 1),
		strings.Replace(data, `"is_byok":false,`, "", 1),
		strings.Replace(data, `"id":"gen-unit",`, "", 1),
		strings.Replace(data, "1e-7", "-1", 1),
		strings.Replace(data, "true", `"true"`, 1),
		strings.Replace(data, "1e-7", `1e-7,"cost":0`, 1),
	} {
		if r, b, err := ParseResponse("/generation", receiptFixtureModel, 200, nil, []byte(changed)); err == nil || b != nil || r.Cost != "" {
			t.Error("unverified generation accepted")
		}
	}
}

func TestResponseJobStates(t *testing.T) {
	const poll = "https://region.invalid/api/v1/videos/gen-unit"
	for _, tc := range []struct {
		path                string
		status              int
		fields, state, cost string
		outputs             int
	}{
		{"/videos", 202, `"status":"pending"`, "running", "", 0},
		{"/videos", 202, `"status":"completed"`, "running", "", 0},
		{"/videos/gen-unit", 200, `"status":"in_progress"`, "running", "", 0},
		{"/videos/gen-unit", 200, `"status":"completed","expires_at":12345,"urls":["https://files.invalid/x?private"],"unsigned_urls":["https://region.invalid/file"]`, "completed", "1", 1},
		{"/videos/gen-unit", 200, `"status":"completed","unsigned_urls":["https://region.invalid/file"]`, "completed", "1", 1},
		{"/videos/gen-unit", 200, `"status":"failed","error":"private"`, "failed", "1", 0},
		{"/videos/gen-unit", 200, `"status":"expired"`, "expired", "1", 0},
		{"/videos/gen-unit", 200, `"status":"cancelled"`, "cancelled", "1", 0},
		{"/audio/speech/jobs/gen-unit", 200, `"status":"completed","url":"https://files.invalid/audio?private"`, "completed", "1", 1},
		{"/images/jobs/gen-unit", 200, `"status":"completed","urls":["https://files.invalid/x?private","https://files.invalid/y?private"]`, "completed", "1", 2},
	} {
		body := `{"id":"gen-unit","generation_id":"gen-unit","usage":{"cost":1},` + tc.fields
		if strings.HasPrefix(tc.path, "/videos") {
			body += `,"polling_url":"` + poll + `"`
		}
		r, b, err := ParseResponse(tc.path, receiptFixtureModel, tc.status, nil, []byte(body+"}"))
		if err != nil || b != nil || r.ID != "gen-unit" || r.Status != tc.state || r.Cost != tc.cost || r.Outputs != tc.outputs {
			t.Errorf("%s expected %s", tc.path, tc.state)
		}
		if strings.HasPrefix(tc.path, "/videos") && r.PollOrigin != "https://region.invalid" || strings.Contains(body, "expires_at") && r.ExpiresAt != 12345 {
			t.Error("poll origin or expiry mismatch")
		}
	}
	for _, body := range []string{
		`{"id":"gen-other","status":"pending"}`,
		`{"id":"gen-unit","status":"unknown"}`,
		`{"id":"gen-unit","status":"completed","urls":[]}`,
		`{"id":"gen-unit","status":"completed","urls":["https://files.invalid/x"],"unsigned_urls":[]}`,
		`{"id":"gen-unit","status":"completed","urls":["file:///output"]}`,
		`{"id":"gen-unit","status":"pending","polling_url":"https://region.invalid/api/v1/videos/other"}`,
		`{"id":"gen-unit","status":"pending","polling_url":"https://region.invalid/api/v1/videos/gen-unit?private"}`,
		`{"id":"gen-unit","status":"pending","polling_url":"https://private@region.invalid/api/v1/videos/gen-unit"}`,
	} {
		if r, b, err := ParseResponse("/videos/gen-unit", receiptFixtureModel, 200, nil, []byte(body)); err == nil || b != nil || r.Cost != "" || r.PollOrigin != "" {
			t.Error("unverified job accepted")
		}
	}
}

func TestResponseBillableChatFailure(t *testing.T) {
	body := []byte(`{"id":"gen-unit","model":"unit/sample","choices":[{"finish_reason":"content_filter","error":"private"}],"usage":{"cost":1}}`)
	r, b, err := ParseResponse("/chat/completions", receiptFixtureModel, 200, nil, body)
	if err != nil || b != nil || r.Status != "failed" || r.Cost != "1" {
		t.Fatal("failure lost billing evidence or exposed diagnostics")
	}
}

func TestResponseEmbeddingCase(t *testing.T) {
	for _, tc := range []struct {
		path, model, body string
		want              bool
	}{
		{"/embeddings", "unit/sample", `{"id":"gen-x","model":"unit/Sample","data":[{"embedding":[1]}]}`, true},
		{"/generation", "unit/Sample", `{"data":{"id":"gen-x","model":"unit/sample","api_type":"embeddings","is_byok":false,"total_cost":0}}`, true},
		{"/generation", "unit/Sample", `{"data":{"id":"gen-x","model":"unit/sample","api_type":"video","is_byok":false,"total_cost":0}}`, false},
		{"/audio/transcriptions", "unit/sample", `{"id":"gen-x","model":"unit/Sample","text":"ok"}`, false},
		{"/embeddings", "unit/sample", `{"id":"gen-x","model":"unit/ſample","data":[{"embedding":[1]}]}`, false},
		{"/embeddings", "unit/sample", `{"id":"gen-x","model":"other/Sample","data":[{"embedding":[1]}]}`, false},
	} {
		r, _, err := ParseResponse(tc.path, tc.model, 200, nil, []byte(tc.body))
		if (err == nil) != tc.want || tc.want && r.Model != tc.model {
			t.Error("unexpected case folding for receipt")
		}
	}
}

func TestResponseGenerationStates(t *testing.T) {
	for _, tc := range []struct {
		fields, status, cost string
	}{
		{`"status":"running"`, "running", ""},
		{`"status":"queued","cancelled":false`, "running", ""},
		{`"status":"pending","finish_reason":null`, "running", ""},
		{`"status":"in_progress"`, "running", ""},
		{`"status":"processing"`, "running", ""},
		{`"finish_reason":"running"`, "running", ""},
		{`"api_type":"image","finish_reason":"complete","cancelled":false`, "completed", "1"},
		{`"api_type":"image","status":"running","finish_reason":"complete"`, "", ""},
		{`"api_type":"image","finish_reason":"complete","cancelled":true`, "", ""},
		{`"api_type":"image","finish_reason":"complete","error":"failed"`, "", ""},
		{`"api_type":"image","status":"complete"`, "", ""},
		{`"api_type":"video","finish_reason":"complete"`, "", ""},
		{`"status":"completed","finish_reason":"stop"`, "completed", "1"},
		{`"status":"failed","finish_reason":"error"`, "failed", "1"},
		{`"status":"cancelled","cancelled":true`, "cancelled", "1"},
		{`"status":"expired"`, "expired", "1"},
		{`"status":"unknown"`, "", ""},
		{`"status":null`, "", ""},
		{`"status":false`, "", ""},
		{`"status":"running","finish_reason":"stop"`, "", ""},
		{`"status":"failed","cancelled":true`, "", ""},
		{`"status":"cancelled","cancelled":false`, "", ""},
		{`"status":"completed","error":"private"`, "", ""},
		{`"status":"completed","finish_reason":"error"`, "", ""},
		{`"status":"queued","cancelled":true`, "", ""},
		{`"status":"pending","error":"private"`, "", ""},
	} {
		body := []byte(`{"data":{"id":"gen-unit","model":"unit/sample","is_byok":false,"total_cost":1,` + tc.fields + `}}`)
		r, b, err := ParseResponse("/generation", receiptFixtureModel, 200, nil, body)
		if (err != nil) != (tc.status == "") || b != nil || r.Status != tc.status || r.Cost != tc.cost {
			t.Errorf("unexpected handling of %s", tc.fields)
		}
	}
}

func TestResponseGenerationEnvelopeConflict(t *testing.T) {
	body := []byte(`{"status":"running","data":{"id":"gen-unit","model":"unit/sample","is_byok":false,"total_cost":1,"status":"completed"}}`)
	r, b, err := ParseResponse("/generation", receiptFixtureModel, 200, nil, body)
	if err == nil || b != nil || r.Status != "" || r.Cost != "" {
		t.Fatal("conflicting envelope and generation states accepted")
	}
}
