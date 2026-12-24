package ssh

import (
	"io"
	"net"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Pieczasz/tty-cards/internal/catalog"
	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/testutil"

	"charm.land/ssh"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	gossh "golang.org/x/crypto/ssh"
)

type answeringPeer struct {
	gossh.Conn
	diesAt time.Time
	closed chan struct{}
}

func (*answeringPeer) RemoteAddr() net.Addr { return stubAddr{"192.0.2.1:2222"} }

func (p *answeringPeer) Close() error {
	close(p.closed)
	return nil
}

func (p *answeringPeer) SendRequest(string, bool, []byte) (bool, []byte, error) {
	if time.Now().Before(p.diesAt) {
		return false, nil, nil
	}
	<-p.closed
	return false, nil, io.EOF
}

type peerSession struct {
	stubSession
	ctx *stubSSHContext
}

func (s *peerSession) Context() ssh.Context { return s.ctx }
func (*peerSession) Pty() (ssh.Pty, <-chan ssh.Window, bool) {
	return ssh.Pty{Term: "xterm"}, nil, true
}
func (*peerSession) EmulatedPty() bool           { return true }
func (*peerSession) Environ() []string           { return nil }
func (*peerSession) Write(p []byte) (int, error) { return len(p), nil }

type watchedPlayer struct {
	peer    *answeringPeer
	manager *lobby.Manager
	host    *db.User
}

func signedInFrom(t *testing.T, diesAt time.Time) watchedPlayer {
	t.Helper()
	w := watchedPlayer{
		peer:    &answeringPeer{diesAt: diesAt, closed: make(chan struct{})},
		manager: lobby.NewManager(t.Context(), nil, catalog.NewRegistry(catalog.Games)),
		host:    &db.User{ID: testutil.UID(9), Username: "host"},
	}
	s := &peerSession{
		addr: w.peer.RemoteAddr(), pubKey: testPublicKey(t), user: w.host.Username,
		ctx: newStubSSHContext(w.peer.RemoteAddr()),
	}
	s.ctx.SetValue(ssh.ContextKeyConn, w.peer)
	reg, st := newSessionRegistry(cellBudget, extraCellBudget), &sessionState{traceCtx: t.Context()}
	reg.store(s, st)
	deps := newSessionDeps(t, stubUserRepo{user: w.host})
	deps.LobbyManager, deps.Tracker = w.manager, NewSessionTracker(0)

	require.NotNil(t, sessionProgram(deps, reg, testBudget(100, 100, 100))(s))
	t.Cleanup(func() {
		st.endRun()
		st.model.Close()
	})
	return w
}

func TestSessionProgram_ClosesASilentConnectionBeforeItCostsTheSeat(t *testing.T) {
	t.Parallel()
	const thirdMissedTurnAtTheEarliest = 65 * time.Second
	synctest.Test(t, func(t *testing.T) {
		died := time.Now().Add(keepAliveEvery + keepAliveReply + time.Second)
		w := signedInFrom(t, died)
		guest := lobby.NewPlayer(&db.User{ID: testutil.UID(10), Username: "guest"})
		table := startedTable(t, w.manager, lobby.NewPlayer(w.host), guest)

		<-w.peer.closed

		assert.Positive(t, time.Since(died), "a client that answers was hung up on")
		assert.Less(t, time.Since(died), thirdMissedTurnAtTheEarliest)
		table.ActiveGame().Close()
	})
}

func TestSessionProgram_ASuspendedClientKeepsItsWaitingTable(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		w := signedInFrom(t, time.Now())
		_, err := w.manager.CreateLobby(lobby.NewPlayer(w.host), lobby.WithCardGame("uno"))
		require.NoError(t, err)

		select {
		case <-w.peer.closed:
			t.Error("a host who switched away to send the code lost the table")
		case <-time.After(25 * time.Minute):
		}
	})
}
