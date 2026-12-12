package service

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/pkg/claude"
)

func BenchmarkAnthropicBetaMessageSanitizerLargeBody(b *testing.B) {
	const message = ` {"role":"user", "content":[{"type":"text", "text":"` +
		`PLACEHOLDER` + `\n\u003c<&>"}]} `
	longMessage := strings.Replace(message, "PLACEHOLDER", strings.Repeat("x", 8<<10), 1)
	history := strings.Repeat(longMessage+",", 127) + longMessage
	for _, tc := range []struct {
		name    string
		control string
		changed bool
	}{
		{name: "top_level_effort_only"},
		{name: "strip_message_controls", control: `{"role":"system","output_config":{"effort":"low"},"content":[]},` +
			`{"role":"assistant","output_config":{"effort":"low"},"content":"first<&>"},`, changed: true},
	} {
		b.Run(tc.name, func(b *testing.B) {
			body := []byte(`{"model":"claude-test","output_config":{"effort":"high"},"messages":[` + tc.control + history + `]}`)
			b.SetBytes(int64(len(body)))
			b.ReportAllocs()
			for b.Loop() {
				_, changed := sanitizeAnthropicBodyForBetaTokens(body, "")
				if changed != tc.changed {
					b.Fatal("unexpected result")
				}
			}
		})
	}
}

func TestAnthropicBetaMessageSanitizerKeepsOutboundBytes(t *testing.T) {
	const input = " \t" + `{"model":"claude-test", "output_config":{"effort":"high"}, "messages" : [` +
		`  {"content": "写代码<&>` + "\u2028\u2029" + `", "role": "user"},` +
		`  {"role":"system", "output_config":{"effort":"low"}, "content":[]},` +
		`  {"role":"assistant", "output_\u0063onfig":{"effort":"medium"}, "content":"keep"},` +
		`  false, null, "untouched", 12.5` +
		`] , "metadata":{"kept":true}}` + "\n"
	const want = " \t" + `{"model":"claude-test", "output_config":{"effort":"high"}, "messages" : ` +
		`[{"content":"写代码\u003c\u0026\u003e\u2028\u2029","role":"user"},{"role":"assistant","content":"keep"},false,null,"untouched",12.5]` +
		` , "metadata":{"kept":true}}` + "\n"

	body := []byte(input)
	out, changed := stripAnthropicMessageOutputConfigUnlessBeta(body, "")
	if !changed || string(out) != want {
		t.Fatalf("outbound body changed: got %q (changed %v), want %q", out, changed, want)
	}
	if string(body) != input {
		t.Fatal("sanitizer mutated the input used by retries")
	}
	body[2] = '!'
	if string(out) != want {
		t.Fatal("rewritten body aliases the input")
	}
}

func TestAnthropicBetaMessageSanitizerPreservesNoOpAndEmptyHistory(t *testing.T) {
	for _, tc := range []struct {
		name   string
		input  string
		header string
		out    string
	}{
		{name: "top-level effort only", input: `{"messages":[{"role":"user","content":"output_config"}],"output_config":{"effort":"high"}}`},
		{name: "malformed messages", input: `{"messages":[{"role":"assistant","output_config":null},]}`},
		{name: "authorized message control", input: `{"messages":[{"role":"system","output_config":null}]}`, header: claude.BetaPerTurnControl},
		{name: "all messages removed", input: `{"messages":[{"role":"system","output_config":null}]}`, out: `{"messages":[]}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := []byte(tc.input)
			out, changed := stripAnthropicMessageOutputConfigUnlessBeta(body, tc.header)
			if tc.out != "" {
				if !changed || string(out) != tc.out {
					t.Fatalf("got %q (changed %v), want %q", out, changed, tc.out)
				}
				return
			}
			if changed || !bytes.Equal(out, body) || &out[0] != &body[0] {
				t.Fatalf("expected original buffer, got %q (changed %v)", out, changed)
			}
		})
	}
}
