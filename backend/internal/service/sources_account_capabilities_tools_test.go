//go:build unit

package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai_compat"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const capabilityClockCall = `{"type":"clock_call","id":"cc_example","call_id":"call_time"}`

func capabilityMessage(answer string) string {
	return fmt.Sprintf(`{"type":"message","role":"assistant","content":[{"type":"output_text","text":%q}]}`, answer)
}

func capabilityVideoCall(id string, audio bool) string {
	modes := `["frames"]`
	if audio {
		modes = `["frames","audio"]`
	}
	return fmt.Sprintf(`{"type":"video_read_call","id":"read_example","call_id":"call_read","execution":"client","video_id":%q,"start_seconds":0,"end_seconds":1,"modalities":%s,"frames":{"fps":4},"compression":0.05,"status":"completed"}`, id, modes)
}

func capabilityMetadataCall(id string) string {
	return fmt.Sprintf(`{"type":"video_metadata_call","id":"meta_example","call_id":"call_meta","execution":"client","video_id":%q}`, id)
}

func capabilityTurn(t *testing.T, r *http.Request, model string) gjson.Result {
	t.Helper()
	require.Nil(t, r.GetBody)
	require.True(t, HTTPUpstreamRedirectsDisabled(r.Context()))
	require.Equal(t, "/v1/responses", r.URL.Path)
	require.Equal(t, "Bearer fixture-key", r.Header.Get("Authorization"))
	data, err := io.ReadAll(r.Body)
	require.NoError(t, err)
	require.Less(t, len(data), capabilityMaxBody)
	root := gjson.ParseBytes(data)
	require.Equal(t, model, root.Get("model").Str)
	require.Equal(t, "false", root.Get("store").Raw)
	require.True(t, root.Get("stream").Bool())
	require.Equal(t, "96", root.Get("max_output_tokens").Raw)
	for _, field := range []string{"previous_response_id", "conversation", "session_id", "background", "messages"} {
		require.False(t, root.Get(field).Exists(), field)
	}
	for _, text := range []string{"resp_mock", "fixture-key", "private", "https://", "file_id", "encrypted_content"} {
		require.NotContains(t, string(data), text)
	}
	return root
}

