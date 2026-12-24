// Command server runs the tty-cards ssh game server and its read-only stats API.
package main

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/Pieczasz/tty-cards/internal/catalog"
	"github.com/Pieczasz/tty-cards/internal/config"
	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/httpapi"
	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/observability"
	"github.com/Pieczasz/tty-cards/internal/observability/otelsetup"
	"github.com/Pieczasz/tty-cards/internal/repository"
	"github.com/Pieczasz/tty-cards/internal/ssh"

	charmssh "charm.land/ssh"
	"github.com/pires/go-proxyproto"
	"go.opentelemetry.io/otel"
	"golang.org/x/net/netutil"
	"gorm.io/gorm"
)

const (
	sshDrainTimeout     = 30 * time.Second
	sessionDrainTimeout = 5 * time.Second
	sessionQuitTimeout  = 2 * time.Second

	apiDrainTimeout      = 5 * time.Second
	finalizeDrainTimeout = 15 * time.Second
	otelDrainTimeout     = 6 * time.Second
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "-healthcheck" {
		os.Exit(healthcheck())
	}
	if run() != nil {
		os.Exit(1)
	}
}

func healthcheck() int {
	port := cmp.Or(os.Getenv("API_PORT"), strconv.Itoa(config.DefaultAPIPort))
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	target := "http://127.0.0.1:" + port + "/healthz"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, http.NoBody)
	if err != nil {
		fmt.Fprintln(os.Stderr, "healthcheck:", err)
		return 1
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		fmt.Fprintln(os.Stderr, "healthcheck:", err)
		return 1
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintln(os.Stderr, "healthcheck: status", resp.StatusCode)
		return 1
	}
	return 0
}

func run() error {
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer signal.Stop(signals)

	ctx := context.Background()

	cfg, err := config.Load()
	if err != nil {
		return logExit(ctx, fmt.Errorf("load config: %w", err))
	}
	installLogging(cfg.LogLevel)
	cfg.LogEnvironment(ctx)

	stopOTel, err := setupOTel(ctx, cfg)
	if err != nil {
		return logExit(ctx, err)
	}
	defer stopOTel()

	return logExit(ctx, runServers(ctx, cfg, signals))
}

func logExit(ctx context.Context, err error) error {
	if err != nil {
		slog.ErrorContext(ctx, "server exited with error", "error", err)
	}
	return err
}

func runServers(ctx context.Context, cfg *config.Config, signals <-chan os.Signal) error {
	database, sqlDB, err := openDatabase(cfg)
	if err != nil {
		return err
	}
	defer closeDatabase(ctx, sqlDB)

	userRepo := repository.NewUserRepository(database)
	games := catalog.Games
	registry := game.NewRegistry(catalog.Modules(games)...)
	lobbyManager := lobby.NewManager(ctx, repository.NewMatchRepository(database, userRepo), registry)
	defer waitForFinalizers(ctx, lobbyManager.WaitForFinalizers)

	tracker := ssh.NewSessionTracker(cfg.MaxConnections)
	server, err := newSSHServer(cfg, userRepo, lobbyManager, games, tracker)
	if err != nil {
		return err
	}
	observability.RegisterSessionGauge(tracker.Count)

	stopAPI, apiErr, err := startStatsAPI(ctx, cfg, tracker, lobbyManager, userRepo, sqlDB.PingContext)
	if err != nil {
		return err
	}
	defer stopAPI()

	return serve(ctx, serveDeps{
		config:       cfg,
		sshServer:    server,
		apiErr:       apiErr,
		signals:      signals,
		stopNewGames: lobbyManager.StopNewGames,
		onShutdown:   lobbyManager.BeginShutdown,
	})
}

