//go:build unit

package service

// Test-only, no external process. A local receiver implements the RPC interface.
// It transmits only the synthetic request body to the private httptest listener.
import (
	"bytes"
	"context"
	"fmt"
	pluginv1 "github.com/Wei-Shaw/sub2api/pkg/pluginapi/v1"
	hcplugin "github.com/hashicorp/go-plugin"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

type lengthPluginClient struct {
	pluginv1.TransportPluginClient
	url   string
	mode  string
	watch func(int64)
}
type lengthRPC struct {
	pluginv1.TransportPlugin_ForwardClient
	ctx      context.Context
	done     chan struct{}
	input    bytes.Buffer
	url      string
	mode     string
	watch    func(int64)
	i        int
	response []byte
}

func (p *lengthPluginClient) Forward(ctx context.Context, _ ...grpc.CallOption) (pluginv1.TransportPlugin_ForwardClient, error) {
	return &lengthRPC{ctx: ctx, done: make(chan struct{}), url: p.url, mode: p.mode, watch: p.watch}, nil
}
func (s *lengthRPC) Send(m *pluginv1.ForwardRequest) error {
	if start := m.GetStart(); start != nil {
		s.watch(start.AccountId)
	}
	if b := m.GetBodyChunk(); len(b) > 0 {
		s.input.Write(b)
	}
	return nil
}
func (s *lengthRPC) CloseSend() error         { close(s.done); return nil }
func (s *lengthRPC) Context() context.Context { return s.ctx }
func (s *lengthRPC) Recv() (*pluginv1.ForwardResponse, error) {
	s.i++
	switch s.i {
	case 1:
		<-s.done
		if !strings.HasPrefix(s.url, "http://127.0.0.1:") {
			return nil, fmt.Errorf("non-local")
		}
		req, err := http.NewRequestWithContext(s.ctx, "POST", s.url, &s.input)
		if err != nil {
			return nil, err
		}
		c := http.Client{Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}
		r, err := c.Do(req)
		if err != nil {
			return nil, err
		}
		defer r.Body.Close()
		s.response, err = io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		length := int64(len(s.response))
		if r.StatusCode == 429 {
			switch s.mode {

			case "rpc-mixed-case":
				r.Header.Del("Content-Length")
				r.Header["cOnTeNt-LeNgTh"] = []string{fmt.Sprint(length + 12)}
			case "rpc-double-same":
				r.Header["Content-Length"] = []string{fmt.Sprint(length), fmt.Sprint(length)}
			case "rpc-cross-same":
				r.Header.Set("Content-Length", fmt.Sprint(length))
				r.Header["content-length"] = []string{fmt.Sprint(length)}
			case "rpc-start-unspecified":
				length = 0
				r.Header.Del("Content-Length")
			case "rpc-end-negative":
				r.Header.Del("Content-Length")

			case "rpc-short":
				length += 8
				r.Header.Set("Content-Length", fmt.Sprint(length))
			case "rpc-long":
				length -= 3
				r.Header.Set("Content-Length", fmt.Sprint(length))
			case "rpc-mismatch":
				r.Header.Set("Content-Length", fmt.Sprint(length+12))
			case "rpc-lower-unknown":
				length = -1
				r.Header.Del("Content-Length")
				r.Header["content-length"] = []string{fmt.Sprint(len(s.response) + 12)}
			case "rpc-lower":
				r.Header.Del("Content-Length")
				r.Header["content-length"] = []string{fmt.Sprint(length + 12)}
			case "rpc-mixed":
				r.Header.Set("Content-Length", fmt.Sprint(length))
				r.Header["content-length"] = []string{fmt.Sprint(length + 12)}
			case "rpc-invalid":
				r.Header.Set("Content-Length", "invalid")
			case "rpc-complete-unknown":
				length = -1
				r.Header.Del("Content-Length")
			case "rpc-noend-unknown":
				length = -1
				r.Header.Del("Content-Length")
			case "rpc-double":
				r.Header["Content-Length"] = []string{fmt.Sprint(length), fmt.Sprint(length + 12)}
			}
		}
		return &pluginv1.ForwardResponse{Frame: &pluginv1.ForwardResponse_Start{Start: &pluginv1.ForwardResponseStart{StatusCode: int32(r.StatusCode), Status: r.Status, Protocol: "HTTP/1.1", Headers: headersToPlugin(r.Header), ContentLength: length}}}, nil
	case 2:
		return &pluginv1.ForwardResponse{Frame: &pluginv1.ForwardResponse_BodyChunk{BodyChunk: s.response}}, nil
	case 3:
		if s.mode == "rpc-noend" || s.mode == "rpc-noend-unknown" {
			return nil, io.EOF
		}

		count := int64(len(s.response))
		if s.mode == "rpc-end-negative" {
			count = -1
		}
		if s.mode == "rpc-end-conflict" {
			count += 12
		}
		return &pluginv1.ForwardResponse{Frame: &pluginv1.ForwardResponse_End{End: &pluginv1.ForwardResponseEnd{BytesReceived: count}}}, nil
	}
	return nil, io.EOF
}

type lengthGRPCServer struct {
	pluginv1.UnimplementedTransportPluginServer
	url, mode string
	watch     func(int64)
}

func (l *lengthGRPCServer) Forward(stream grpc.BidiStreamingServer[pluginv1.ForwardRequest, pluginv1.ForwardResponse]) error {
	mock := &lengthRPC{ctx: stream.Context(), done: make(chan struct{}), url: l.url, mode: l.mode, watch: l.watch}
	for {
		packet, e := stream.Recv()
		if e == io.EOF {
			break
		}
		if e != nil {
			return e
		}
		if e = mock.Send(packet); e != nil {
			return e
		}
	}
	_ = mock.CloseSend()
	for {
		v, e := mock.Recv()
		if e == io.EOF {
			return nil
		}
		if e != nil {
			return e
		}
		if e = stream.Send(v); e != nil {
			return e
		}
		if v.GetEnd() != nil {
			return nil
		}
	}
}
func newLengthTestPlugin(t *testing.T, url, mode string, watch func(int64)) *PluginManager {
	listener, e := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, e)
	srv := grpc.NewServer()
	pluginv1.RegisterTransportPluginServer(srv, &lengthGRPCServer{url: url, mode: mode, watch: watch})
	go func() { _ = srv.Serve(listener) }()
	t.Cleanup(srv.Stop)
	conn, e := grpc.NewClient("passthrough:///"+listener.Addr().String(), grpc.WithTransportCredentials(insecure.NewCredentials()))
	require.NoError(t, e)
	t.Cleanup(func() { _ = conn.Close() })
	pm := &PluginManager{}
	pm.route.Store(&pluginRoute{pluginID: 1, rolloutPercent: 100, runtime: &pluginRuntime{client: &hcplugin.Client{}, api: pluginv1.NewTransportPluginClient(conn), done: make(chan struct{})}})
	return pm
}

