//go:build unit

package service

// Test-only, no external process. A local receiver implements the RPC interface.
// It transmits only the synthetic request body to the private httptest listener.
import (
	"bytes"
	"context"
	"errors"
	"fmt"
	pluginv1 "github.com/Wei-Shaw/sub2api/pkg/pluginapi/v1"
	hcplugin "github.com/hashicorp/go-plugin"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

type turnLocalPluginClient struct {
	pluginv1.TransportPluginClient
	url   string
	short bool
}
type turnLocalRPC struct {
	pluginv1.TransportPlugin_ForwardClient
	ctx      context.Context
	done     chan struct{}
	input    bytes.Buffer
	url      string
	short    bool
	i        int
	response []byte
}

func (p *turnLocalPluginClient) Forward(ctx context.Context, _ ...grpc.CallOption) (pluginv1.TransportPlugin_ForwardClient, error) {
	return &turnLocalRPC{ctx: ctx, done: make(chan struct{}), url: p.url, short: p.short}, nil
}
func (s *turnLocalRPC) Send(m *pluginv1.ForwardRequest) error {
	if b := m.GetBodyChunk(); len(b) > 0 {
		s.input.Write(b)
	}
	return nil
}
func (s *turnLocalRPC) CloseSend() error         { close(s.done); return nil }
func (s *turnLocalRPC) Context() context.Context { return s.ctx }
func (s *turnLocalRPC) Recv() (*pluginv1.ForwardResponse, error) {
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
		if s.short && r.StatusCode == 429 {
			length += 100
			r.Header.Set("Content-Length", fmt.Sprint(length))
		}
		return &pluginv1.ForwardResponse{Frame: &pluginv1.ForwardResponse_Start{Start: &pluginv1.ForwardResponseStart{StatusCode: int32(r.StatusCode), Status: r.Status, Protocol: "HTTP/1.1", Headers: headersToPlugin(r.Header), ContentLength: length}}}, nil
	case 2:
		return &pluginv1.ForwardResponse{Frame: &pluginv1.ForwardResponse_BodyChunk{BodyChunk: s.response}}, nil
	case 3:

		return &pluginv1.ForwardResponse{Frame: &pluginv1.ForwardResponse_End{End: &pluginv1.ForwardResponseEnd{}}}, nil
	}
	return nil, io.EOF
}
func testTurnPlugin(url string, short bool) *PluginManager {
	pm := &PluginManager{}
	pm.route.Store(&pluginRoute{pluginID: 1, rolloutPercent: 100, runtime: &pluginRuntime{client: &hcplugin.Client{}, api: &turnLocalPluginClient{url: url, short: short}, done: make(chan struct{})}})
	return pm
}

type turnTeamStore struct {
	teamKeyStore
	dispatches atomic.Int32
	fail       bool
	phases     []string
	released   int
}

func (s *turnTeamStore) DispatchTeam(context.Context, TeamHold) error {
	s.dispatches.Add(1)
	if s.fail {
		return errors.New("fixture dispatch failure")
	}
	return nil
}
func (s *turnTeamStore) ObserveTeam(_ context.Context, _ TeamHold, phase, _, _ string) error {
	s.phases = append(s.phases, phase)
	return nil
}
func (s *turnTeamStore) ReleaseTeam(context.Context, TeamHold) error { s.released++; return nil }
func TestTeamPluginDispatchPrecedesRPC(t *testing.T) {
	for _, mode := range []string{"success", "rejection", "meter", "short", "bad400", "timeout", "blocked"} {
		t.Run(mode, func(t *testing.T) {
			store := &turnTeamStore{fail: mode == "blocked"}
			state := &teamRequest{store: store, reserved: true}
			ctx := context.WithValue(t.Context(), teamContextKey{}, state)
			var sends atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if store.dispatches.Load() == 0 {
					t.Error("RPC preceded durable dispatch")
				}
				b, err := io.ReadAll(r.Body)
				if err != nil || string(b) != "fixture" {
					t.Error("unexpected command")
				}
				if sends.Add(1) == 2 || mode == "success" {
					w.WriteHeader(200)
					_, _ = io.WriteString(w, "fixture")
					return
				}
				status := 429
				if mode == "bad400" {
					status = 400
				}
				if mode == "timeout" {
					status = 504
				}
				w.WriteHeader(status)
				if mode == "meter" || mode == "bad400" {
					_, _ = io.WriteString(w, `{"error":{"message":"fixture"},"usage":{"input_tokens":1}}`)
				} else {
					_, _ = io.WriteString(w, `{"error":{"message":"throttled"}}`)
				}
			}))
			defer server.Close()
			manager := testTurnPlugin(server.URL, mode == "short")
			account := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeOAuth}
			send := func() error {
				req, err := http.NewRequestWithContext(ctx, "POST", server.URL, strings.NewReader("fixture"))
				require.NoError(t, err)
				resp, handled, err := manager.RoundTripOpenAIOAuth(ctx, req, "", account)
				require.True(t, handled)
				if resp != nil {
					_, _ = io.ReadAll(resp.Body)
					resp.Body.Close()
				}
				return err
			}
			err := send()
			if mode == "blocked" {
				require.Error(t, err)
				require.Zero(t, sends.Load())
				return
			}
			require.NoError(t, err)
			err = send()
			if mode == "rejection" {
				require.NoError(t, err)
				require.EqualValues(t, 2, sends.Load())
				require.EqualValues(t, 2, store.dispatches.Load())
			} else {
				require.Error(t, err)
				require.EqualValues(t, 1, sends.Load())
			}
			state.finish()
			require.Zero(t, store.released)
		})
	}
}