func openDatabase(cfg *config.Config) (*gorm.DB, *sql.DB, error) {
	database, err := repository.Connect(cfg.DSN(), repository.Pool{
		MaxOpenConns: cfg.DBMaxOpenConns,
		Verbose:      cfg.IsDevelopment(),
	})
	if err != nil {
		return nil, nil, fmt.Errorf("setup database: %w", err)
	}
	sqlDB, err := database.DB()
	if err != nil {
		return nil, nil, fmt.Errorf("get sql.DB: %w", err)
	}
	observability.RegisterDBStats(sqlDB)
	return database, sqlDB, nil
}

func closeDatabase(ctx context.Context, sqlDB *sql.DB) {
	if err := sqlDB.Close(); err != nil {
		slog.ErrorContext(ctx, "failed to close database", "error", err)
	}
}

func setupOTel(ctx context.Context, cfg *config.Config) (func(), error) {
	shutdown, err := otelsetup.Setup(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("setup otel: %w", err)
	}
	return func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), otelDrainTimeout)
		defer cancel()
		if err := shutdown(shutdownCtx); err != nil {
			otel.Handle(fmt.Errorf("shut down: %w", err))
		}
	}, nil
}

func waitForFinalizers(ctx context.Context, finalizersDone func(timeout time.Duration) bool) {
	if finalizersDone(finalizeDrainTimeout) {
		return
	}
	slog.WarnContext(ctx, "match finalizers exceeded their deadline; giving them one more window",
		"timeout", finalizeDrainTimeout)
	if !finalizersDone(finalizeDrainTimeout) {
		slog.ErrorContext(ctx, "abandoning match finalizers; a finished match may be missing from history",
			"timeout", finalizeDrainTimeout)
	}
}

func newSSHServer(
	cfg *config.Config,
	userRepo db.UserRepository,
	lobbyManager *lobby.Manager,
	games []catalog.Entry,
	tracker *ssh.SessionTracker,
) (*ssh.Server, error) {
	server, err := ssh.NewServer(ssh.Deps{
		Config:       cfg,
		Auth:         userRepo,
		Profiles:     userRepo,
		Leaderboard:  userRepo,
		LobbyManager: lobbyManager,
		Games:        games,
		Tracker:      tracker,
	})
	if err != nil {
		return nil, fmt.Errorf("setup ssh server: %w", err)
	}
	return server, nil
}

func startStatsAPI(
	ctx context.Context,
	cfg *config.Config,
	sessions httpapi.SessionCounter,
	lobbies httpapi.LobbyCounter,
	users db.Leaderboard,
	health func(ctx context.Context) error,
) (func(), <-chan error, error) {
	addr := net.JoinHostPort(cfg.ServerHost, strconv.Itoa(cfg.APIPort))
	srv, err := httpapi.NewServer(httpapi.Deps{
		Sessions:             sessions,
		Lobbies:              lobbies,
		Users:                users,
		AllowOrigin:          cfg.APIAllowOrigin,
		RequestsPerMinute:    cfg.APIRequestsPerMinute,
		TrustedProxy:         cfg.APITrustProxy,
		TrustedProxyNetworks: cfg.ProxyTrustedCIDRs,
		Health:               health,
	})
	if err != nil {
		return nil, nil, fmt.Errorf("setup stats api: %w", err)
	}

	lc := net.ListenConfig{}
	listener, err := lc.Listen(ctx, "tcp", addr)
	if err != nil {
		return nil, nil, fmt.Errorf("stats api listen: %w", err)
	}
	slog.InfoContext(ctx, "starting stats api", "address", addr)
	return func() { stopStatsAPI(srv) }, serveStatsAPI(srv, listener), nil
}

func serveStatsAPI(srv *http.Server, listener net.Listener) <-chan error {
	serveErr := make(chan error, 1)
	go func() {
		if err := srv.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- fmt.Errorf("stats api stopped: %w", err)
		}
	}()
	return serveErr
}

func stopStatsAPI(srv *http.Server) {
	shutdownCtx, cancel := context.WithTimeout(context.Background(), apiDrainTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		slog.WarnContext(shutdownCtx, "stats api shutdown was not clean", "error", err)
	}
}

type sshServer interface {
	Serve(net.Listener) error
	Shutdown(context.Context) error
	Close() error
	EndSessions(context.Context) error
	WaitSessions(context.Context) error
}