// This permanent transport regression uses actual local gRPC, distinct from
// the database-backed handler audit. All payloads and accounts are synthetic.
func TestPluginLengthGRPCTurnProtection(t *testing.T) {
	for _, team := range []bool{false, true} {
		for _, mode := range []string{"complete", "rpc-complete-unknown", "rpc-start-unspecified", "rpc-lower", "rpc-lower-unknown", "rpc-mixed", "rpc-mixed-case", "rpc-double-same", "rpc-cross-same", "rpc-end-conflict", "rpc-end-negative", "rpc-noend", "rpc-noend-unknown", "rpc-short", "rpc-long", "rpc-invalid"} {
			t.Run(fmt.Sprintf("team=%t/%s", team, mode), func(t *testing.T) {
				var sends atomic.Int32
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					b, err := io.ReadAll(r.Body)
					require.NoError(t, err)
					require.Equal(t, "fixture", string(b))
					if sends.Add(1) == 1 {
						w.WriteHeader(429)
						_, _ = io.WriteString(w, `{"error":{"message":"throttled"}}`)
					} else {
						_, _ = io.WriteString(w, "fixture")
					}
				}))
				defer server.Close()
				ctx := t.Context()
				var recorder *dispatchRecorder
				var teamStore *turnTeamStore
				if team {
					teamStore = &turnTeamStore{}
					ctx = context.WithValue(ctx, teamContextKey{}, &teamRequest{store: teamStore, reserved: true})
				} else {
					ctx, recorder = testDispatch(t)
				}
				var starts atomic.Int32
				manager := newLengthTestPlugin(t, server.URL, mode, func(int64) {
					n := starts.Add(1)
					if team {
						require.EqualValues(t, n, teamStore.dispatches.Load())
					} else {
						require.Len(t, recorder.seq, int(n))
					}
				})
				account := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeOAuth}
				send := func() error {
					req, err := http.NewRequestWithContext(ctx, "POST", server.URL, strings.NewReader("fixture"))
					require.NoError(t, err)
					response, handled, err := manager.RoundTripOpenAIOAuth(ctx, req, "", account)
					require.True(t, handled)
					if response != nil {
						_, _ = io.ReadAll(response.Body)
						response.Body.Close()
					}
					return err
				}
				_ = send()
				err := send()
				trusted := mode == "complete" || mode == "rpc-complete-unknown" || mode == "rpc-start-unspecified"
				if trusted {
					require.NoError(t, err)
					require.EqualValues(t, 2, sends.Load())
				} else {
					require.Error(t, err)
					require.EqualValues(t, 1, sends.Load())
				}
				require.Equal(t, sends.Load(), starts.Load())
			})
		}
	}
}
