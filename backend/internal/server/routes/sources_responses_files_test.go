package routes

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

const filesTestKey = "sk-video-alice"
const filesTestWAV = "UklGRiwAAABXQVZFZm10IBAAAAABAAEAgD4AAAB9AAACABAAZGF0YQgAAAAAAAAAAAAAAA=="
const filesClientVideo = `{"type":"input_video_reference","execution":"client","video_id":"clip"}`

func filesVideoPart(id string) string {
	return `{"type":"input_video_reference","execution":"server","file_id":"` + id + `"}`
}

func filesRequest(h *videoRouteHarness, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+filesTestKey)
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.router.ServeHTTP(w, req)
	return w
}

func filesResponses(h *videoRouteHarness, parts, execution string) *httptest.ResponseRecorder {
	tools := ""
	if execution != "" {
		tools = `,"tools":[{"type":"video_read","execution":"` + execution + `"}]`
	}
	return filesRequest(h, http.MethodPost, "/v1/responses",
		`{"model":"gpt-6.3-astra","input":[{"role":"user","content":[{"type":"input_text","text":"Verify frames."},`+parts+`]}]`+tools+`}`)
}

func TestSourcesFilesLocalVideoScope(t *testing.T) {
	first := newOAuthVideoTestAccount(101, 1, nil)
	second := newOAuthVideoTestAccount(102, 2, nil)
	second.GroupIDs = []int64{first.GroupIDs[0] + 1}
	second.AccountGroups[0].GroupID = second.GroupIDs[0]
	h := newVideoRouteHarness(t, true, service.PlatformOpenAI, []service.Account{first, second})
	t.Cleanup(h.openAIGateway.VideoStore().Stop)

	upload := func(data []byte) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.router.ServeHTTP(w, buildMultipartMP4Request(t, "/v1/files", filesTestKey, data))
		return w
	}
	wav, err := base64.StdEncoding.DecodeString(filesTestWAV)
	require.NoError(t, err)
	rejected := upload(wav) // Even with an MP4 filename the audio body is rejected.
	require.Equal(t, http.StatusBadRequest, rejected.Code)
	require.Equal(t, "invalid_file_format", gjson.GetBytes(rejected.Body.Bytes(), "error.code").Str)

	stage := func() string {
		w := upload(routeTestMP4Bytes())
		require.Equal(t, http.StatusOK, w.Code)
		id := gjson.GetBytes(w.Body.Bytes(), "id").Str
		require.NotEmpty(t, id)
		return id
	}
	id, other := stage(), stage()
	path := "/v1/files/" + id
	for _, p := range []string{"/v1/files", path, path + "/content"} {
		require.Equal(t, http.StatusNotFound, filesRequest(h, http.MethodGet, p, "").Code)
	}
	require.Equal(t, http.StatusBadRequest, filesResponses(h, filesClientVideo, "client").Code)
	require.Equal(t, http.StatusBadRequest, filesResponses(h, filesVideoPart(id)+","+filesVideoPart(other), "server").Code)
	require.Equal(t, http.StatusNotFound, filesResponses(h, filesVideoPart("file-external"), "server").Code)
	require.Empty(t, h.upstream.snapshot())

	replica := newVideoRouteHarness(t, true, service.PlatformOpenAI, []service.Account{first})
	t.Cleanup(replica.openAIGateway.VideoStore().Stop)
	require.Equal(t, http.StatusNotFound, filesResponses(replica, filesVideoPart(id), "server").Code)
	require.Empty(t, replica.upstream.snapshot())

	// Characterize current staging. The owner hash follows the key across a
	// group change. Each independent read creates a fresh remote upload.
	for _, account := range []service.Account{first, second} {
		key, err := h.apiKeyRepo.GetByKeyForAuth(t.Context(), filesTestKey)
		require.NoError(t, err)
		key.Group.ID = account.GroupIDs[0]
		key.GroupID = &key.Group.ID
		h.apiKeyRepo.mu.Lock()
		h.apiKeyRepo.keys[filesTestKey] = key
		h.apiKeyRepo.mu.Unlock()

		before := len(h.upstream.snapshot())
		w := filesResponses(h, filesVideoPart(id), "server")
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		result := gjson.ParseBytes(w.Body.Bytes())
		require.Equal(t, "frames", result.Get("output.0.modalities.0").Str)
		require.Equal(t, fmt.Sprintf("Video verified on account %d", account.ID), result.Get("output.1.content.0.text").Str)
		require.Equal(t, int64(130), result.Get("usage.input_tokens").Int())
		require.Equal(t, int64(25), result.Get("usage.output_tokens").Int())
		var uploads, frameTurns int
		for _, call := range h.upstream.snapshot()[before:] {
			require.Equal(t, account.ID, call.accountID)
			if strings.HasSuffix(call.url, "/codex/responses") && bytes.Contains(call.body, []byte(routeVideoFrameBase64)) {
				frameTurns++
			}
			if call.method == http.MethodPut {
				uploads++
				require.Equal(t, routeTestMP4Bytes(), call.body)
			}
		}
		require.Equal(t, 1, uploads)
		require.Equal(t, 1, frameTurns)
	}
	before := len(h.upstream.snapshot())
	require.Equal(t, http.StatusOK, filesRequest(h, http.MethodDelete, path, "").Code)
	require.Equal(t, http.StatusNotFound, filesResponses(h, filesVideoPart(id), "server").Code)
	require.Equal(t, http.StatusNotFound, filesRequest(h, http.MethodDelete, path, "").Code)
	require.Len(t, h.upstream.snapshot(), before)
}