type serveDeps struct {
	config       *config.Config
	sshServer    sshServer
	apiErr       <-chan error
	signals      <-chan os.Signal
	stopNewGames func()
	onShutdown   func()
}

func serve(ctx context.Context, d serveDeps) error {
	cfg, server := d.config, d.sshServer
	addr := net.JoinHostPort(cfg.ServerHost, strconv.Itoa(cfg.ServerPort))
	lc := net.ListenConfig{}
	listener, err := lc.Listen(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("create tcp listener: %w", err)
	}
	acceptListener, err := proxyListener(netutil.LimitListener(listener, 2*cfg.MaxConnections), cfg)
	if err != nil {
		_ = listener.Close()
		return err
	}
	defer func() { _ = acceptListener.Close() }()

	slog.InfoContext(ctx, "starting ssh server",
		"address", addr,
		"max_connections", cfg.MaxConnections,
		"version", cfg.ServiceVersion,
	)
	serveErr := make(chan error, 1)
	go func() {
		err := server.Serve(acceptListener)
		if errors.Is(err, charmssh.ErrServerClosed) {
			err = nil
		}
		serveErr <- err
	}()

	defer drainServer(d.stopNewGames, d.onShutdown, server)
	select {
	case err := <-serveErr:
		if err != nil {
			return fmt.Errorf("ssh accept loop failed: %w", err)
		}
		return errors.New("ssh server stopped accepting connections unexpectedly")
	case err := <-d.apiErr:
		return err
	case <-d.signals:
		return nil
	}
}

func proxyListener(inner net.Listener, cfg *config.Config) (net.Listener, error) {
	if !cfg.ProxyProtocol {
		return inner, nil
	}
	listener := &proxyproto.Listener{Listener: inner, ReadHeaderTimeout: 10 * time.Second}
	if len(cfg.ProxyTrustedCIDRs) > 0 {
		ranges := make([]string, len(cfg.ProxyTrustedCIDRs))
		for i, prefix := range cfg.ProxyTrustedCIDRs {
			ranges[i] = prefix.String()
		}
		policy, err := proxyproto.TrustProxyHeaderFromRanges(ranges)
		if err != nil {
			return nil, fmt.Errorf("proxy trusted cidrs: %w", err)
		}
		listener.ConnPolicy = policy
	}
	return listener, nil
}

func drainServer(stopNewGames, onShutdown func(), server sshServer) {
	if stopNewGames != nil {
		stopNewGames()
	}
	waitForSessionsToEnd(server)
	if onShutdown != nil {
		onShutdown()
	}
	endRemainingSessions(server)
}

func waitForSessionsToEnd(server sshServer) {
	ctx, cancel := context.WithTimeout(context.Background(), sshDrainTimeout)
	defer cancel()
	if err := server.Shutdown(ctx); err != nil {
		slog.WarnContext(ctx, "sessions outlasted the drain window; closing them",
			"error", err, "timeout", sshDrainTimeout)
	}
}

// EndSessions runs before Close: the restart notice and the terminal restore need the connection.
func endRemainingSessions(server sshServer) {
	waitCtx, cancelWait := context.WithTimeout(context.Background(), sessionDrainTimeout)
	defer cancelWait()
	quitCtx, cancelQuit := context.WithTimeout(waitCtx, sessionQuitTimeout)
	defer cancelQuit()
	if err := server.EndSessions(quitCtx); err != nil {
		slog.WarnContext(quitCtx, "sessions did not quit in time; closing them",
			"error", err, "timeout", sessionQuitTimeout)
	}
	if err := server.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
		slog.WarnContext(waitCtx, "failed to close ssh server", "error", err)
	}
	if err := server.WaitSessions(waitCtx); err != nil {
		slog.WarnContext(waitCtx, "session teardowns outlasted their window; the finalizer drain may wait on their tables",
			"error", err, "timeout", sessionDrainTimeout)
	}
}
