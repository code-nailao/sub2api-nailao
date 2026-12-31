package hub

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
)

func catalogPages(entries ...string) map[string][]byte {
	pages := map[string][]byte{}
	for _, path := range CatalogPaths() {
		pages[path] = []byte(`{"data":[]}`)
	}
	pages[allModelsPath] = []byte(`{"data":[` + strings.Join(entries, ",") + `]}`)
	return pages
}

func catalogRow(kind, endpoint string) string {
	return fmt.Sprintf(`{"id":"sample/%s","name":"Model","architecture":{"input_modalities":["text","image","audio"],"output_modalities":["%s"]},"endpoints":["/api/v1/%s"],"context_length":2000000,"top_provider":{"max_completion_tokens":200000},"pricing":{"prompt":"0","completion":"0"}}`, kind, kind, endpoint)
}

func TestParseCatalogIntersectsEndpointsAndParameters(t *testing.T) {
	pages := catalogPages(catalogRow(Image, "images"), catalogRow(Video, "videos"), catalogRow(Speech, "audio/speech"),
		catalogRow(Transcription, "audio/transcriptions"), catalogRow(Decisions, "decisions"), catalogRow(Embeddings, "embeddings"),
		catalogRow(Rerank, "rerank"), catalogRow(Text, "chat/completions"))
	pages[imageModelsPath] = []byte(`{"data":[{"id":"sample/image","input_modalities":[{"type":"text"},{"type":"image","supported_inputs":{"references":{"min":1,"max":12}}}],
	"output_modalities":[{"type":"image"}],"supported_parameters":{"size":{"type":"boolean"},"quality":{"values":["high"]},"output_format":{"values":["jpeg","unsupported"]},"resolution":{"values":["1K"]}}}]}`)
	pages[videoModelsPath] = []byte(`{"data":[{"id":"sample/video","input_modalities":[{"type":"text"},{"type":"image","supported_inputs":{"role":{"values":["first_frame","last_frame"]}}},{"type":"video"}],
	"output_modalities":[{"type":"video"}],"required_input_modalities":["image"],"supported_durations":[-1,6,121],"supported_frame_images":["first_frame","last_frame"],"generate_audio":true,
	"supported_resolutions":["720p"],"supported_aspect_ratios":["16:9"],"supported_sizes":["1280x720"],"pricing_skus":{"duration_seconds_720p":"3"}}]}`)
	pages[speechModelsPath] = []byte(`{"data":[{"id":"sample/speech","input_modalities":[{"type":"text","max_characters":400}],
	"output_modalities":[{"type":"speech","supported_parameters":{"response_format":{"values":["wav"]},"voice":{"values":["Test Voice","<unsafe>"]},"speed":{"min":0.5,"max":2}}}]}]}`)
	pages[transcriptionModelsPath] = []byte(`{"data":[{"id":"sample/transcription","input_modalities":[{"type":"audio"}],"output_modalities":[{"type":"transcription","supported_parameters":{"response_format":{"values":["json"]}}}]}]}`)
	models, err := ParseCatalog(pages)
	if err != nil || len(models) != 8 {
		t.Fatalf("missing discovery results: %d, err=%v", len(models), err)
	}
	for _, m := range models {
		p := m.Params
		if m.Enabled || m.Verified || m.MaxCost != "" || !m.Available || m.ID != "sample/"+m.Capability {
			t.Fatal("unreviewed model may not be published")
		}
		switch m.Capability {
		case Image:
			if p.MinImages != 1 || p.MaxImages != 12 || !p.AllowSize || !slices.Equal(p.Qualities, []string{"high"}) || !slices.Equal(p.Formats, []string{"jpeg"}) || !slices.Equal(p.Resolutions, []string{"1K"}) {
				t.Fatal("wrong image parameters")
			}
		case Video:
			if !slices.Equal(p.Durations, []int{6}) || !p.GenerateAudio || !slices.Equal(p.Frames, []string{"first_frame", "last_frame"}) || !slices.Contains(p.Inputs, Image) || !slices.Contains(p.RequiredInputs, Image) || m.Pricing["duration_seconds_720p"] != "3" {
				t.Fatal("wrong video constraints")
			}
		case Speech:
			if p.MaxInput != 400 || p.MinSpeed != 0.5 || p.MaxSpeed != 2 || !slices.Equal(p.Voices, []string{"Test Voice"}) || !slices.Equal(p.Formats, []string{"wav"}) {
				t.Fatal("wrong speech parameters")
			}
		case Transcription:
			if len(p.Formats) != 0 || !slices.Equal(p.Inputs, []string{"audio"}) {
				t.Fatal("transcript output format is not the audio input format")
			}
		default:
			if p.MaxInput != 1000000 || !slices.Equal(p.Inputs, []string{Text, Image}) || p.Stream != (m.Capability == Text) || (p.Stream && p.MaxTokens != 131072) {
				t.Fatal("incorrect text limits")
			}
		}
	}
}

