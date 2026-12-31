package service

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"sync/atomic"
)

const (
	maxOpenAIConcatenatedJSONDocuments = 16
	maxOpenAIConcatenatedJSONBytes     = 16 * 1024 * 1024
)

// splitOpenAIConcatenatedJSONDocuments recognizes the narrow corruption shape
// produced when multiple complete Responses events arrive in one transport
// message. Other malformed payloads are left untouched for normal error paths.
func splitOpenAIConcatenatedJSONDocuments(payload []byte) ([][]byte, bool) {
	payload = bytes.TrimSpace(payload)
	if len(payload) == 0 || len(payload) > maxOpenAIConcatenatedJSONBytes || json.Valid(payload) {
		return nil, false
	}

	decoder := json.NewDecoder(bytes.NewReader(payload))
	documents := make([][]byte, 0, 2)
	for {
		var raw json.RawMessage
		err := decoder.Decode(&raw)
		if err != nil {
			if err == io.EOF && len(documents) > 1 {
				return documents, true
			}
			return nil, false
		}
		raw = bytes.TrimSpace(raw)
		var envelope struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(raw, &envelope); err != nil {
			return nil, false
		}
		eventType := strings.TrimSpace(envelope.Type)
		if eventType == "" || strings.ContainsAny(eventType, "\r\n") {
			return nil, false
		}
		if len(documents) == maxOpenAIConcatenatedJSONDocuments {
			return nil, false
		}
		documents = append(documents, raw)
	}
}

type openAISSEJSONDocumentScanner struct {
	scanner    *bufio.Scanner
	lines      strings.Builder
	lastHeader string
	pending    []string
	current    string
	buffered   []string
	inEvent    bool
	// Physical splitting is separate from a rejected diagnostic alias.
	repaired atomic.Bool
	// A reader running ahead on another goroutine can detect ambiguous
	// framing or synthesize blank lines when repairing concatenated data.
	unsafeAliasBoundary atomic.Bool
}

func newOpenAISSEJSONDocumentScanner(scanner *bufio.Scanner) *openAISSEJSONDocumentScanner {
	return &openAISSEJSONDocumentScanner{scanner: scanner}
}

// The queue, first-output stage and multi-line parser can retain strings
// past Scan. Pack short lines into small immutable pages, never into scanner
// storage. Reset drops a full page without overwriting outstanding views.
func (s *openAISSEJSONDocumentScanner) ownLine(raw []byte) string {
	if len(raw) == 0 {
		return ""
	}
	const pageSize = 4096
	if len(raw) > pageSize/4 {
		return string(raw)
	}
	if bytes.HasPrefix(raw, []byte("event:")) {
		if string(raw) != s.lastHeader {
			s.lastHeader = string(raw)
		}
		return s.lastHeader
	}
	if s.lines.Cap()-s.lines.Len() < len(raw) {
		s.lines.Reset()
		s.lines.Grow(pageSize)
	}
	start := s.lines.Len()
	_, _ = s.lines.Write(raw) // strings.Builder always accepts the full slice.
	return s.lines.String()[start:]
}

// Some relays use an empty data field as a heartbeat. JSON clients try to
// decode it, even when the event is named "keepalive". Look ahead only for
// these prefixes because a blank line inside a multiline payload is legitimate.
// Pass through oversized prefixes and explicitly typed responses/errors.
func (s *openAISSEJSONDocumentScanner) nextLine() (string, bool) {
	if len(s.buffered) > 0 {
		line := s.buffered[0]
		s.buffered[0] = ""
		s.buffered = s.buffered[1:]
		return line, true
	}
	const maxPrefixBytes = 8 * 1024
	const maxPrefixLines = 16
	var prefix []string
	size := 0
	sawEmpty := false
	for s.scanner.Scan() {
		line := s.ownLine(s.scanner.Bytes())
		if !s.inEvent {
			if line == "" && sawEmpty {
				prefix = prefix[:0]
				size, sawEmpty = 0, false
				continue
			}
			if len(prefix) < maxPrefixLines && size+len(line) <= maxPrefixBytes {
				data, isData := extractOpenAISSEDataLine(line)
				empty := (isData && data == "") || line == "data"
				event, _ := extractOpenAISSEEventLine(line)
				if empty || event == "keepalive" || event == "ping" || event == "message" ||
					(len(prefix) > 0 && strings.HasPrefix(line, ":")) ||
					strings.HasPrefix(line, "id:") || strings.HasPrefix(line, "retry:") {
					sawEmpty = sawEmpty || empty
					size += len(line)
					prefix = append(prefix, line)
					continue
				}
			}
		}
		s.inEvent = line != "" && (s.inEvent || !strings.HasPrefix(line, ":"))
		if len(prefix) == 0 {
			return line, true
		}
		s.buffered = append(prefix[1:], line)
		return prefix[0], true
	}
	if len(prefix) > 0 && !sawEmpty {
		s.buffered = prefix[1:]
		return prefix[0], true
	}
	return "", false
}

func (s *openAISSEJSONDocumentScanner) Scan() bool {
	if len(s.pending) > 0 {
		s.current = s.pending[0]
		s.pending = s.pending[1:]
		return true
	}
	if s.scanner == nil {
		return false
	}
	line, ok := s.nextLine()
	if !ok {
		return false
	}

	data, ok := extractOpenAISSEDataLine(line)
	if !ok {
		s.current = line
		return true
	}
	if len(data) > maxOpenAIConcatenatedJSONBytes {
		s.current = line
		return true
	}
	// Every repairable document is a typed object. A second object
	// requires an opening brace after a closing brace, even with whitespace.
	end := strings.IndexByte(data, '}')
	if end < 0 || !strings.Contains(data[end+1:], "{") {
		s.current = line
		return true
	}
	documents, repaired := splitOpenAIConcatenatedJSONDocuments(streamEventBytes(data))
	if !repaired {
		s.current = line
		return true
	}

	s.repaired.Store(true)
	s.unsafeAliasBoundary.Store(true)
	expanded := make([]string, 0, len(documents)*3)
	for i, document := range documents {
		if i > 0 {
			var envelope struct {
				Type string `json:"type"`
			}
			_ = json.Unmarshal(document, &envelope)
			expanded = append(expanded, "event: "+strings.TrimSpace(envelope.Type))
		}
		expanded = append(expanded, "data: "+string(document), "")
	}
	s.current = expanded[0]
	s.pending = expanded[1:]
	s.inEvent = false
	return true
}

func (s *openAISSEJSONDocumentScanner) Text() string {
	return s.current
}

func (s *openAISSEJSONDocumentScanner) Err() error {
	if s.scanner == nil {
		return nil
	}
	return s.scanner.Err()
}