func TestAccountCapabilityControlledTools(t *testing.T) {
	for _, tc := range []struct {
		kind, stage     string
		metadata, wrong bool
	}{
		{"clock", "client_clock", false, false},
		{"clock", "client_clock", false, true},
		{"video", "frames", false, false},
		{"video", "frames", true, true},
		{"video_audio", "frames", true, false},
		{"video_audio", "frames", false, true},
	} {
		t.Run(fmt.Sprintf("%s/metadata=%t/wrong=%t", tc.kind, tc.metadata, tc.wrong), func(t *testing.T) {
			s, _, up := capabilityFixture()
			s.openaiGatewayService = &OpenAIGatewayService{}
			in := capabilityPreview(t, s, 1, "alias", tc.kind)
			maxTurns, calls := 3, 2
			if tc.kind == "clock" {
				maxTurns = 2
			}
			if tc.metadata {
				calls++
			}
			require.Equal(t, maxTurns, in.ConfirmMaxTurns)
			for _, limit := range []int{0, 1, maxTurns - 1, maxTurns + 1} {
				bad := in
				bad.ConfirmMaxTurns = limit
				_, err := s.CheckAccountCapability(t.Context(), 1, bad)
				require.Equal(t, "CAPABILITY_SELECTION", infraerrors.Reason(err))
			}
			require.Zero(t, up.calls.Load())

			var deadline time.Time
			var videoID, initial, call, answer string
			up.handle = func(r *http.Request) (*http.Response, error) {
				root := capabilityTurn(t, r, "actual")
				history := root.Get("input").Array()
				turn := int(up.calls.Load())
				require.LessOrEqual(t, turn, calls)
				require.Len(t, history, 2*turn-1)
				require.Equal(t, "user", history[0].Get("role").Str)
				end, ok := r.Context().Deadline()
				require.True(t, ok)
				if turn == 1 {
					deadline = end
					initial = history[0].Raw
					if tc.kind == "clock" {
						require.Equal(t, "clock", root.Get("tools.0.type").Str)
						call = capabilityClockCall
					} else {
						videoID = history[0].Get("content.0.video_id").Str
						require.NotEmpty(t, videoID)
						require.Equal(t, "client", history[0].Get("content.0.execution").Str)
						require.Equal(t, "video_read", root.Get("tools.0.type").Str)
						require.Equal(t, "client", root.Get("tools.0.execution").Str)
						call = capabilityVideoCall(videoID, tc.kind == "video_audio")
						if tc.metadata {
							call = capabilityMetadataCall(videoID)
						}
					}
					require.NotContains(t, root.Raw, "data:")
					event := capabilityFrame(`{"type":"response.output_item.done","output_index":1,"item":` + call + `}`)
					return newJSONResponse(200, event+capabilityTerminal(`{"type":"reasoning","summary":[],"encrypted_content":"private"},`+call)), nil
				}
				require.Equal(t, deadline, end)
				require.JSONEq(t, initial, history[0].Raw)
				replay, result := history[len(history)-2], history[len(history)-1]
				require.JSONEq(t, call, replay.Raw)
				require.Equal(t, replay.Get("type").Str+"_output", result.Get("type").Str)
				require.Equal(t, replay.Get("call_id").Str, result.Get("call_id").Str)
				require.NotEqual(t, replay.Get("id").Str, result.Get("id").Str)
				if tc.kind == "clock" {
					reading, err := time.Parse(time.RFC3339, result.Get("output").Str)
					require.NoError(t, err)
					answer = reading.UTC().Format("150405")
				} else {
					require.Equal(t, "client", result.Get("execution").Str)
					if tc.metadata {
						require.JSONEq(t, capabilityMetadataCall(videoID), history[1].Raw)
						require.Equal(t, "video_metadata_call_output", history[2].Get("type").Str)
						require.Equal(t, tc.kind == "video_audio", history[2].Get("output.has_audio").Bool())
						require.Equal(t, "4", history[2].Get("output.source_fps").Raw)
						require.Equal(t, "1", history[2].Get("output.duration_seconds").Raw)
						if turn == 2 {
							require.NotContains(t, root.Raw, "data:")
							call = capabilityVideoCall(videoID, tc.kind == "video_audio")
							return newJSONResponse(200, capabilityTerminal(call)), nil
						}
					}
					frames := result.Get("output.frames").Array()
					require.Len(t, frames, 4)
					for i, frame := range frames {
						require.Equal(t, (float64(i)+0.5)/4, frame.Get("timestamp_seconds").Float())
						answer += readCapabilityImage(t, frame.Get("image_url").Str, 1)
					}
					audio := result.Get("output.audio")
					if tc.kind == "video_audio" {
						require.Equal(t, "0", audio.Get("start_seconds").Raw)
						encoded, ok := strings.CutPrefix(audio.Get("audio_url").Str, "data:audio/wav;base64,")
						require.True(t, ok)
						tones := readCapabilityPCM(t, encoded, false, 4)
						// A frame-only answer must not pass the combined challenge.
						if !tc.wrong {
							answer += "-" + tones
						}
					} else {
						require.False(t, audio.Exists())
					}
				}
				if tc.wrong && tc.kind != "video_audio" {
					answer = "wrong"
				}
				return newJSONResponse(200, capabilityText(answer)), nil
			}
			report, err := s.CheckAccountCapability(t.Context(), 1, in)
			require.NoError(t, err)
			row := capabilityResult(t, report, tc.kind)
			require.Equal(t, tc.stage, row.Stage)
			require.Equal(t, calls, row.Turns)
			if tc.wrong {
				require.Equal(t, "wrong_answer", row.Status)
			} else {
				require.Equal(t, "passed", row.Status)
			}
			for _, other := range report.Results {
				if other.Capability != tc.kind {
					require.Equal(t, "untested", other.Status)
				}
			}
			raw, err := json.Marshal(report)
			require.NoError(t, err)
			for _, private := range []string{"private", "data:", "call_time", "call_read", "clip_", "2000-01-01T", `"` + answer + `"`} {
				require.NotContains(t, string(raw), private)
			}
			_, err = s.CheckAccountCapability(t.Context(), 1, capabilityPreview(t, s, 1, "alias2", tc.kind))
			require.Equal(t, "CAPABILITY_COOLDOWN", infraerrors.Reason(err))
			require.EqualValues(t, calls, up.calls.Load())
			require.False(t, s.openaiGatewayService.responsesCapabilities.active())
		})
	}
}

