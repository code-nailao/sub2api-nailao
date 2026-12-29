//go:build integration

package sourcesnotifications

import (
	"bufio"
	"context"
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
	"github.com/Wei-Shaw/sub2api/internal/pkg/tlsfingerprint"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

type localChannels struct{ service.AccountRepository }

func (localChannels) GetByID(_ context.Context, id int64) (*service.Account, error) {
	if id < 1 || id > 2 {
		return nil, service.ErrAccountNotFound
	}
	status := service.StatusActive
	if id == 2 {
		status = service.StatusError
	}
	return &service.Account{ID: id, Name: fmt.Sprint(id), Type: service.AccountTypeAPIKey, Platform: service.PlatformOpenAI,
		Status: status, Schedulable: true, Concurrency: 3, Credentials: map[string]any{
			"api_key": "fixture", "base_url": fmt.Sprintf("https://channel%d.invalid", id),
			"model_mapping": map[string]any{"fixture-text": "fixture-text"},
		}}, nil
}
func (l localChannels) GetByIDs(ctx context.Context, ids []int64) ([]*service.Account, error) {
	var out []*service.Account
	for _, id := range ids {
		if a, err := l.GetByID(ctx, id); err == nil {
			out = append(out, a)
		}
	}
	return out, nil
}
func (l localChannels) ListAllWithFilters(ctx context.Context, _, _, _, _ string, _ int64, _ string) ([]service.Account, error) {
	var all []service.Account
	for i := int64(1); ; i++ {
		a, err := l.GetByID(ctx, i)
		if err != nil {
			break
		}
		all = append(all, *a)
	}
	return all, nil
}

type unhealthyChannels struct {
	localChannels
	rotated bool
}

func (r *unhealthyChannels) GetByID(ctx context.Context, id int64) (*service.Account, error) {
	a, err := r.localChannels.GetByID(ctx, 2)
	a.ID = id
	if r.rotated {
		a.Credentials["api_key"] = "changed-fixture"
	}
	return a, err
}

type blockingTransport struct {
	service.HTTPUpstream
	input *bufio.Scanner
	calls int
	repo  *unhealthyChannels
}

func (r *blockingTransport) DoWithTLS(req *http.Request, proxy string, id int64, slots int, profile *tlsfingerprint.Profile) (*http.Response, error) {
	r.calls++
	if r.input != nil {
		fmt.Println("CHECK SENT")
		if !r.input.Scan() || r.input.Text() != "finish" {
			return nil, io.EOF
		}
	} else if r.repo != nil {
		r.repo.rotated = true
	}
	return &http.Response{StatusCode: http.StatusGatewayTimeout, Body: io.NopCloser(strings.NewReader(""))}, nil
}
func healthFixture(db *sql.DB, repo *unhealthyChannels, transport *blockingTransport) *service.AccountTestService {
	svc := service.NewAccountTestService(repo, nil, nil, nil, nil, transport, &config.Config{}, nil)
	svc.SetHealthRetestDatabase(db)
	return svc
}
func healthInput(t *testing.T, s *service.AccountTestService, id int64) (service.AccountCapabilityRequest, bool) {
	t.Helper()
	report, err := s.HealthRetestPreview(t.Context(), id, "fixture-text", 3)
	require.NoError(t, err)
	return service.AccountCapabilityRequest{OperatorID: 3, ModelID: "fixture-text", Protocol: report.Protocol, RouteID: report.RouteID,
		Capability: "health", ConfirmCost: true, ConfirmMaxTurns: 1, Ticket: report.Ticket}, report.PreviousUnknown
}

// Child test binaries share only the freshly initialized private socket.
// Their capability caches, route secrets and transports are independent.
func TestHealthProcessChild(t *testing.T) {
	socket := os.Getenv("FORECAST_TEST_SOCKET")
	if socket == "" {
		return
	}
	require.True(t, strings.HasPrefix(filepath.Base(socket), "notifications-pg-"))
	require.Equal(t, filepath.Clean(os.TempDir()), filepath.Dir(socket))
	db, err := sql.Open("postgres", "host="+socket+" dbname=postgres user=notifications_test sslmode=disable statement_timeout=5000")
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	scanner := bufio.NewScanner(os.Stdin)
	svc := healthFixture(db, &unhealthyChannels{}, &blockingTransport{input: scanner})
	fmt.Println("CHECK READY")
	for scanner.Scan() {
		id, err := strconv.ParseInt(scanner.Text(), 10, 64)
		require.NoError(t, err)
		in, _ := healthInput(t, svc, id)
		report, err := svc.CheckAccountCapability(t.Context(), id, in)
		if err != nil {
			fmt.Println("CHECK", infraerrors.Reason(err))
			continue
		}
		require.True(t, report.Health.TimedOut)
		fmt.Println("CHECK TIMEOUT")
	}
}

type checkProcess struct {
	input  io.WriteCloser
	output *bufio.Scanner
}

func (p checkProcess) send(t *testing.T, value string) {
	t.Helper()
	_, err := fmt.Fprintln(p.input, value)
	require.NoError(t, err)
}
func (p checkProcess) expect(t *testing.T, want string) {
	t.Helper()
	for p.output.Scan() {
		if strings.HasPrefix(p.output.Text(), "CHECK ") {
			require.Equal(t, "CHECK "+want, p.output.Text())
			return
		}
	}
	t.Fatal("child stopped before expected state")
}
func TestHealthTwoProcessesAndSharedBudget(t *testing.T) {
	db := notificationDB(t)
	var socket string
	require.NoError(t, db.QueryRow("SHOW unix_socket_directories").Scan(&socket))
	binary, err := os.Executable()
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.WithoutCancel(t.Context()), 45*time.Second)
	t.Cleanup(cancel)
	start := func() checkProcess {
		cmd := exec.CommandContext(ctx, binary, "-test.run=^TestHealthProcessChild$")
		cmd.Env = []string{"PGPASSFILE=" + os.DevNull, "TMPDIR=" + filepath.Dir(socket), "FORECAST_TEST_SOCKET=" + socket, "GOMAXPROCS=1"}
		in, err := cmd.StdinPipe()
		require.NoError(t, err)
		out, err := cmd.StdoutPipe()
		require.NoError(t, err)
		require.NoError(t, cmd.Start())
		t.Cleanup(func() { _ = in.Close(); require.NoError(t, cmd.Wait()) })
		p := checkProcess{input: in, output: bufio.NewScanner(out)}
		p.expect(t, "READY")
		return p
	}
	p, q := start(), start()
	p.send(t, "1")
	p.expect(t, "SENT")
	q.send(t, "1")
	q.expect(t, "RETEST_LIMIT")
	q.send(t, "2")
	q.expect(t, "SENT")
	// Both slots are now held by separate processes, including across batches.
	transport := &blockingTransport{}
	third := healthFixture(db, &unhealthyChannels{}, transport)
	submit := func(id int64) error {
		in, _ := healthInput(t, third, id)
		_, err := third.CheckAccountCapability(ctx, id, in)
		return err
	}
	require.Equal(t, "RETEST_LIMIT", infraerrors.Reason(submit(3)))
	require.Zero(t, transport.calls)
	for _, child := range []checkProcess{p, q} {
		child.send(t, "finish")
		child.expect(t, "TIMEOUT")
	}
	for _, id := range []int64{3, 4, 5} {
		require.NoError(t, submit(id))
	}
	require.Equal(t, "RETEST_LIMIT", infraerrors.Reason(submit(6)))
	require.Equal(t, 3, transport.calls)
	var count int
	require.NoError(t, db.QueryRow("SELECT count(*) FROM sources_health_retests WHERE uncertain AND timed_out").Scan(&count))
	require.Equal(t, 5, count)
}

