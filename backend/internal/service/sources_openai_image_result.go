package service

import (
	"net/http"
	"strings"

	"github.com/tidwall/gjson"
)

// A successful HTTP status alone does not confirm that an Images submission
// produced an image. Reject error envelopes and unconfirmed results before the
// caller can apply its requested-count fallback. These are terminal Images
// errors, not failover instructions: a paid submission must not be replayed.
func sourcesOpenAIImageResultError(body []byte, header http.Header) *OpenAIImagesUpstreamError {
	requestID := strings.TrimSpace(header.Get("x-request-id"))
	if gjson.ValidBytes(body) {
		root := gjson.ParseBytes(body)
		if errorObject := root.Get("error"); errorObject.Exists() && errorObject.Type != gjson.Null {
			return sourcesSanitizeOpenAIImageResultError(openAIImagesUpstreamErrorFromGJSON(errorObject, requestID))
		}
		if upstreamErr := openAIImagesUpstreamErrorFromSSEPayload(body); upstreamErr != nil {
			if upstreamErr.UpstreamRequestID == "" {
				upstreamErr.UpstreamRequestID = requestID
			}
			return sourcesSanitizeOpenAIImageResultError(upstreamErr)
		}
		if sourcesOpenAIImageResultFieldsValid(root) && extractOpenAIImageCountFromJSONBytes(body) > 0 {
			return nil
		}
	}
	message := "Upstream returned no confirmed image output; the result is unknown. Do not retry automatically."
	if !gjson.ValidBytes(body) {
		message = "Upstream returned invalid image JSON; the result is unknown. Do not retry automatically."
	}
	return &OpenAIImagesUpstreamError{
		StatusCode:        http.StatusBadGateway,
		ErrorType:         "upstream_error",
		Code:              "image_result_unconfirmed",
		Message:           message,
		UpstreamRequestID: requestID,
	}
}

// The shared counter accepts string conversions for compatibility with other
// protocols. In a synchronous Images result, an object or boolean is not an
// image payload and must not inflate the confirmed count.
func sourcesOpenAIImageResultFieldsValid(root gjson.Result) bool {
	validFields := func(item gjson.Result, fields []string) bool {
		for _, field := range fields {
			value := item.Get(field)
			if value.Exists() && value.Type != gjson.Null && value.Type != gjson.String {
				return false
			}
		}
		return true
	}
	if data := root.Get("data"); data.IsArray() {
		for _, item := range data.Array() {
			if item.IsObject() && !validFields(item, []string{"url", "b64_json"}) {
				return false
			}
		}
	}
	for _, path := range []string{"output", "response.output"} {
		output := root.Get(path)
		if !output.IsArray() {
			continue
		}
		for _, item := range output.Array() {
			if !item.IsObject() {
				continue
			}
			kind := strings.TrimSpace(item.Get("type").String())
			if kind != "" && kind != "image_generation_call" && kind != "image_generation.completed" && kind != "image_edit.completed" {
				continue
			}
			if strings.Contains(strings.ToLower(item.Raw), "partial_image") {
				continue
			}
			if !validFields(item, []string{"result", "b64_json", "url"}) {
				return false
			}
		}
	}
	return true
}

func sourcesSanitizeOpenAIImageResultError(err *OpenAIImagesUpstreamError) *OpenAIImagesUpstreamError {
	if err != nil {
		err.ErrorType = sanitizeUpstreamErrorMessage(err.ErrorType)
		err.Code = sanitizeUpstreamErrorMessage(err.Code)
		err.Param = sanitizeUpstreamErrorMessage(err.Param)
	}
	return err
}
