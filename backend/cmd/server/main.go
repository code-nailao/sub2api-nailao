package main

//go:generate go run github.com/google/wire/cmd/wire

import (
	"context"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	_ "github.com/Wei-Shaw/sub2api/ent/runtime"
	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/Wei-Shaw/sub2api/internal/processrole"
	"github.com/Wei-Shaw/sub2api/internal/server/drain"
	"github.com/Wei-Shaw/sub2api/internal/server/graceful"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/setup"
	"github.com/Wei-Shaw/sub2api/internal/web"

	"github.com/gin-gonic/gin"
)

//go:embed VERSION
var embeddedVersion string

// Build-time variables (can be set by ldflags)
var (
	Version   = ""
	Commit    = "unknown"
	Date      = "unknown"
	BuildType = "source" // "source" for manual builds, "release" for CI builds (set by ldflags)
)

func init() {
	// 如果 Version 已通过 ldflags 注入（例如 -X main.Version=...），则不要覆盖。
	if strings.TrimSpace(Version) != "" {
		return
	}

	// 默认从 embedded VERSION 文件读取版本号（编译期打包进二进制）。
	Version = strings.TrimSpace(embeddedVersion)
	if Version == "" {
		Version = "0.0.0-dev"
	}
}

// initLogger configures the default slog handler based on gin.Mode().
// In non-release mode, Debug level logs are enabled.
func main() {
	logger.InitBootstrap()
	defer logger.Sync()

	// Parse command line flags
	setupMode := flag.Bool("setup", false, "Run setup wizard in CLI mode")
	showVersion := flag.Bool("version", false, "Show version information")
	migrateOnly := flag.String("migrate-only", "", "Apply exactly these reviewed pending migration filenames (comma separated), then exit without starting Main")
	flag.Parse()

	if runSourcesDeployCommand(*setupMode || *showVersion || sourcesMigrationRequested(flag.CommandLine)) {
		return
	}
	if sourcesMigrationRequested(flag.CommandLine) {
		if *setupMode || *showVersion {
			log.Fatal("Migration-only cannot be combined with setup or version")
		}
		if err := runSourcesMigrationsOnly(*migrateOnly); err != nil {
			log.Fatalf("Migration-only failed: %v", err)
		}
		log.Println("Reviewed migrations applied; no Main process or background services were started")
		return
	}

	if *showVersion {
		log.Printf("Sub2API %s (commit: %s, built: %s)\n", Version, Commit, Date)
		return
	}
	runtime, err := processrole.Initialize()
	if err != nil {
		log.Fatalf("Invalid native process role or background ownership: %v", err)
	}
	// Ownership precedes setup too: auto-setup applies migrations and may create
	// an administrator before normal dependency construction starts.
	if !processrole.BackgroundEnabled() && (*setupMode || setup.NeedsSetup()) {
		log.Fatal("Serving requires an already initialized database and deployment configuration; setup belongs to the background owner")
	}

	// CLI setup mode
	if *setupMode {
		if err := setup.RunCLI(); err != nil {
			log.Fatalf("Setup failed: %v", err)
		}
		return
	}

	// Sources owns the listening process and the background file lock. Never
	// start an inner supervisor or inherit descriptors from another worker.
	if os.Getenv(graceful.WorkerEnv) == "1" {
		log.Fatal("Sources process roles do not support inherited worker descriptors")
	}
	rt, err := graceful.InitRuntime()
	if err != nil {
		fatalStartupError("initialize signals", err)
	}
	defer rt.Close()

	// Check if setup is needed
	if setup.NeedsSetup() {
		// Check if auto-setup is enabled (for Docker deployment)
		if setup.AutoSetupEnabled() {
			log.Println("Auto setup mode enabled...")
			if err := setup.AutoSetupFromEnv(); err != nil {
				log.Fatalf("Auto setup failed: %v", err)
			}
			// Continue to main server after auto-setup
		} else {
			log.Println("First run detected, starting setup wizard...")
			runSetupServer(rt)
			return
		}
	}

	// Normal server mode
	runMainServer(runtime, rt)
}