func TestAccountCapabilityNoAmbiguousToolFollowUp(t *testing.T) {
	clock := capabilityTerminal(capabilityClockCall)
	for name, stream := range map[string]string{
		"truncated":             strings.TrimSuffix(clock, "\n"),
		"failed":                clock + capabilityFrame(`{"type":"response.failed"}`),
		"unfinished":            capabilityFrame(`{"type":"response.output_item.done","item":` + capabilityClockCall + `}`),
		"unfinished call":       strings.Replace(clock, `"type":"clock_call"`, `"status":"in_progress","type":"clock_call"`, 1),
		"parallel":              capabilityTerminal(capabilityClockCall + "," + capabilityClockCall),
		"message mixed":         capabilityTerminal(capabilityClockCall + "," + capabilityMessage("guessed")),
		"wrong item":            capabilityFrame(`{"type":"response.output_item.added","item":{"type":"clock_call","call_id":"other"}}`) + clock,
		"wrong index":           capabilityFrame(`{"type":"response.output_item.done","output_index":1,"item":`+capabilityClockCall+`}`) + clock,
		"other response":        capabilityFrame(`{"type":"response.output_item.added","response_id":"resp_other","item":{"type":"clock_call"}}`) + clock,
		"extra arguments":       strings.Replace(clock, `"call_id":`, `"arguments":"ignored","call_id":`, 1),
		"file":                  strings.Replace(clock, `"call_id":`, `"file_id":"file_ignored","call_id":`, 1),
		"bad identifier":        strings.Replace(clock, "call_time", "https://fixture.invalid/", 1),
		"bound":                 strings.Replace(clock, `"status":`, `"previous_response_id":"parent","status":`, 1),
		"stored":                strings.Replace(clock, `"status":`, `"store":true,"status":`, 1),
		"project bound":         strings.Replace(clock, `"status":`, `"project_id":"bound","status":`, 1),
		"session bound":         strings.Replace(clock, `"status":`, `"session_id":"bound","status":`, 1),
		"empty error":           "event: error\ndata:\n\n" + clock,
		"mixed events":          ": keepalive\revent: error\n" + clock,
		"conflicting arguments": capabilityFrame(`{"type":"response.output_item.done","item":{"type":"clock_call","call_id":"call_time","id":"cc_example","arguments":"foreign"}}`) + clock,
		"mixed output":          capabilityFrame(`{"type":"response.output_text.delta","delta":"guess"}`) + clock,
		"duplicate":             strings.Replace(clock, `"call_id":`, `"call_id":"first","call_id":`, 1),
		"model changed":         strings.Replace(clock, `"status":`, `"model":"other","status":`, 1),
		"no receipt":            capabilityText("000000"),
		"other tool":            capabilityTerminal(`{"type":"function_call","name":"clock","call_id":"other","arguments":"{}"}`),
	} {
		t.Run(name, func(t *testing.T) {
			s, _, up := capabilityFixture()
			up.handle = func(*http.Request) (*http.Response, error) { return newJSONResponse(200, stream), nil }
			report, err := s.CheckAccountCapability(t.Context(), 1, capabilityPreview(t, s, 1, "alias", "clock"))
			require.NoError(t, err)
			require.NotEqual(t, "passed", capabilityResult(t, report, "clock").Status)
			require.EqualValues(t, 1, up.calls.Load())
		})
	}
	for _, kind := range []string{"video", "video_audio"} {
		q := newCapabilityChallenge("actual", APIProtocolResponses, kind)
		read := capabilityVideoCall(q.videoID, kind == "video_audio")
		for _, bad := range []string{
			capabilityVideoCall(q.videoID, kind != "video_audio"),
			strings.Replace(read, q.videoID, "other", 1),
			strings.Replace(read, `"client"`, `"server"`, 1),
			strings.Replace(read, `"fps":4`, `"fps":999`, 1),
			strings.Replace(read, `"fps":4`, `"fps":4,"url":"https://fixture.invalid/"`, 1),
			strings.Replace(read, `"frames"`, `"frames","extra"`, 1),
			strings.Replace(read, `"start_seconds":0`, `"start_seconds":-1`, 1),
			strings.Replace(read, `"end_seconds":1`, `"end_seconds":2`, 1),
			strings.Replace(read, `"video_id":`, `"file_id":"file_ignored","video_id":`, 1),
			strings.Replace(read, `"video_id":`, `"arguments":{},"video_id":`, 1),
		} {
			require.Equal(t, "wrong_answer", q.grade(200, []byte(capabilityTerminal(bad))))
			require.Empty(t, q.answer)
		}
		metadata := capabilityTerminal(capabilityMetadataCall(q.videoID))
		require.Equal(t, capabilityContinue, q.grade(200, []byte(metadata)))
		require.Equal(t, "wrong_answer", q.grade(200, []byte(metadata)))
		require.Equal(t, "unknown", q.grade(200, []byte(capabilityTerminal(strings.Replace(read, "call_read", "call_meta", 1)))))
		require.Equal(t, capabilityContinue, q.grade(200, []byte(capabilityTerminal(strings.Replace(read, `"execution":"client",`, "", 1)))))
		require.Equal(t, "client", gjson.GetBytes(q.body, "input.3.execution").Str)
		require.Equal(t, "unknown", q.grade(200, []byte(capabilityTerminal(read)))) // never re-read
	}
}

