//go:build unit

package service

import (
	"context"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestAstraNativeReplaySelfContainedWSVideoReadFromOutput(t *testing.T) {
	const user = `{"type":"message","role":"user","content":[{"type":"input_video_reference","execution":"client","video_id":"clip"}]}`
	const fromOutput = `{"type":"video_read_call","id":"read-fixture","call_id":"call_read","video_id":"clip"}`
	const replayCall = `{"type":"video_read_call","id":"read-fixture","call_id":"call_read","video_id":"clip","execution":"client"}`
	const readOutput = `{"type":"video_read_call_output","id":"out-fixture","call_id":"call_read","execution":"client","output":{"frames":[]}}`
	runAstraNativeWSReplay(t, `[{"type":"video_read","execution":"client"}]`, []astraNativeWSReplayTurn{
		{input: strings.Join([]string{user, fromOutput, readOutput}, ","), wantInput: strings.Join([]string{user, replayCall, readOutput}, ",")},
	})
}

func TestAstraNativeCustomToolAudioSurvivesLowering(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const output = `[{"type":"input_text","text":"recorded"},{"type":"input_audio","file_id":"file_fixture"}]`
	body := []byte(`{"model":"gpt-6.3-astra","tools":[{"type":"custom","name":"listen"}],"input":[{"type":"custom_tool_call","name":"listen","call_id":"call_clip","input":"sample"},{"type":"custom_tool_call_output","call_id":"call_clip","output":` + output + `}]}`)
	up := &httpUpstreamRecorder{resp: cacheFixtureResponse(false, true)}
	svc := newOpenAIImageGenerationControlTestService(up)
	c, _ := newOpenAIImageGenerationControlTestContext(false, "compat-client")
	account := newOpenAIImageGenerationControlTestAccount()
	account.Extra = map[string]any{"openai_passthrough": true}
	_, err := svc.Forward(context.Background(), c, account, body)
	require.NoError(t, err)
	require.Len(t, up.requests, 1)
	require.Equal(t, "function_call_output", gjson.GetBytes(up.lastBody, "input.1.type").Str)
	require.JSONEq(t, output, gjson.GetBytes(up.lastBody, "input.1.output").Raw)
}

func TestAstraNativeAudioValidationIsRouteSpecific(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const body = `{"model":"gpt-6.3-astra","input":[{"role":"user","content":[{"type":"input_audio","input_audio":{"format":"wav","data":"QUJD"}}]}]}`
	for _, custom := range []bool{false, true} {
		up := &httpUpstreamRecorder{resp: cacheFixtureResponse(false, true)}
		svc := newOpenAIImageGenerationControlTestService(up)
		c, w := newOpenAIImageGenerationControlTestContext(false, "compat-client")
		account := newOpenAIImageGenerationControlTestAccount()
		if custom {
			account.Credentials["base_url"] = "https://upstream.example"
		}
		_, err := svc.Forward(context.Background(), c, account, []byte(body))
		if custom {
			require.NoError(t, err)
			require.Len(t, up.requests, 1)
			require.JSONEq(t, gjson.Get(body, "input").Raw, gjson.GetBytes(up.lastBody, "input").Raw)
		} else {
			require.Error(t, err)
			require.Equal(t, 400, w.Code)
			require.Empty(t, up.requests)
		}
	}
}

func TestAstraChatRejectsUnrepresentableVideoWithoutTextFallback(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const body = `{"model":"gpt-6.3-astra","messages":[{"role":"user","content":[{"type":"text","text":"Describe"},{"type":"input_video_reference","video_id":"clip","execution":"client"}]}]}`
	up := &httpUpstreamRecorder{}
	svc := newOpenAIImageGenerationControlTestService(up)
	c, w := newAstraCompatibilityContext("/v1/chat/completions", []byte(body))
	_, err := svc.ForwardAsChatCompletions(t.Context(), c, newOpenAIImageGenerationControlTestAccount(), []byte(body), "", "")
	require.Error(t, err)
	require.Equal(t, 400, w.Code)
	require.Contains(t, w.Body.String(), "/v1/responses")
	require.Empty(t, up.requests)
}