func runSetupServer(rt *graceful.Runtime) {
	r := gin.New()
	r.Use(middleware.Recovery())
	r.Use(middleware.CORS(config.CORSConfig{}))
	r.Use(middleware.SecurityHeaders(config.CSPConfig{Enabled: true, Policy: config.DefaultCSPPolicy}, nil))

	// Register setup routes
	setup.RegisterRoutes(r)

	// Serve embedded frontend if available
	if web.HasEmbeddedFrontend() {
		r.Use(web.ServeEmbeddedFrontend())
	}

	addr := config.GetServerAddress()
	if ln := rt.Listener(); ln != nil {
		addr = ln.Addr().String()
	}
	log.Printf("Setup wizard available at http://%s", addr)
	log.Println("Complete the setup wizard to configure Sub2API")

	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	protocols.SetUnencryptedHTTP2(true)

	server := &http.Server{
		Addr:              addr,
		Handler:           r,
		ReadHeaderTimeout: 30 * time.Second,
		IdleTimeout:       120 * time.Second,
		Protocols:         protocols,
	}

	serveErrCh := startHTTPServer(server, rt.Listener())
	if err := rt.NotifyReady(); err != nil {
		log.Printf("Warning: failed to notify supervisor of setup server readiness: %v", err)
	}

	select {
	case err := <-serveErrCh:
		if err != nil {
			log.Fatalf("Failed to start setup server: %v", err)
		}
	case sig := <-waitShutdownChan(rt):
		if sig.Mode == graceful.ModeBlueGreenDrain {
			rt.PrepareBlueGreenDrain(server, sig)
		}
		shutdownServer(server, config.ServerConfig{
			ShutdownTimeoutSeconds:       5,
			GracefulReloadTimeoutSeconds: 30,
		}, sig, nil)
	}
}

func runMainServer(runtime *processrole.Runtime, rt *graceful.Runtime) {
	// The owner descriptor is deliberately released only by process exit, after
	// every native goroutine and Cleanup step is gone. Never unlock on TERM.
	cfg, err := config.LoadForBootstrap()
	if err != nil {
		fatalStartupError("load config", err)
	}
	if err := logger.Init(logger.OptionsFromConfig(cfg.Log)); err != nil {
		fatalStartupError("initialize logger", err)
	}
	if cfg.RunMode == config.RunModeSimple {
		log.Println("⚠️  WARNING: Running in SIMPLE mode - billing and quota checks are DISABLED")
	}

	buildInfo := handler.BuildInfo{
		Version:   Version,
		BuildType: BuildType,
	}

	app, err := initializeApplication(buildInfo)
	if err != nil {
		fatalStartupError("initialize application", err)
	}
	// Both are idempotent: the shutdown sequence below calls them in order,
	// and these defers only matter when that sequence does not complete.
	defer app.Cleanup.Run()
	stopSettingsRefresh := sync.OnceFunc(app.Settings.StartSourcesSettingsRefresh())
	defer stopSettingsRefresh()
	app.Server.Handler = runtime.Wrap(app.Server.Handler)
	if app.PluginManager != nil {
		if err := app.PluginManager.Start(context.Background()); err != nil {
			log.Printf("Plugin manager started in degraded state: %v", err)
		}
	}
	if app.PromptAudit != nil {
		if err := app.PromptAudit.Start(context.Background()); err != nil {
			// Startup continues so unrelated APIs stay up. Fail-closed (unavailable)
			// applies only when a persisted blocking policy was observed; without
			// blocking intent, Prompt Audit stays ModeOff so the gateway remains
			// usable and administrators can still disable the feature (#4560).
			log.Printf("Prompt Audit started in degraded state: %v", err)
		}
	}

	// 启动服务器
	go func() {
		if err := app.Server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			fatalStartupError("start server", err)
		}
	}()

	log.Printf("Server started on %s", app.Server.Addr)
	runtime.Ready()

	// A role is retired only after routing has moved. Never bound the lifetime
	// of already paid streams, hijacked connections or accepted image jobs.
	rt.WaitShutdown()
	drain.Begin()
	log.Println("Shutting down server...")
	newSourcesShutdown(runtime, app, stopSettingsRefresh).run()
}

func fatalStartupError(stage string, err error) {
	// Runtime logging settings can suppress the standard log bridge. Startup
	// failures must reach stderr before Exit, which also skips deferred Sync.
	fmt.Fprintf(os.Stderr, "Failed to %s: %v\n", stage, err)
	os.Exit(1)
}

