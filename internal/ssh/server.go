// Package ssh is the game's front door: the wish server, key identity, the connection limits and the session lifecycle.
package ssh

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/Pieczasz/tty-cards/internal/catalog"
	"github.com/Pieczasz/tty-cards/internal/config"
	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/observability"
	"github.com/Pieczasz/tty-cards/internal/tui"
	"github.com/Pieczasz/tty-cards/internal/tui/router"

	tea "charm.land/bubbletea/v2"
	"charm.land/ssh"
	"charm.land/wish/v2"
	"charm.land/wish/v2/activeterm"
	"github.com/charmbracelet/keygen"
	gossh "golang.org/x/crypto/ssh"
)

const (
	handshakeTimeout   = 20 * time.Second
	connIdleTimeout    = 30 * time.Minute
	sessionlessTimeout = handshakeTimeout + 10*time.Second
	hostKeyMode        = 0o600
	serverFullNotice   = "The server is full right now - please try again in a few minutes.\n"
	sessionLostNotice  = "Your session could not be started - please reconnect.\n"
)

type Deps struct {
	Config       *config.Config
	Auth         db.Authenticator
	Profiles     db.Profiles
	Leaderboard  db.Leaderboard
	LobbyManager *lobby.Manager
	Games        []catalog.Entry
	Tracker      *SessionTracker
}

type Server struct {
	*ssh.Server
	sessions *sessionRegistry
}

func (s *Server) WaitSessions(ctx context.Context) error {
	if !s.sessions.live.Wait(ctx) {
		return fmt.Errorf("session teardowns still running: %w", context.Cause(ctx))
	}
	return nil
}

func (s *Server) EndSessions(ctx context.Context) error {
	s.sessions.endOnce.Do(func() { close(s.sessions.ending) })
	return s.WaitSessions(ctx)
}

var errNoTracker = errors.New("ssh server needs a session tracker")

func NewServer(deps Deps) (*Server, error) {
	return newServer(deps, newSessionRegistry(cellBudget, extraCellBudget))
}

func newServer(deps Deps, reg *sessionRegistry) (*Server, error) {
	if deps.Tracker == nil {
		return nil, errNoTracker
	}
	hostKey, err := loadHostKey(deps.Config.SSHKeyPath)
	if err != nil {
		return nil, err
	}
	server, err := wish.NewServer(
		wish.WithHostKeyPEM(hostKey),
		wish.WithIdleTimeout(connIdleTimeout),
		wish.WithPublicKeyAuth(newAuthLimit(deps.Config)),
		// wish runs the last middleware first: this list is in reverse execution order.
		wish.WithMiddleware(
			reg.runProgram(sessionProgram(deps, reg, newRegistrationBudget(deps.Config))),
			activeterm.Middleware(),
			sessionLifecycle(deps, reg, newSessionStarts(deps.Config)),
		),
	)
	if err != nil {
		return nil, fmt.Errorf("create wish server: %w", err)
	}
	server.HandshakeTimeout = handshakeTimeout
	server.ServerConfigCallback = cheapKeyExchanges
	server.ConnCallback = closeSessionless(reg.sessionlessTimeout)
	server.ChannelHandlers = map[string]ssh.ChannelHandler{
		"session": limitSessionChannels(ssh.DefaultSessionHandler),
	}
	return &Server{Server: server, sessions: reg}, nil
}

func loadHostKey(path string) ([]byte, error) {
	key, err := keygen.New(path, keygen.WithKeyType(keygen.Ed25519))
	if err != nil {
		return nil, fmt.Errorf("load host key: %w", err)
	}
	if !key.KeyPairExists() {
		if err := key.WriteKeys(); err != nil {
			return nil, fmt.Errorf("write host key: %w", err)
		}
	}
	if err := ensureHostKeyPermissions(path); err != nil {
		return nil, err
	}
	return key.RawPrivateKey(), nil
}

func ensureHostKeyPermissions(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("stat ssh host key: %w", err)
	}
	if readableByOthers(info.Mode()) {
		if err := os.Chmod(path, hostKeyMode); err != nil {
			return fmt.Errorf("chmod ssh host key: %w", err)
		}
	}
	return nil
}

func readableByOthers(mode os.FileMode) bool { return mode.Perm()&0o077 != 0 }

func sessionModel(deps Deps, reg *sessionRegistry, registerBudget registrationBudget) func(ssh.Session) tea.Model {
	return func(s ssh.Session) tea.Model {
		st, ok := reg.load(s)
		if !ok {
			reg.refuseStatelessSession(s)
			return nil
		}
		user, err := signIn(st.traceCtx, deps.Auth, s, registerBudget)
		if err != nil {
			reg.failSessionf(s, signInOutcome(err), err, "%v\n", err)
			return nil
		}
		model, err := st.takeSlot(deps, s, lobby.NewPlayer(user))
		if err != nil {
			reg.failSessionf(s, "rejected_full", err, serverFullNotice)
			return nil
		}
		return reportingModel{Model: paced(model), session: s, reg: reg}
	}
}

func (reg *sessionRegistry) refuseStatelessSession(s ssh.Session) {
	err := errors.New("session state missing before the model was installed")
	slog.ErrorContext(s.Context(), "refusing a session whose state was already torn down",
		"error", err, "remote_addr", addrString(s.RemoteAddr()))
	reg.failSessionf(s, "rejected", err, sessionLostNotice)
}

func (st *sessionState) takeSlot(deps Deps, s ssh.Session, player *game.Player) (*router.Router, error) {
	// Built before the slot is claimed: a panic in tui.New would strand a slot nothing releases.
	model := tui.New(tui.Deps{
		SessionCtx:   st.traceCtx,
		Player:       player,
		Profiles:     deps.Profiles,
		Leaderboard:  deps.Leaderboard,
		LobbyManager: deps.LobbyManager,
		Games:        deps.Games,
	})
	conn, _ := s.Context().Value(ssh.ContextKeyConn).(gossh.Conn)
	// Not derived from the connection's context: its end already quits the program cleanly, and a cancelled run kills it instead.
	st.run, st.endRun = context.WithCancel(context.Background())
	st.displacement = newDisplacement(s, conn, st.endRun)
	gen, err := deps.Tracker.Connect(player.UserID, conn, st.displacement)
	if err != nil {
		model.Close()
		return nil, err
	}
	observability.SSHSession(st.traceCtx, "accepted")
	st.player, st.gen, st.model = player, gen, model
	deps.Tracker.whileLive(player.UserID, gen, func() { tui.ResumeSeat(model) })
	return model, nil
}
