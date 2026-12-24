//go:build unit

package service

import (
	"bytes"
	"compress/gzip"
	"io"
	"strings"
	"testing"

	pluginv1 "github.com/Wei-Shaw/sub2api/pkg/pluginapi/v1"
	"github.com/stretchr/testify/require"
)

func TestPluginResponseLengthRawDeclarations(t *testing.T) {
	values := func(v ...string) *pluginv1.HeaderValues { return &pluginv1.HeaderValues{Values: v} }
	for _, tc := range []struct {
		name    string
		start   int64
		headers map[string]*pluginv1.HeaderValues
		want    int64
		bad     bool
	}{
		{"no_scalar_presence", 0, nil, -1, false},
		{"unknown", -1, nil, -1, false},
		{"start", 12, nil, 12, false},
		{"negative", -2, nil, 0, true},
		{"canonical", 12, map[string]*pluginv1.HeaderValues{"Content-Length": values("12")}, 12, false},
		{"lower", 12, map[string]*pluginv1.HeaderValues{"content-length": values("12")}, 12, false},
		{"mixed", 12, map[string]*pluginv1.HeaderValues{"cOnTeNt-LeNgTh": values("12")}, 12, false},
		{"lower_unknown", -1, map[string]*pluginv1.HeaderValues{"content-length": values("12")}, 12, false},
		{"header_zero", 0, map[string]*pluginv1.HeaderValues{"content-length": values("0")}, 0, false},
		{"lower_conflict", 12, map[string]*pluginv1.HeaderValues{"content-length": values("24")}, 0, true},
		{"cross_case_same", 12, map[string]*pluginv1.HeaderValues{"Content-Length": values("12"), "content-length": values("12")}, 0, true},
		{"cross_case_different", 12, map[string]*pluginv1.HeaderValues{"Content-Length": values("12"), "content-length": values("24")}, 0, true},
		{"duplicate_same", 12, map[string]*pluginv1.HeaderValues{"Content-Length": values("12", "12")}, 0, true},
		{"duplicate_different", 12, map[string]*pluginv1.HeaderValues{"Content-Length": values("12", "24")}, 0, true},
		{"nil_declaration", 12, map[string]*pluginv1.HeaderValues{"content-length": nil}, 0, true},
		{"empty_values", 12, map[string]*pluginv1.HeaderValues{"content-length": values()}, 0, true},
		{"invalid", 12, map[string]*pluginv1.HeaderValues{"content-length": values("invalid")}, 0, true},
		{"signed", 12, map[string]*pluginv1.HeaderValues{"content-length": values("+12")}, 0, true},
		{"comma", 12, map[string]*pluginv1.HeaderValues{"content-length": values("12,12")}, 0, true},
		{"overflow", -1, map[string]*pluginv1.HeaderValues{"content-length": values("9223372036854775808")}, 0, true},
		{"ows", 12, map[string]*pluginv1.HeaderValues{"content-length": values(" \t12\t ")}, 12, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := pluginResponseLength(&pluginv1.ForwardResponseStart{ContentLength: tc.start, Headers: tc.headers})
			if tc.bad {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
	// Canonicalization happens after validation and must merge, never overwrite.
	h := headersFromPlugin(map[string]*pluginv1.HeaderValues{"x-fixture": values("lower"), "X-Fixture": values("canonical")})
	require.ElementsMatch(t, []string{"lower", "canonical"}, h.Values("X-Fixture"))
}

func TestPluginResponseEndBodyCount(t *testing.T) {
	const body = `{"error":{"message":"throttled"}}`
	n := int64(len(body))
	for _, tc := range []struct {
		name          string
		expected, end int64
		omit, bad     bool
	}{
		{"exact", n, n, false, false},
		{"unknown_exact", -1, n, false, false},
		{"end_unspecified", -1, 0, false, false},
		{"end_conflict", n, n + 12, false, true},
		{"end_negative", n, -1, false, true},
		{"short", n + 12, n, false, true},
		{"long", n - 1, n, false, true},
		{"no_end", n, n, true, true},
		{"unknown_no_end", -1, 0, true, true},
		{"explicit_empty", 0, 0, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rpc := &turnTestRPC{frames: []*pluginv1.ForwardResponse{{Frame: &pluginv1.ForwardResponse_BodyChunk{BodyChunk: []byte(body)}}}}
			if !tc.omit {
				rpc.frames = append(rpc.frames, &pluginv1.ForwardResponse{Frame: &pluginv1.ForwardResponse_End{End: &pluginv1.ForwardResponseEnd{BytesReceived: tc.end}}})
			}
			sent := make(chan error, 1)
			sent <- nil
			reader, writer := io.Pipe()
			go receivePluginResponseBody(rpc, writer, sent, tc.expected)
			got, err := io.ReadAll(reader)
			reader.Close()
			if tc.bad {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
				require.Equal(t, body, string(got))
			}
		})
	}
}

func TestPluginResponseCompressedRepresentationCount(t *testing.T) {
	plain := strings.Repeat("fixture", 100)
	var packed bytes.Buffer
	zipper := gzip.NewWriter(&packed)
	_, err := io.WriteString(zipper, plain)
	require.NoError(t, err)
	require.NoError(t, zipper.Close())
	require.NotEqual(t, len(plain), packed.Len())
	for _, endCount := range []int64{int64(packed.Len()), int64(len(plain))} {
		rpc := &turnTestRPC{frames: []*pluginv1.ForwardResponse{
			{Frame: &pluginv1.ForwardResponse_BodyChunk{BodyChunk: packed.Bytes()}},
			{Frame: &pluginv1.ForwardResponse_End{End: &pluginv1.ForwardResponseEnd{BytesReceived: endCount}}},
		}}
		sent := make(chan error, 1)
		sent <- nil
		reader, writer := io.Pipe()
		go receivePluginResponseBody(rpc, writer, sent, int64(packed.Len()))
		got, err := io.ReadAll(reader)
		reader.Close()
		if endCount == int64(packed.Len()) {
			require.NoError(t, err)
			require.Equal(t, packed.Bytes(), got)
		} else {
			require.Error(t, err)
		}
	}
}
