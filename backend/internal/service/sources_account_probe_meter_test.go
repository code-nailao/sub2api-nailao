//go:build unit

package service

import (
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/tidwall/gjson"
)

func TestProbeUsagePreservesInclusiveInput(t *testing.T) {
	for _, tc := range []struct {
		name string
		chat bool
		raw  string
		want string
	}{
		{"chat", true, `{"prompt_tokens":12,"completion_tokens":3,"total_tokens":15,
			"prompt_tokens_details":{"cached_tokens":7,"audio_tokens":0},
			"completion_tokens_details":{"reasoning_tokens":2,"accepted_prediction_tokens":0,"rejected_prediction_tokens":0}}`,
			`{"input_tokens":12,"output_tokens":3,"total_tokens":15,"cache_read_tokens":7}`},
		{"responses", false, `{"input_tokens":12,"output_tokens":3,"total_tokens":15,
			"input_tokens_details":{"cached_tokens":7,"cache_write_tokens":5},
			"output_tokens_details":{"reasoning_tokens":3}}`,
			`{"input_tokens":12,"output_tokens":3,"total_tokens":15,"cache_read_tokens":7,"cache_write_tokens":5}`},
		{"matching aliases", true, `{"prompt_tokens":12,"input_tokens":12,"completion_tokens":3,
			"output_tokens":3,"total_tokens":15,"cache_read_input_tokens":7,"cache_read_tokens":7,
			"prompt_cache_hit_tokens":7,"prompt_cache_miss_tokens":5,"cached_tokens":7,
			"cache_creation_input_tokens":1,"cache_write_input_tokens":1,
			"prompt_tokens_details":{"cached_tokens":7,"cache_creation_tokens":1},
			"input_tokens_details":{"cached_tokens":7,"cache_write_tokens":1}}`,
			`{"input_tokens":12,"output_tokens":3,"total_tokens":15,"cache_read_tokens":7,"cache_write_tokens":1}`},
		{"explicit zero", false, `{"input_tokens":1,"output_tokens":0,"total_tokens":1,
			"cache_read_input_tokens":0,"cache_creation_input_tokens":0}`,
			`{"input_tokens":1,"output_tokens":0,"total_tokens":1,"cache_read_tokens":0,"cache_write_tokens":0}`},
		{"write only", true, `{"prompt_tokens":4,"completion_tokens":1,"total_tokens":5,"cache_creation_input_tokens":2}`,
			`{"input_tokens":4,"output_tokens":1,"total_tokens":5,"cache_write_tokens":2}`},
		{"miss alone cannot imply reads", true, `{"prompt_tokens":8,"completion_tokens":2,"total_tokens":10,"prompt_cache_miss_tokens":5}`,
			`{"input_tokens":8,"output_tokens":2,"total_tokens":10}`},
		{"missing cache", false, `{"input_tokens":1,"output_tokens":2,"total_tokens":3}`,
			`{"input_tokens":1,"output_tokens":2,"total_tokens":3}`},
		{"prediction split at limit", true, `{"prompt_tokens":0,"completion_tokens":9223372036854775807,
			"total_tokens":9223372036854775807,"completion_tokens_details":{
			"accepted_prediction_tokens":9223372036854775806,"rejected_prediction_tokens":1}}`,
			`{"input_tokens":0,"output_tokens":9223372036854775807,"total_tokens":9223372036854775807}`},
		{"partial prediction details", false, `{"input_tokens":1,"output_tokens":2,"total_tokens":3,
			"output_tokens_details":{"rejected_prediction_tokens":2}}`,
			`{"input_tokens":1,"output_tokens":2,"total_tokens":3}`},
		{"exact beyond float precision", false, `{"input_tokens":9007199254740993,"output_tokens":2,
			"total_tokens":9007199254740995,"cached_tokens":9007199254740993}`,
			`{"input_tokens":9007199254740993,"output_tokens":2,"total_tokens":9007199254740995,"cache_read_tokens":9007199254740993}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u := parseProbeUsage(gjson.Parse(tc.raw), tc.chat)
			if !u.valid() {
				t.Fatal("expected a valid usage")
			}
			encoded, err := json.Marshal(u)
			if err != nil || string(encoded) != tc.want {
				t.Fatal("incorrect usage projection")
			}
		})
	}
}

func TestProbeUsageRejectsAmbiguousCounters(t *testing.T) {
	const base = `{"input_tokens":8,"output_tokens":2,"total_tokens":10`
	for name, extra := range map[string]string{
		"deep object":          `"extra":` + strings.Repeat(`{"k":`, 256) + `0` + strings.Repeat("}", 256),
		"write exceeds misses": `"prompt_cache_miss_tokens":1,"cache_write_tokens":2`,
		"duplicate":            `"input_tokens":8`,
		"escaped duplicate":    `"\u0069nput_tokens":8`,
		"duplicate nested":     `"input_tokens_details":{"cached_tokens":1,"cached_tokens":1}`,
		"duplicate details":    `"input_tokens_details":{},"input_tokens_details":{}`,
		"input conflict":       `"prompt_tokens":9`,
		"output conflict":      `"completion_tokens":1`,
		"read conflict":        `"cached_tokens":0,"input_tokens_details":{"cached_tokens":2}`,
		"write conflict":       `"cache_creation_input_tokens":1,"prompt_tokens_details":{"cache_write_tokens":0}`,
		"nested conflict":      `"prompt_tokens_details":{"cached_tokens":0},"input_tokens_details":{"cached_tokens":1}`,
		"miss conflict":        `"prompt_cache_hit_tokens":4,"prompt_cache_miss_tokens":3`,
		"read overflow":        `"cache_read_input_tokens":9`,
		"write overflow":       `"cache_creation_input_tokens":9`,
		"combined overflow":    `"cached_tokens":5,"cache_write_tokens":4`,
		"null alias":           `"cached_tokens":0,"cache_read_input_tokens":null`,
		"null details":         `"input_tokens_details":null`,
		"array details":        `"input_tokens_details":[]`,
		"invalid output":       `"output_tokens_details":{"reasoning_tokens":3}`,
		"prediction split":     `"output_tokens_details":{"accepted_prediction_tokens":1,"rejected_prediction_tokens":2}`,
		"split across aliases": `"output_tokens_details":{"accepted_prediction_tokens":2},"completion_tokens_details":{"rejected_prediction_tokens":1}`,
		"wrong scope":          `"output_tokens_details":{"cached_tokens":1}`,
		"unknown state":        `"status":"pending"`,
		"unknown counter":      `"unknown_tokens":1`,
		"unknown nesting":      `"input_tokens_details":{"unrecognized":{"cached_tokens":1}}`,
		"unrelated modality":   `"prompt_tokens_details":{"audio_tokens":1}`,
		"deep":                 `"extra":` + strings.Repeat("[", 1000) + strings.Repeat("]", 1000),
		"oversize":             `"cached_tokens":0` + strings.Repeat(" ", 4096),
	} {
		t.Run(name, func(t *testing.T) {
			if parseProbeUsage(gjson.Parse(base+","+extra+"}"), false) != nil {
				t.Fatal("accepted ambiguous usage")
			}
		})
	}
}

func TestProbeUsageRejectsMissingOrInvalidNumbers(t *testing.T) {
	const chat = `{"prompt_tokens":8,"completion_tokens":2,"total_tokens":10}`
	const responses = `{"input_tokens":8,"output_tokens":2,"total_tokens":10}`
	if parseProbeUsage(gjson.Parse(chat), false) != nil || parseProbeUsage(gjson.Parse(responses), true) != nil {
		t.Fatal("wrong protocol accepted")
	}
	for _, raw := range []string{
		"", "null", "[]", "{}", responses + "{}", responses[:len(responses)-1],
		`{"input_tokens":8,"output_tokens":2}`,
		`{"output_tokens":2,"total_tokens":2}`,
		`{"input_tokens":8,"total_tokens":8}`,
		`{"input_tokens":8,"output_tokens":2,"total_tokens":12}`,
		`{"input_tokens":9007199254740993,"output_tokens":0,"total_tokens":9007199254740992}`,
		`{"input_tokens":9223372036854775807,"output_tokens":1,"total_tokens":9223372036854775808}`,
		`{"input_tokens":0,"output_tokens":9223372036854775807,"total_tokens":9223372036854775807,
			"output_tokens_details":{"accepted_prediction_tokens":9223372036854775807,"rejected_prediction_tokens":1}}`,
		`{"input_tokens":9007199254740993,"output_tokens":0,"total_tokens":9007199254740993,"cached_tokens":9007199254740993,"cache_read_tokens":9007199254740992}`,
		`{"input_tokens":8,"output_tokens":2,"total_tokens":10,"prompt_tokens":null}`,
	} {
		if parseProbeUsage(gjson.Parse(raw), false) != nil {
			t.Fatal("accepted missing or invalid totals")
		}
	}
	for _, bad := range []string{"-1", "-0", "0.0", "0e0", "null", "true", `"0"`, "{}", "[]", "9223372036854775808"} {
		for _, field := range []string{"prompt_tokens", "completion_tokens", "total_tokens", "cache_read_input_tokens", "cache_creation_input_tokens"} {
			raw := `{"prompt_tokens":0,"completion_tokens":0,"total_tokens":0,"cache_read_input_tokens":0,"cache_creation_input_tokens":0}`
			raw = strings.Replace(raw, `"`+field+`":0`, `"`+field+`":`+bad, 1)
			if parseProbeUsage(gjson.Parse(raw), true) != nil {
				t.Fatal("accepted invalid numeric field")
			}
		}
	}
}

func TestProbeUsageValidBounds(t *testing.T) {
	negative, one, limit := int64(-1), int64(1), int64(math.MaxInt64)
	for _, u := range []*ProbeUsage{
		nil, {InputTokens: -1}, {OutputTokens: -1}, {TotalTokens: -1},
		{InputTokens: limit, OutputTokens: 1, TotalTokens: math.MinInt64},
		{InputTokens: limit, TotalTokens: limit, CacheReadTokens: &limit, CacheWriteTokens: &one},
		{CacheReadTokens: &negative}, {CacheWriteTokens: &negative},
	} {
		if u.valid() {
			t.Fatal("accepted invalid stored usage")
		}
	}
	if !(&ProbeUsage{InputTokens: limit - 1, OutputTokens: 1, TotalTokens: limit, CacheReadTokens: &one}).valid() {
		t.Fatal("rejected exact int64 boundary")
	}
}