func TestHealthUncertainReceiptAndStoreFailure(t *testing.T) {
	db := notificationDB(t)
	channels := &unhealthyChannels{}
	transport := &blockingTransport{repo: channels}
	svc := healthFixture(db, channels, transport)
	in, _ := healthInput(t, svc, 1)
	check := func(input service.AccountCapabilityRequest) string {
		_, err := svc.CheckAccountCapability(t.Context(), 1, input)
		if err == nil {
			return "ok"
		}
		return infraerrors.Reason(err)
	}
	forged := in
	forged.OperatorID++
	require.Equal(t, "RETEST_PREVIEW", check(forged))
	require.Zero(t, transport.calls)
	require.Equal(t, "CAPABILITY_RESULT_STALE", check(in))
	newer, unknown := healthInput(t, svc, 1)
	require.True(t, unknown)
	require.Equal(t, "RETEST_LIMIT", check(newer))
	require.Equal(t, 1, transport.calls)
	execSQL(t, db, "UPDATE sources_health_retests SET started_at=now()-interval '7 minutes',finished_at=now()-interval '6 minutes'")
	svc = healthFixture(db, channels, transport)
	newer, unknown = healthInput(t, svc, 1)
	require.True(t, unknown)
	require.Equal(t, "RETEST_REVIEW_REQUIRED", check(newer))
	newer.Reviewed = true
	require.Equal(t, "ok", check(newer))
	require.Equal(t, 2, transport.calls)
	svc = healthFixture(db, channels, transport)
	require.Equal(t, "RETEST_LIMIT", check(newer))
	execSQL(t, db, "UPDATE sources_health_retests SET started_at=started_at-interval '7 minutes',finished_at=finished_at-interval '7 minutes'")
	newer.Reviewed = true
	require.Equal(t, "RETEST_PREVIEW", check(newer))
	input, _ := healthInput(t, svc, 1)
	require.NoError(t, db.Close())
	require.Equal(t, "RETEST_UNAVAILABLE", check(input))
	require.Equal(t, 2, transport.calls)
}
