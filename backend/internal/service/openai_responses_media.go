package service

import (
	"bytes"
	"net/http"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/gin-gonic/gin"
)

// Native third-party relays can have their own audio wire formats. Apply the
// standard validation to official destinations and to protocol conversions.
func isOpenAIStandardAudioEndpoint(account *Account) bool {
	return account != nil && (account.IsOpenAIOAuthLike() || isOfficialOpenAICodexAccount(account))
}

// Only use a negative capability that the mapped model explicitly advertises.
// A missing catalog is common on third-party relays, not evidence of a text-only model.
func (s *OpenAIGatewayService) checkNativeResponsesAudio(c *gin.Context, account *Account, model string, body []byte) error {
	if !account.IsOpenAI() {
		return nil
	}
	standard := isOpenAIStandardAudioEndpoint(account)
	if !standard && account.Extra[UpstreamModelMetadataExtraKey] == nil {
		return nil
	}
	info, err := apicompat.InspectResponsesInputAudio(body)
	if err != nil && standard {
		writeOpenAIResponsesFallbackError(c, http.StatusBadRequest, "invalid_request_error", err.Error())
		return err
	}
	if info.HasAudio && openAIModelMetadataRejectsAudio(account, model) {
		return s.rejectOpenAIRequestCompatibility(c, openAIResponsesAudioUnsupportedReason, "The selected model does not support audio input")
	}
	return nil
}

const openAIResponsesAudioUnsupportedReason GatewayFailureReason = "openai_responses_audio_unsupported"

func openAIChatRequiresNativeInput(body []byte) string {
	if !bytes.Contains(body, []byte("video")) && !bytes.Contains(body, []byte("clock")) &&
		!bytes.Contains(body, []byte("audio")) && !JSONMayEscapePlainASCII(body) {
		return ""
	}
	req := parseRawJSONView(body)
	if feature := openAINativeMediaTool(req); feature != "" {
		return feature
	}
	return openAIMediaScan{}.inValue(req.Get("messages"), false)
}