func startHTTPServer(server *http.Server, inherited net.Listener) <-chan error {
	errCh := make(chan error, 1)
	go func() {
		var err error
		if inherited != nil {
			err = server.Serve(inherited)
		} else {
			err = server.ListenAndServe()
		}
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
			return
		}
		close(errCh)
	}()
	return errCh
}

func waitShutdownChan(rt *graceful.Runtime) <-chan graceful.ShutdownSignal {
	ch := make(chan graceful.ShutdownSignal, 1)
	go func() {
		ch <- rt.WaitShutdown()
	}()
	return ch
}

// shutdownServer gracefully drains in-flight HTTP and gateway WebSocket sessions.
//
//   - ModeBlueGreenDrain (new green worker is already READY on the shared socket):
//     stops background queue/cron consumers immediately, closes this worker's
//     listener FD so all new connections route to the green worker, and waits up to
//     GracefulReloadTimeoutSeconds (default 600s) for active HTTP/SSE/WebSocket
//     sessions to complete. If a full service stop (PreemptCh) arrives mid-drain,
//     tightens the remaining deadline to ShutdownTimeoutSeconds.
//   - ModeServiceStop (SIGTERM/SIGINT):
//     optionally serves for ShutdownDrainSeconds with /health=503 (for external
//     load balancers), closes the listener, and waits up to ShutdownTimeoutSeconds.
func shutdownServer(server *http.Server, cfg config.ServerConfig, sig graceful.ShutdownSignal, onDrainStart func()) {
	drain.Begin()
	// Stop background schedulers/consumers asynchronously so slow in-flight
	// background jobs never block server.Shutdown (HTTP/2 GOAWAY, listener close)
	// or eat into the shutdown deadline; app.Cleanup joins the same sync.Once
	// before closing Redis/DB.
	if onDrainStart != nil {
		go onDrainStart()
	}

	stopTimeout := time.Duration(cfg.ShutdownTimeoutSeconds) * time.Second
	if stopTimeout <= 0 {
		stopTimeout = 5 * time.Second
	}

	if sig.Mode == graceful.ModeServiceStop {
		drainDelay := time.Duration(cfg.ShutdownDrainSeconds) * time.Second
		if drainDelay > 0 {
			log.Printf("Draining: /health reports 503, serving for %s before closing listener", drainDelay)
			timer := time.NewTimer(drainDelay)
			select {
			case <-timer.C:
			case <-sig.ForceAbortCh:
				timer.Stop()
			}
		}

		ctx, cancel := context.WithTimeout(context.Background(), stopTimeout)
		defer cancel()
		if err := server.Shutdown(ctx); err != nil {
			log.Printf("Server forced to shutdown: %v", err)
		}
		// Wait for tracked gateway WebSockets when graceful drain or extended timeout is configured.
		if drainDelay > 0 || cfg.ShutdownTimeoutSeconds > 5 {
			if open := drain.WaitWebSocketSessions(ctx); open > 0 {
				log.Printf("Shutdown timeout reached with %d WebSocket sessions still open", open)
			}
		}
		return
	}

	// ModeBlueGreenDrain: replacement worker is already accepting connections.
	reloadTimeout := time.Duration(cfg.GracefulReloadTimeoutSeconds) * time.Second
	if reloadTimeout <= 0 {
		reloadTimeout = 600 * time.Second
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Tighten deadline if a full service stop or force abort arrives during a long drain.
	doneWatch := make(chan struct{})
	defer close(doneWatch)
	go func() {
		reloadTimer := time.NewTimer(reloadTimeout)
		defer reloadTimer.Stop()
		select {
		case <-doneWatch:
			return
		case <-reloadTimer.C:
			cancel()
		case <-sig.ForceAbortCh:
			cancel()
		case <-sig.PreemptCh:
			preemptTimer := time.NewTimer(stopTimeout)
			defer preemptTimer.Stop()
			select {
			case <-doneWatch:
			case <-preemptTimer.C:
				cancel()
			case <-sig.ForceAbortCh:
				cancel()
			}
		}
	}()

	if err := server.Shutdown(ctx); err != nil {
		log.Printf("Retiring worker forced to close HTTP connections: %v", err)
	}
	if open := drain.WaitWebSocketSessions(ctx); open > 0 {
		log.Printf("Retiring worker drain timeout reached with %d WebSocket sessions still open", open)
	}
}
