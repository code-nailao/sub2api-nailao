package service

import (
	"bufio"
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"

	hub "sources.local/modelhub"
)

var ErrHubContentGone = errors.New("hub video no longer available")

// Content takes a task already authorized for the original user, key and group.
// A signed preview's ExpiresAt does not indicate deletion. Ask the original
// account's content endpoint directly, even when new sales have been paused.
func (m *ModelHub) Content(ctx context.Context, t *HubTask, index int) (*http.Response, error) {
	if t == nil || t.Capability != hub.Video || t.Path != "/videos" ||
		t.State != "settled" || t.Result != "completed" || !hub.ValidID(t.UpstreamID) ||
		index < 0 || index >= t.Outputs || t.Outputs > 10 {
		return nil, ErrHubMissing
	}
	path := "/videos/" + t.UpstreamID + "/content?index=" + strconv.Itoa(index)
	resp, err := m.hubSend(ctx, t, http.MethodGet, path, nil)
	if err != nil {
		return nil, ErrHubBusy
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusGone {
			return nil, ErrHubContentGone
		}
		return nil, ErrHubBusy
	}

	// A successful HTTP status can still carry an error document. Peek only
	// the sniffing prefix and stream the rest without storing the video.
	stream := bufio.NewReaderSize(resp.Body, 512)
	prefix, readErr := stream.Peek(512)
	detected := http.DetectContentType(prefix)
	declared, _, parseErr := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if (readErr != nil && readErr != io.EOF) ||
		(readErr == io.EOF && resp.ContentLength > int64(len(prefix))) ||
		(detected != "video/mp4" && detected != "video/webm") ||
		parseErr != nil || len(resp.Header.Values("Content-Type")) != 1 ||
		(declared != detected && declared != "application/octet-stream") {
		_ = resp.Body.Close()
		return nil, ErrHubBusy
	}

	// Build a new response so request credentials, headers and trailers
	// (including cookies, locations and filenames) never cross the boundary.
	header := make(http.Header)
	header.Set("Content-Type", detected)
	header.Set("Cache-Control", "private, no-store")
	header.Set("X-Content-Type-Options", "nosniff")
	if resp.ContentLength > 0 {
		header.Set("Content-Length", strconv.FormatInt(resp.ContentLength, 10))
	}
	return &http.Response{
		StatusCode:    http.StatusOK,
		Header:        header,
		ContentLength: resp.ContentLength,
		Body: struct {
			io.Reader
			io.Closer
		}{stream, resp.Body},
	}, nil
}
