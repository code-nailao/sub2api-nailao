//go:build unit

package service

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

type hubTestVideoBody struct {
	*bytes.Reader
	closed bool
}

func (b *hubTestVideoBody) Close() error {
	b.closed = true
	return nil
}

func hubTestVideoFixture() (*ModelHub, *HubTask, *hubTransportFake) {
	m, account, task, upstream := newHubTransportFixture()
	account.Schedulable = false
	task.State, task.Result, task.UpstreamID = "settled", "completed", "original"
	task.Outputs, task.ExpiresAt = 2, 1
	return m, task, upstream
}

func TestModelHubContentRejectsInvalidTasksBeforeFetch(t *testing.T) {
	for _, mutate := range []func(*HubTask){
		func(t *HubTask) { t.Capability = "speech" },
		func(t *HubTask) { t.Path = "/images" },
		func(t *HubTask) { t.State = "review" },
		func(t *HubTask) { t.State = "released" },
		func(t *HubTask) { t.Result = "failed" },
		func(t *HubTask) { t.UpstreamID = "../other" },
		func(t *HubTask) { t.UpstreamID = "" },
		func(t *HubTask) { t.Outputs = 0 },
		func(t *HubTask) { t.Outputs = 11 },
	} {
		m, task, upstream := hubTestVideoFixture()
		mutate(task)
		_, err := m.Content(t.Context(), task, 0)
		require.ErrorIs(t, err, ErrHubMissing)
		require.Zero(t, upstream.calls)
	}
	m, task, upstream := hubTestVideoFixture()
	for _, index := range []int{-1, 2} {
		_, err := m.Content(t.Context(), task, index)
		require.ErrorIs(t, err, ErrHubMissing)
	}
	_, err := m.Content(t.Context(), nil, 0)
	require.ErrorIs(t, err, ErrHubMissing)
	task.AccountRef = "changed"
	_, err = m.Content(t.Context(), task, 0)
	require.ErrorIs(t, err, ErrHubBusy)
	require.Zero(t, upstream.calls)
}

func TestModelHubContentUsesOriginalTaskAndOnlyStreamsMedia(t *testing.T) {
	for _, mimeType := range []string{"video/mp4; name=private", "application/octet-stream"} {
		m, task, upstream := hubTestVideoFixture()
		video := append(testVideoMP4Bytes(), make([]byte, 4096)...)
		body := &hubTestVideoBody{Reader: bytes.NewReader(video)}
		upstream.response = &http.Response{
			StatusCode: http.StatusOK, Body: body, ContentLength: int64(len(video)),
			Request: &http.Request{}, Trailer: http.Header{"Location": {"private"}},
			Header: http.Header{
				"Content-Type": {mimeType}, "Location": {"private"},
				"Content-Disposition": {"private"}, "Set-Cookie": {"private"},
			},
		}
		resp, err := m.Content(t.Context(), task, 1)
		require.NoError(t, err)
		require.Equal(t, 1, upstream.calls)
		require.Equal(t, http.MethodGet, upstream.request.Method)
		require.Equal(t, "/api/v1/videos/original/content?index=1", upstream.request.URL.RequestURI())
		require.Nil(t, upstream.request.Body)
		require.True(t, HTTPUpstreamRedirectsDisabled(upstream.request.Context()))
		require.False(t, body.closed)
		require.Positive(t, body.Len())
		require.Nil(t, resp.Request)
		require.Nil(t, resp.Trailer)
		require.Equal(t, http.Header{
			"Content-Type": {"video/mp4"}, "Content-Length": {strconv.Itoa(len(video))},
			"X-Content-Type-Options": {"nosniff"}, "Cache-Control": {"private, no-store"},
		}, resp.Header)
		data, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.Equal(t, video, data)
		require.NoError(t, resp.Body.Close())
		require.True(t, body.closed)
	}
}

func TestModelHubContentDropsUpstreamFailures(t *testing.T) {
	video := testVideoMP4Bytes()
	for _, tc := range []struct {
		status int
		types  []string
		data   []byte
		err    error
	}{
		{http.StatusGone, nil, nil, ErrHubContentGone},
		{http.StatusNotFound, nil, nil, ErrHubBusy},
		{http.StatusTemporaryRedirect, nil, nil, ErrHubBusy},
		{http.StatusPartialContent, []string{"video/mp4"}, video, ErrHubBusy},
		{http.StatusOK, []string{"text/html"}, video, ErrHubBusy},
		{http.StatusOK, []string{"video/mp4", "text/html"}, video, ErrHubBusy},
		{http.StatusOK, []string{"video/mp4"}, []byte(`{"error":"private"}`), ErrHubBusy},
		{http.StatusOK, []string{"application/octet-stream"}, nil, ErrHubBusy},
	} {
		body := &hubTestVideoBody{Reader: bytes.NewReader(tc.data)}
		m, task, upstream := hubTestVideoFixture()
		upstream.response = &http.Response{StatusCode: tc.status, Header: http.Header{"Content-Type": tc.types}, Body: body}
		resp, err := m.Content(t.Context(), task, 0)
		require.ErrorIs(t, err, tc.err)
		require.Nil(t, resp)
		require.True(t, body.closed)
	}
	m, task, upstream := hubTestVideoFixture()
	upstream.err = errors.New("private")
	_, err := m.Content(t.Context(), task, 0)
	require.ErrorIs(t, err, ErrHubBusy)
	require.NotContains(t, err.Error(), "private")
}

func TestModelHubContentUnknownLengthAndTruncatedPrefix(t *testing.T) {
	video := []byte("\x1a\x45\xdf\xa3\x87\x42\x82\x84webm")
	for _, length := range []int64{-1, int64(len(video) + 1)} {
		m, task, upstream := hubTestVideoFixture()
		body := &hubTestVideoBody{Reader: bytes.NewReader(video)}
		upstream.response = &http.Response{
			StatusCode: http.StatusOK, Body: body, ContentLength: length,
			Header: http.Header{"Content-Type": {"video/webm"}},
		}
		resp, err := m.Content(t.Context(), task, 0)
		if length != -1 {
			require.ErrorIs(t, err, ErrHubBusy)
			require.Nil(t, resp)
			require.True(t, body.closed)
			continue
		}
		require.NoError(t, err)
		require.Empty(t, resp.Header.Get("Content-Length"))
		data, err := io.ReadAll(resp.Body)
		require.NoError(t, err)
		require.Equal(t, video, data)
		require.NoError(t, resp.Body.Close())
		require.True(t, body.closed)
	}
}