func TestAccountCapabilityHostedClock(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	output := fmt.Sprintf(`{"type":"clock_call_output","id":"cco_sample","call_id":"call_time","output":%q}`, now.Format(time.RFC3339))
	complete := capabilityTerminal(strings.Join([]string{capabilityClockCall, output, capabilityMessage(now.Format("150405"))}, ","))
	for _, tc := range []struct{ stream, want string }{
		{complete, "passed"},
		{strings.Replace(complete, now.Format("150405"), "not-time", 1), "wrong_answer"},
		{strings.Replace(complete, "call_time", "call_other", 1), "unknown"},
		{strings.Replace(complete, now.Format(time.RFC3339), now.Add(-time.Hour).Format(time.RFC3339), 1), "unknown"},
		{capabilityTerminal(output + "," + capabilityMessage(now.Format("150405"))), "unknown"},
	} {
		q := newCapabilityChallenge("actual", APIProtocolResponses, "clock")
		require.Equal(t, tc.want, q.grade(200, []byte(tc.stream)))
		if tc.want == "passed" {
			require.Equal(t, "hosted_clock", q.stage)
		}
	}
}

func TestAccountCapabilityFollowUpBounds(t *testing.T) {
	for _, tc := range []struct {
		name, status string
		calls        int
	}{
		{"route changed", "", 1}, {"cancel", "unknown", 1}, {"short HTTP body", "unknown", 1},
		{"timeout", "unknown", 2}, {"transport", "unknown", 2}, {"redirect", "unknown", 2},
		{"aggregate bytes", "unknown", 2}, {"repeated call", "unknown", 2}, {"failed", "error", 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s, a, up := capabilityFixture()
				in := capabilityPreview(t, s, 1, "alias", "clock")
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				up.handle = func(r *http.Request) (*http.Response, error) {
					call := capabilityTerminal(capabilityClockCall)
					if up.calls.Load() == 1 {
						resp := newJSONResponse(200, call)
						switch tc.name {
						case "route changed":
							a.Extra[openai_compat.ExtraKeyResponsesMode] = "force_chat_completions"
						case "cancel":
							cancel()
						case "short HTTP body":
							resp.ContentLength = int64(len(call) + 1)
						case "timeout":
							time.Sleep(12 * time.Second)
						}
						return resp, nil
					}
					_, err := s.CheckAccountCapability(t.Context(), 1, capabilityPreview(t, s, 1, "alias", "image"))
					require.Equal(t, "CAPABILITY_BUSY", infraerrors.Reason(err))
					switch tc.name {
					case "timeout":
						<-r.Context().Done()
						return nil, r.Context().Err()
					case "transport":
						return nil, errors.New("private")
					case "redirect":
						return newJSONResponse(307, "private"), nil
					case "aggregate bytes":
						text := capabilityText("wrong")
						return newJSONResponse(200, strings.Repeat(":", capabilityMaxBody-len(text)-2)+"\n\n"+text), nil
					case "failed":
						return newJSONResponse(200, capabilityText("wrong")+capabilityFrame(`{"type":"response.failed"}`)), nil
					}
					return newJSONResponse(200, call), nil
				}
				report, err := s.CheckAccountCapability(ctx, 1, in)
				if tc.name == "route changed" {
					require.Equal(t, "CAPABILITY_RESULT_STALE", infraerrors.Reason(err))
					delete(a.Extra, openai_compat.ExtraKeyResponsesMode)
				} else {
					require.NoError(t, err)
					row := capabilityResult(t, report, "clock")
					require.Equal(t, tc.status, row.Status)
					require.Equal(t, tc.calls, row.Turns)
					if tc.name == "timeout" {
						require.True(t, row.TimedOut)
						require.Equal(t, capabilityTimeout.Milliseconds(), row.DurationMS)
					}
				}
				_, err = s.CheckAccountCapability(t.Context(), 1, in)
				require.Equal(t, "CAPABILITY_COOLDOWN", infraerrors.Reason(err))
				require.EqualValues(t, tc.calls, up.calls.Load())
			})
		})
	}
}

