package service

import (
	"errors"
	"fmt"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
	"github.com/tidwall/sjson"
)

const sourcesInvalidResponseIDCode = "invalid_upstream_response_id"

var errSourcesResponseID = errors.New("upstream response failed: missing or inconsistent response.id")

// One tracker per forwarding attempt or WebSocket turn. The top-level event id and the ids of output
// items are not response ids, even when their spelling happens to look right.
type sourcesResponsesStreamID struct {
	id       string
	conflict bool
	header   string
}

func sourcesResponsesCompletion(eventType string) bool {
	return eventType == "response.completed" || eventType == "response.done"
}

// Hold the SSE name until the data line has been checked. A failed terminal
// must not be preceded by an already committed "event: response.completed".
func (s *sourcesResponsesStreamID) writeHeader(writeString func(string) (int, error)) error {
	if s.header == "" {
		return nil
	}
	_, err := writeString(s.header + "\n")
	s.header = ""
	return err
}

func (s *sourcesResponsesStreamID) observe(eventType string, data []byte) {
	switch eventType {
	case "response.created", "response.queued", "response.in_progress":
		id := gjson.GetBytes(data, "response.id")
		if id.Type != gjson.String || strings.TrimSpace(id.Str) == "" || !gjson.ValidBytes(data) {
			return
		}
		if s.id != "" && id.Str != s.id {
			s.conflict = true
		} else if s.id == "" {
			s.id = id.Str
		}
	}
}

// complete returns replacement bytes only when the wire needs repair. Preserve
// opaque upstream ids already present, but only copy canonical response ids.
func (s *sourcesResponsesStreamID) complete(data []byte) ([]byte, error) {
	if s.conflict || !gjson.ValidBytes(data) {
		return nil, errSourcesResponseID
	}
	// Read the scalar directly; response.output may contain large image payloads.
	id := gjson.GetBytes(data, "response.id")
	if id.Type == gjson.String && strings.TrimSpace(id.Str) != "" {
		if (s.id != "" && id.Str != s.id) || IsOpenAIPreviousResponseIDLikelyMessageID(id.Str) {
			return nil, errSourcesResponseID
		}
		s.id = id.Str
		return nil, nil
	}
	if (id.Type != gjson.String && id.Type != gjson.Null) || !openAIResponseIDPattern.MatchString(s.id) ||
		(!id.Exists() && !gjson.GetBytes(data, "response").IsObject()) {
		return nil, errSourcesResponseID
	}
	fixed, err := sjson.SetBytes(data, "response.id", s.id)
	if err != nil {
		return nil, errSourcesResponseID
	}
	return fixed, nil
}

// The upstream has already finished. Do not generate a resumable id, forward
// the malformed success, or route this failure through account failover.
func writeSourcesResponseIDFailure(c *gin.Context, data []byte, createdAt int64) {
	MarkResponseCommitted(c)
	stopOpenAIUnknownUpstreamSubmission(c, errSourcesResponseID)
	_, _ = fmt.Fprintf(c.Writer, "event: response.failed\ndata: %s\n\n", sourcesResponseIDFailure(data, createdAt))
	c.Writer.Flush()
}

func sourcesResponseIDFailure(data []byte, createdAt int64) []byte {
	return fmt.Appendf(nil, `{"type":"response.failed","sequence_number":%d,"response":{"object":"response","created_at":%d,"status":"failed","output":[],"error":{"code":"%s","message":"Upstream response ID missing or inconsistent."}}}`,
		openAIResponsesFailedSequenceNumber(data), createdAt, sourcesInvalidResponseIDCode)
}