func TestParseCatalogRejectsUnknownAndAmbiguousPages(t *testing.T) {
	row := catalogRow(Text, "chat/completions")
	for _, body := range []string{
		`{}`, `{"data":null}`, `{"data":[],"error":{"code":1}}`, `{"data":[{}]}`, `{"data":[]}{}`, `{"data":[],"data":[]}`,
		`{"data":[` + row + "," + row + `]}`, `{"data":[` + strings.Replace(row, `"prompt":"0"`, `"prompt":"unsafe"`, 1) + `]}`,
	} {
		pages := catalogPages()
		pages[allModelsPath] = []byte(body)
		if _, err := ParseCatalog(pages); err == nil {
			t.Error("malformed catalog accepted")
		}
	}
	pages := catalogPages()
	if out, err := ParseCatalog(pages); err != nil || out == nil || len(out) != 0 {
		t.Fatal("a valid empty catalog must be actionable")
	}
	delete(pages, imageModelsPath)
	if _, err := ParseCatalog(pages); err == nil {
		t.Fatal("missing page accepted")
	}
}

func TestParseCatalogIgnoresUnsupportedAndWithdrawnOffers(t *testing.T) {
	row := catalogRow(Text, "chat/completions")
	for _, entry := range []string{
		catalogRow(Text, "batches"), catalogRow(Decisions, "chat/completions"), catalogRow(Image, "images"), catalogRow("other", "chat/completions"),
		strings.Replace(row, `["text"]`, `["text","image"]`, 1),
		strings.Replace(row, "sample/text", "~sample/text", 1),
		strings.Replace(row, "sample/text", "sample/../text", 1),
		strings.Replace(row, "sample/text", "sample/"+strings.Repeat("a", 94), 1),
		strings.Replace(row, `"prompt":"0"`, `"prompt":"-1"`, 1),
	} {
		if out, err := ParseCatalog(catalogPages(entry)); err != nil || len(out) != 0 {
			t.Error("ineligible offer discovered")
		}
	}
}

func TestParseCatalogPreservesOnlySafePriceDimensions(t *testing.T) {
	digest := func(price string) string {
		t.Helper()
		entry := strings.Replace(catalogRow(Rerank, "rerank"), `"prompt":"0","completion":"0"`, price, 1)
		models, err := ParseCatalog(catalogPages(entry))
		if err != nil || len(models) != 1 {
			t.Fatalf("parse pricing failed: %v", err)
		}
		m := models[0]
		encoded, _ := json.Marshal(m)
		if strings.Contains(string(encoded), "private") || len(m.Pricing["_digest"]) != 64 {
			t.Fatal("unexpected raw metadata")
		}
		if !maps.Equal(PublicPricing(m.Pricing), map[string]string{"request": ""}) {
			t.Fatal("private or zero price dimension exposed")
		}
		return m.Pricing["_digest"]
	}
	a := digest(`"request":"3","prompt":"0","overrides":[{"private":1,"tier":2}]`)
	if a != digest(`"prompt":"0","overrides":[{"tier":2,"private":1}],"request":"3"`) {
		t.Fatal("key order invalidated the review")
	}
	if a == digest(`"request":"3","prompt":"0","overrides":[{"private":1,"tier":3}]`) {
		t.Fatal("tier change did not invalidate the review")
	}
}

func TestParseCatalogReviewTracksVersionAndCapabilityChanges(t *testing.T) {
	parse := func(metadata string) Model {
		t.Helper()
		row := strings.Replace(catalogRow(Text, "chat/completions"), "{", "{"+metadata+",", 1)
		models, err := ParseCatalog(catalogPages(row))
		if err != nil || len(models) != 1 {
			t.Fatalf("parse single model failed: %v", err)
		}
		return models[0]
	}
	current := parse(`"canonical_slug":"sample/one","supported_parameters":["b","a"],"latency":10`)
	reordered := parse(`"canonical_slug":"sample/one","supported_parameters":["a","b"],"latency":20`)
	revised := parse(`"canonical_slug":"sample/two","supported_parameters":["b","a"]`)
	restricted := parse(`"canonical_slug":"sample/one","supported_parameters":["a"]`)
	if !sameOffer(current, reordered) || sameOffer(current, revised) || sameOffer(current, restricted) {
		t.Fatal("review fingerprint does not match effective version and constraints")
	}
}

func TestCatalogEmbeddingReceiptsMustBeUnambiguous(t *testing.T) {
	row := catalogRow(Embeddings, "embeddings")
	other := strings.Replace(row, "sample/embeddings", "sample/Embeddings", 1)
	mixed, err := ParseCatalog(catalogPages(row, other, catalogRow(Text, "chat/completions")))
	if err != nil || len(mixed) != 1 || mixed[0].Capability != Text {
		t.Fatalf("ambiguous embedding ID accepted, err=%v", err)
	}
}
