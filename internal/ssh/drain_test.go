package ssh

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/testutil"

	tea "charm.land/bubbletea/v2"
	"charm.land/ssh"
	bm "charm.land/wish/v2/bubbletea"
	"charm.land/wish/v2/testsession"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	gossh "golang.org/x/crypto/ssh"
)

var terminalRestore = []string{"\x1b[?1049l", "\x1b[?25h", "\x1b[?2004l", "\x1b[<1u"}

func shellRecording(t *testing.T, client *gossh.Client) (*gossh.Session, *lockedBuffer) {
	t.Helper()
	s, err := client.NewSession()
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	out := &lockedBuffer{}
	s.Stdout, s.Stderr = out, out
	require.NoError(t, s.RequestPty("xterm-256color", 24, 80, gossh.TerminalModes{}))
	require.NoError(t, s.Shell())
	require.Eventually(t, func() bool { return strings.Contains(out.String(), "\x1b[?1049h") },
		5*time.Second, 10*time.Millisecond, "the session never entered the alt screen")
	return s, out
}

func assertRestored(t *testing.T, got string) {
	t.Helper()
	for _, seq := range terminalRestore {
		assert.Containsf(t, got, seq, "the client's terminal was not restored: no %q", seq)
	}
}

func TestServer_EndSessionsRestoresTheTerminalAndSaysWhy(t *testing.T) {
	t.Parallel()
	server, addr, tracker := startServer(t,
		stubUserRepo{user: &db.User{ID: testutil.UID(96), Username: "restarted"}},
		newSessionRegistry(cellBudget, extraCellBudget))
	s, out := shellRecording(t, dialInProcess(t, addr, "restarted"))
	require.Eventually(t, func() bool { return tracker.Count() == 1 }, 5*time.Second, 10*time.Millisecond)

	window, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	require.ErrorIs(t, server.Shutdown(window), context.DeadlineExceeded)
	ending, cancelEnding := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancelEnding()
	require.NoError(t, server.EndSessions(ending), "a session that could quit did not")
	_ = server.Close()
	within(t, "the session's end", func() { _ = s.Wait() })

	assertRestored(t, out.String())
	assert.Contains(t, out.String(), restartNotice, "the client was never told why it was closed")
}

func TestServer_EndSessionsDoesNotWaitOnAWedgedSession(t *testing.T) {
	t.Parallel()
	reg := newSessionRegistry(cellBudget, extraCellBudget)
	entered, release := make(chan struct{}, 1), make(chan struct{})
	srv := &ssh.Server{Handler: sessionLifecycle(Deps{}, reg, unlimitedStarts())(
		reg.runProgram(func(s ssh.Session) *tea.Program {
			return tea.NewProgram(blockedModel{entered: entered, release: release},
				append(bm.MakeOptions(s), tea.WithoutSignalHandler())...)
		})(func(ssh.Session) {}))}
	server := &Server{Server: srv, sessions: reg}
	session := testsession.New(t, srv, nil)
	t.Cleanup(func() { close(release) }) // runs before testsession's own cleanup
	require.NoError(t, session.RequestPty("xterm", 24, 80, gossh.TerminalModes{}))
	require.NoError(t, session.Shell())
	<-entered

	ending, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	within(t, "ending a wedged session", func() {
		assert.Error(t, server.EndSessions(ending), "a wedged session was reported as ended")
	})
	_ = server.Close()
	within(t, "closing the wedged session", func() { _ = session.Wait() })
}