// The mock associates pre-existing IDs with projects. Characterize current
// routing, including cases where only the upstream rejects a conflicting ID.
func TestSourcesFilesNativeProjectVisibility(t *testing.T) {
	const audio = `{"type":"input_audio","file_id":"file-audio"}`
	const inline = `{"type":"input_audio","audio_url":"data:audio/wav;base64,` + filesTestWAV + `"}`
	for _, tc := range []struct {
		name, parts, execution        string
		primaryProject, backupProject string
		primaryError, wantStatus      int
	}{
		{"inline audio", inline, "", "other", "shared", 0, 200},
		{"client video", filesClientVideo, "client", "other", "shared", 0, 200},
		{"visible audio", audio, "", "shared", "other", 0, 200},
		{"visible server video", filesVideoPart("file-video"), "server", "shared", "other", 0, 200},
		{"audio outside project", audio, "", "other", "shared", 0, 400},
		{"video outside project", filesVideoPart("file-video"), "server", "other", "shared", 0, 400},
		{"mixed projects", audio + `,{"type":"input_audio","file_id":"file-other"}`, "", "shared", "other", 0, 400},
		{"capability rejection", audio, "", "shared", "shared", 400, 400},
		{"rate limit same project", audio, "", "shared", "shared", 429, 200},
		{"rate limit different project", audio, "", "shared", "other", 429, 400},
		{"video rate limit different project", filesVideoPart("file-video"), "server", "shared", "other", 429, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			primary := newOAuthVideoTestAccount(101, 1, nil)
			backup := newOAuthVideoTestAccount(102, 2, nil)
			projects := map[int64]string{primary.ID: tc.primaryProject, backup.ID: tc.backupProject}
			for _, a := range []*service.Account{&primary, &backup} {
				a.Type = service.AccountTypeAPIKey
				a.Credentials = map[string]any{
					"api_key":    fmt.Sprintf("fixture-%d", a.ID),
					"project_id": projects[a.ID],
				}
				a.Extra = map[string]any{"openai_responses_supported": true}
			}
			h := newVideoRouteHarness(t, false, service.PlatformOpenAI, []service.Account{primary, backup})
			files := map[string]string{"file-audio": "shared", "file-video": "shared", "file-other": "other"}
			h.upstream.customReply = func(id int64, _ *http.Request, body []byte) *http.Response {
				reject := func(code int, errBody string) *http.Response {
					return &http.Response{
						StatusCode: code,
						Header:     http.Header{"Content-Type": {"application/json"}},
						Body:       io.NopCloser(strings.NewReader(errBody)),
					}
				}
				if id == primary.ID {
					switch tc.primaryError {
					case 400:
						return reject(400, `{"error":{"type":"invalid_request_error","message":"Unsupported input type: input_audio"}}`)
					case 429:
						return reject(429, `{"error":{"type":"rate_limit_error","message":"busy"}}`)
					}
				}
				for _, part := range gjson.GetBytes(body, "input.0.content").Array() {
					if fid := part.Get("file_id"); fid.Exists() && files[fid.Str] != projects[id] {
						return reject(400, `{"error":{"type":"invalid_request_error","message":"File not found"}}`)
					}
				}
				return nil
			}

			w := filesResponses(h, tc.parts, tc.execution)
			require.Equal(t, tc.wantStatus, w.Code, w.Body.String())
			calls := h.upstream.snapshot()
			wantIDs := []int64{primary.ID}
			// This captures a routing gap. Generic 429 failover currently
			// forwards the same ID even when the backup project differs.
			if tc.primaryError == 429 {
				wantIDs = append(wantIDs, backup.ID)
			}
			require.Len(t, calls, len(wantIDs))
			for i, call := range calls {
				require.Equal(t, wantIDs[i], call.accountID)
				require.True(t, strings.HasSuffix(call.url, "/v1/responses"))
				if tc.execution != "" {
					require.Equal(t, tc.execution, gjson.GetBytes(call.body, "tools.0.execution").Str)
				}
				require.JSONEq(t, `[{"type":"input_text","text":"Verify frames."},`+tc.parts+`]`, gjson.GetBytes(call.body, "input.0.content").Raw)
			}
		})
	}
}