func TestAccountCapabilityPersistentActivation(t *testing.T) {
	for _, kind := range []string{"persistent", "persistent_disabled"} {
		for _, tc := range []struct{ name, want string }{
			{"active", "passed"}, {"answer only", "unknown"}, {"wrong", "wrong_answer"},
			{"expired", "unknown"}, {"unconfirmed", "unknown"}, {"late failure", "error"},
			{"no id evidence", "unknown"}, {"message id", "unknown"}, {"wrong deadline", "unknown"},
			{"rejected", "rejected"}, {"other rejection", "error"}, {"no answer", "unknown"},
		} {
			t.Run(kind+"/"+tc.name, func(t *testing.T) {
				s, a, up := capabilityFixture()
				s.openaiGatewayService = &OpenAIGatewayService{}
				report, err := s.AccountCapabilityStatus(t.Context(), 1, "alias")
				require.NoError(t, err)
				require.Equal(t, "astra_only", capabilityResult(t, report, kind).Limitation)
				const model = "gpt-6.3-astra-2026-12-10"
				a.Credentials["model_mapping"] = map[string]any{"alias": model}
				in := capabilityPreview(t, s, 1, "alias", kind)
				require.Equal(t, 1, in.ConfirmMaxTurns)
				up.handle = func(r *http.Request) (*http.Response, error) {
					req := capabilityTurn(t, r, model)
					require.True(t, sourcesVerifyAstraStreamID(model, []byte(req.Raw)))
					rejection := astraDisabledErr
					if kind == "persistent" {
						require.Equal(t, "24h", req.Get("reasoning.experimental.persistent.deadline").Str)
						require.False(t, req.Get("reasoning.effort").Exists())
						require.Equal(t, "clock", req.Get("tools.0.type").Str)
						rejection = `{"error":{"type":"invalid_request_error","param":"reasoning.experimental.persistent","message":"Unknown parameter: 'reasoning.experimental.persistent'."}}`
					} else {
						require.Equal(t, "disabled", req.Get("reasoning.effort").Str)
						require.False(t, req.Get("tools").Exists())
						require.False(t, req.Get("reasoning.experimental").Exists())
					}
					prompt := req.Get("input.0.content.0.text").Str
					_, digits, ok := strings.Cut(prompt, "Digits: ")
					require.True(t, ok)
					require.Regexp(t, "^[0-9]{6}$", digits)
					reversed := []byte(digits)
					slices.Reverse(reversed)
					answer := string(reversed)
					require.NotContains(t, prompt, answer)
					now := time.Now().UTC()
					expiry := now.Add(24 * time.Hour)
					reason := "activated"
					switch tc.name {
					case "answer only":
						return newJSONResponse(200, capabilityText(answer)), nil
					case "wrong":
						answer = digits
					case "expired":
						expiry = now.Add(-time.Hour)
					case "wrong deadline":
						expiry = now.Add(48 * time.Hour)
					case "unconfirmed":
						reason = "other"
					case "rejected":
						return newJSONResponse(400, rejection), nil
					case "other rejection":
						return newJSONResponse(400, strings.Replace(rejection, `"message":"`, `"message":"other: `, 1)), nil
					}
					activation := fmt.Sprintf(`{"type":"reasoning_deadline","id":"rd_fixture","reason":%q,"deadline":%q}`, reason, expiry.Format(time.RFC3339))
					reminder := fmt.Sprintf(`{"type":"current_time_reminder","id":"ctr_fixture","current_time":%q}`, now.Format(time.RFC3339))
					if tc.name == "no answer" {
						return newJSONResponse(200, capabilityTerminal(activation)), nil
					}
					stream := capabilityFrame(`{"type":"response.output_item.done","output_index":0,"item":`+activation+`}`) +
						capabilityTerminal(strings.Join([]string{activation, reminder, capabilityMessage(answer)}, ","))
					if tc.name == "late failure" {
						stream += capabilityFrame(`{"type":"response.failed"}`)
					} else if tc.name == "no id evidence" {
						stream = strings.Replace(stream, `"id":"resp_mock",`, "", 1)
					} else if tc.name == "message id" {
						stream = strings.Replace(stream, "resp_mock", "msg_mock", 1)
					}
					return newJSONResponse(200, stream), nil
				}
				report, err = s.CheckAccountCapability(t.Context(), 1, in)
				require.NoError(t, err)
				row := capabilityResult(t, report, kind)
				require.Equal(t, tc.want, row.Status)
				if tc.want == "passed" || tc.name == "no answer" {
					require.Equal(t, "activated", row.Stage)
				}
				if tc.name == "answer only" {
					require.Equal(t, "no_activation", row.Stage)
				}
				require.Equal(t, 1, row.Turns)
				require.EqualValues(t, 1, up.calls.Load())
				require.False(t, s.openaiGatewayService.responsesCapabilities.active())
				require.Equal(t, "untested", capabilityResult(t, report, "clock").Status)
			})
		}
	}
}
