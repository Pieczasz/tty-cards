package ssh

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"log/slog"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Pieczasz/tty-cards/internal/config"
	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/testutil"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	gossh "golang.org/x/crypto/ssh"
)

func startInProcessServer(t *testing.T, user *db.User) (string, *SessionTracker) {
	t.Helper()
	return startServerWith(t, stubUserRepo{user: user})
}

func startServerWith(tb testing.TB, repo db.Authenticator) (string, *SessionTracker) {
	tb.Helper()
	return startServerWithRegistry(tb, repo, newSessionRegistry(cellBudget, extraCellBudget))
}

func startServerWithRegistry(tb testing.TB, repo db.Authenticator, reg *sessionRegistry) (string, *SessionTracker) {
	tb.Helper()
	_, addr, tracker := startServer(tb, repo, reg)
	return addr, tracker
}

func startServer(tb testing.TB, repo db.Authenticator, reg *sessionRegistry) (*Server, string, *SessionTracker) {
	tb.Helper()
	deps := newSessionDeps(tb, repo)
	deps.Config = &config.Config{
		SSHKeyPath:      tb.TempDir() + "/id_ed25519",
		RateLimitCount:  100,
		RateLimitWindow: time.Minute,
	}
	deps.Tracker = NewSessionTracker(0)
	server, addr := serveDeps(tb, deps, reg)
	return server, addr, deps.Tracker
}

func serveDeps(tb testing.TB, deps Deps, reg *sessionRegistry) (*Server, string) {
	tb.Helper()
	server, err := newServer(deps, reg)
	require.NoError(tb, err)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(tb, err)
	served := make(chan struct{})
	go func() {
		defer close(served)
		_ = server.Serve(listener)
	}()
	tb.Cleanup(func() {
		_ = server.Close()
		<-served
		ctx, cancel := context.WithTimeout(context.WithoutCancel(tb.Context()), 5*time.Second)
		defer cancel()
		assert.NoError(tb, server.WaitSessions(ctx), "a session outlived its test")
	})
	return server, listener.Addr().String()
}

func dialInProcess(tb testing.TB, addr, user string) *gossh.Client {
	tb.Helper()
	signer, err := gossh.NewSignerFromKey(testPrivateKey(tb))
	require.NoError(tb, err)
	client, err := gossh.Dial("tcp", addr, &gossh.ClientConfig{
		User:            user,
		Auth:            []gossh.AuthMethod{gossh.PublicKeys(signer)},
		HostKeyCallback: gossh.InsecureIgnoreHostKey(),
	})
	require.NoError(tb, err)
	tb.Cleanup(func() { _ = client.Close() })
	return client
}

func TestNewServer_CapsSessionChannelsBeforeAccept(t *testing.T) {
	t.Parallel()
	addr, _ := startInProcessServer(t, &db.User{ID: testutil.UID(1), Username: "flooder"})
	client := dialInProcess(t, addr, "flooder")

	for range maxSessionsPerConnection {
		s, err := client.NewSession()
		require.NoError(t, err, "the cap refused a channel it should have admitted")
		t.Cleanup(func() { _ = s.Close() })
	}

	_, err := client.NewSession()
	var open *gossh.OpenChannelError
	require.ErrorAs(t, err, &open, "a channel over the cap was accepted")
	assert.Equal(t, gossh.ResourceShortage, open.Reason)
}

func TestNewServer_ClosedChannelFreesItsSlot(t *testing.T) {
	t.Parallel()
	addr, _ := startInProcessServer(t, &db.User{ID: testutil.UID(2), Username: "cycler"})
	client := dialInProcess(t, addr, "cycler")

	for range 3 * maxSessionsPerConnection {
		require.Eventually(t, func() bool {
			s, err := client.NewSession()
			if err != nil {
				return false
			}
			_ = s.Close()
			return true
		}, 2*time.Second, 10*time.Millisecond, "a closed channel kept its slot")
	}
}

func TestNewServer_CapsEnvRequests(t *testing.T) {
	t.Parallel()
	addr, _ := startInProcessServer(t, &db.User{ID: testutil.UID(3), Username: "envy"})
	client := dialInProcess(t, addr, "envy")

	s, err := client.NewSession()
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })

	accepted := 0
	for range 1000 {
		if s.Setenv("K", "v") == nil {
			accepted++
		}
	}
	assert.Equal(t, maxEnvRequests, accepted)

	big, err := client.NewSession()
	require.NoError(t, err)
	t.Cleanup(func() { _ = big.Close() })
	value := string(make([]byte, 1024))
	stored := 0
	for range maxEnvRequests {
		if big.Setenv("K", value) == nil {
			stored += len(value)
		}
	}
	assert.LessOrEqual(t, stored, maxEnvBytes, "the byte budget was not enforced")
	assert.Positive(t, stored, "an ordinary environment must still get through")
}

func testPrivateKey(tb testing.TB) ed25519.PrivateKey {
	tb.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(tb, err)
	return priv
}

func openShell(t *testing.T, client *gossh.Client) {
	t.Helper()
	startShell(t, client)
}

func startShell(t *testing.T, client *gossh.Client) *gossh.Session {
	t.Helper()
	s := newSession(t, client)
	require.NoError(t, s.RequestPty("xterm", 40, 80, gossh.TerminalModes{}))
	require.NoError(t, s.Shell())
	return s
}

func newSession(t *testing.T, client *gossh.Client) *gossh.Session {
	t.Helper()
	var s *gossh.Session
	require.Eventually(t, func() bool {
		opened, err := client.NewSession()
		s = opened
		return err == nil
	}, 5*time.Second, 10*time.Millisecond, "the connection refused a session channel")
	t.Cleanup(func() { _ = s.Close() })
	return s
}

type countingRepo struct {
	db.Authenticator
	user  *db.User
	loads atomic.Int64
}

func (r *countingRepo) LoadUserByFingerprint(context.Context, string) (*db.User, *db.PublicSSHKey, error) {
	r.loads.Add(1)
	return r.user, &db.PublicSSHKey{}, nil
}

func (*countingRepo) UpdateUserActivity(context.Context, uuid.UUID, uint) error { return nil }

func TestNewServer_DisplacementClosesTheOldConnection(t *testing.T) {
	t.Parallel()
	user := &db.User{ID: testutil.UID(4), Username: "twice"}
	addr, tracker := startInProcessServer(t, user)

	first := dialInProcess(t, addr, "twice")
	openShell(t, first)
	gone := make(chan struct{})
	go func() {
		_ = first.Wait()
		close(gone)
	}()
	require.Eventually(t, func() bool { return tracker.Count() == 1 },
		2*time.Second, 10*time.Millisecond, "the first session never reached the tracker")

	openShell(t, dialInProcess(t, addr, "twice"))

	select {
	case <-gone:
	case <-time.After(time.Second):
		t.Fatal("the displaced connection is still open")
	}
}

type unopenableChannel struct{ gossh.NewChannel }

var errUnopenable = errors.New("peer went away")

func (unopenableChannel) Accept() (gossh.Channel, <-chan *gossh.Request, error) {
	return nil, nil, errUnopenable
}

func TestSessionChannel_AcceptFailureIsReturned(t *testing.T) {
	t.Parallel()

	ch, reqs, err := sessionChannel{NewChannel: unopenableChannel{}}.Accept()

	require.ErrorIs(t, err, errUnopenable)
	assert.Nil(t, ch)
	assert.Nil(t, reqs)
}

func ptyReqPayload(w, h uint32) []byte {
	return gossh.Marshal(struct {
		Term                    string
		Columns, Rows, PxW, PxH uint32
		Modes                   string
	}{"xterm", w, h, 0, 0, "\x00"})
}

func windowChangePayload(w, h uint32) []byte {
	return gossh.Marshal(struct{ Columns, Rows, PxW, PxH uint32 }{w, h, 0, 0})
}

func openRawSession(t *testing.T, client *gossh.Client) gossh.Channel {
	t.Helper()
	ch, reqs, err := client.OpenChannel("session", nil)
	require.NoError(t, err)
	go gossh.DiscardRequests(reqs)
	t.Cleanup(func() { _ = ch.Close() })
	ok, err := ch.SendRequest("pty-req", true, ptyReqPayload(80, 40))
	require.NoError(t, err)
	require.True(t, ok)
	return ch
}

func sendWindowChanges(ch gossh.Channel, n int) {
	for i := range n {
		_, _ = ch.SendRequest("window-change", false, windowChangePayload(uint32(81+i), 40))
	}
}

func within(t *testing.T, what string, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn()
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("%s hung: the connection is wedged", what)
	}
}

func openAnotherChannel(client *gossh.Client) {
	ch, reqs, err := client.OpenChannel("session", nil)
	if err == nil {
		go gossh.DiscardRequests(reqs)
		_ = ch.Close()
	}
}

func TestNewServer_WindowChangeBeforeShellDoesNotWedge(t *testing.T) {
	t.Parallel()
	addr, _ := startInProcessServer(t, &db.User{ID: testutil.UID(91), Username: "wedge"})
	client := dialInProcess(t, addr, "wedge")
	ch := openRawSession(t, client)

	sendWindowChanges(ch, 40)

	within(t, "the shell reply", func() { _, _ = ch.SendRequest("shell", true, nil) })
	within(t, "a second channel", func() { openAnotherChannel(client) })
}

type heldRepo struct {
	stubUserRepo
	entered, release chan struct{}
}

func (r heldRepo) LoadUserByFingerprint(ctx context.Context, fp string) (*db.User, *db.PublicSSHKey, error) {
	close(r.entered)
	<-r.release
	return r.stubUserRepo.LoadUserByFingerprint(ctx, fp)
}

func TestNewServer_WindowChangeDuringRefusalDoesNotWedge(t *testing.T) {
	t.Parallel()
	repo := heldRepo{
		err:     errors.New("db down"),
		entered: make(chan struct{}), release: make(chan struct{}),
	}
	addr, _ := startServerWith(t, repo)
	client := dialInProcess(t, addr, "refused")
	ch := openRawSession(t, client)

	ok, err := ch.SendRequest("shell", true, nil)
	require.NoError(t, err)
	require.True(t, ok)
	<-repo.entered
	sendWindowChanges(ch, 40)
	close(repo.release)

	within(t, "a second channel", func() { openAnotherChannel(client) })
}

func TestNewServer_ClosesAConnectionWithNoSessionOpen(t *testing.T) {
	t.Parallel()
	reg := newSessionRegistry(cellBudget, extraCellBudget)
	reg.sessionlessTimeout = 500 * time.Millisecond
	addr, _ := startServerWithRegistry(t, stubUserRepo{user: &db.User{ID: testutil.UID(96), Username: "idler"}}, reg)
	closed := func(client *gossh.Client) <-chan struct{} {
		done := make(chan struct{})
		go func() {
			_ = client.Wait()
			close(done)
		}()
		return done
	}

	t.Run("never opened one", func(t *testing.T) {
		t.Parallel()
		gone := closed(dialInProcess(t, addr, "idler"))
		within(t, "closing the sessionless connection", func() { <-gone })
	})

	t.Run("with one running, then after it closes", func(t *testing.T) {
		t.Parallel()
		client := dialInProcess(t, addr, "idler")
		gone := closed(client)
		s := startShell(t, client)

		select {
		case <-gone:
			t.Fatal("a connection with a session running was closed")
		case <-time.After(2 * reg.sessionlessTimeout):
		}
		require.NoError(t, s.Close())
		within(t, "closing the connection its last session left", func() { <-gone })
	})

	t.Run("a channel that never asks for a shell does not hold it", func(t *testing.T) {
		t.Parallel()
		client := dialInProcess(t, addr, "idler")
		gone := closed(client)
		_, err := client.NewSession()
		require.NoError(t, err)

		within(t, "closing the connection behind a shell-less channel", func() { <-gone })
	})
}

func TestNewServer_ClosesAChannelThatNeverAsksForAShell(t *testing.T) {
	t.Parallel()
	reg := newSessionRegistry(cellBudget, extraCellBudget)
	reg.sessionlessTimeout = 2 * time.Second
	addr, tracker := startServerWithRegistry(t, stubUserRepo{user: &db.User{ID: testutil.UID(97), Username: "idler"}}, reg)
	client := dialInProcess(t, addr, "idler")
	connectionGone := make(chan struct{})
	go func() {
		_ = client.Wait()
		close(connectionGone)
	}()
	startShell(t, client)
	require.Eventually(t, func() bool { return tracker.Count() == 1 }, 5*time.Second, 10*time.Millisecond)

	idle := openRawSession(t, client)
	within(t, "closing the shell-less channel", func() { _, _ = io.Copy(io.Discard, idle) })

	select {
	case <-connectionGone:
		t.Fatal("the running session's connection was closed with the idle channel")
	default:
	}
	assert.Equal(t, 1, tracker.Count(), "the running session lost its slot")
}

func TestNewServer_ClosesAConnectionThatKeepsOpeningSessionChannels(t *testing.T) {
	t.Parallel()
	repo := &countingRepo{user: &db.User{ID: testutil.UID(98), Username: "churner"}}
	addr, _ := startServerWith(t, repo)
	client := dialInProcess(t, addr, "churner")
	gone := make(chan struct{})
	go func() {
		_ = client.Wait()
		close(gone)
	}()

	const churn = 1000
	opened := 0
	for range churn {
		ch, reqs, err := client.OpenChannel("session", nil)
		if err != nil {
			continue
		}
		opened++
		go gossh.DiscardRequests(reqs)
		_, _ = ch.SendRequest("pty-req", true, ptyReqPayload(120, 40))
		_, _ = ch.SendRequest("shell", true, nil)
		_ = ch.Close()
	}

	within(t, "closing the churning connection", func() { <-gone })
	assert.Less(t, opened, churn/20)
	assert.Less(t, repo.loads.Load(), int64(churn/20), "the churn reached the database")
}

func TestNewServer_AFewReconnectsOnOneConnectionAreAllServed(t *testing.T) {
	t.Parallel()
	repo := &countingRepo{user: &db.User{ID: testutil.UID(99), Username: "muxer"}}
	addr, tracker := startServerWith(t, repo)
	client := dialInProcess(t, addr, "muxer")
	gone := make(chan struct{})
	go func() {
		_ = client.Wait()
		close(gone)
	}()

	for reconnect := range int64(6) {
		s := startShell(t, client)
		require.Eventually(t, func() bool { return repo.loads.Load() == reconnect+1 && tracker.Count() == 1 },
			5*time.Second, 10*time.Millisecond, "a reconnect on the multiplexed connection was not served")
		require.NoError(t, s.Close())
	}

	select {
	case <-gone:
		t.Fatal("the multiplexed connection was closed")
	default:
	}
}

func TestNewServer_SessionStartsAreLimitedPerNetworkBeforeTheDatabase(t *testing.T) {
	t.Parallel()
	const perWindow, refused = 3, 4
	repo := &countingRepo{user: &db.User{ID: testutil.UID(100), Username: "starter"}}
	deps := newSessionDeps(t, repo)
	deps.Config = &config.Config{SSHKeyPath: t.TempDir() + "/id_ed25519", RateLimitCount: perWindow, RateLimitWindow: time.Hour}
	deps.Tracker = NewSessionTracker(0)
	_, addr := serveDeps(t, deps, newSessionRegistry(cellBudget, extraCellBudget))
	client := dialInProcess(t, addr, "starter")

	for started := range int64(perWindow) {
		s := startShell(t, client)
		require.Eventually(t, func() bool { return repo.loads.Load() == started+1 }, 5*time.Second, 10*time.Millisecond,
			"a session inside the budget was not started")
		require.NoError(t, s.Close())
	}
	for range refused {
		s := newSession(t, client)
		var stderr lockedBuffer
		s.Stderr = &stderr
		require.NoError(t, s.RequestPty("xterm", 40, 80, gossh.TerminalModes{}))
		require.NoError(t, s.Shell())
		within(t, "refusing the session", func() { _ = s.Wait() })
		assert.Contains(t, stderr.String(), "Too many sessions", "the refused player was not told why")
	}

	assert.Equal(t, int64(perWindow), repo.loads.Load(), "a refused session start reached the database")
}

func TestNewServer_SecondChannelOnTheSameConnectionDisplacesOnlyTheFirst(t *testing.T) {
	t.Parallel()
	addr, tracker := startInProcessServer(t, &db.User{ID: testutil.UID(94), Username: "muxer"})
	client := dialInProcess(t, addr, "muxer")
	connGone := make(chan error, 1)
	go func() { connGone <- client.Wait() }()

	first, err := client.NewSession()
	require.NoError(t, err)
	t.Cleanup(func() { _ = first.Close() })
	require.NoError(t, first.RequestPty("xterm", 40, 80, gossh.TerminalModes{}))
	require.NoError(t, first.Shell())
	require.Eventually(t, func() bool { return tracker.Count() == 1 }, 3*time.Second, 10*time.Millisecond)

	openShell(t, client)

	within(t, "the displaced session's end", func() { _ = first.Wait() })
	select {
	case err := <-connGone:
		t.Fatalf("the shared connection closed with the displaced session: %v", err)
	case <-time.After(time.Second):
	}
	assert.Equal(t, 1, tracker.Count())
}

func TestNewServer_SameConnectionDisplacementEndsTheOldSession(t *testing.T) {
	t.Parallel()
	reg := newSessionRegistry(cellBudget, extraCellBudget)
	addr, tracker := startServerWithRegistry(t, stubUserRepo{user: &db.User{ID: testutil.UID(95), Username: "looper"}}, reg)
	client := dialInProcess(t, addr, "looper")
	live := func() int {
		n := 0
		reg.states.Range(func(_, _ any) bool { n++; return true })
		return n
	}

	for range 2 * maxSessionsPerConnection {
		shellRecording(t, client)
		require.Eventually(t, func() bool { return tracker.Count() == 1 && live() == 1 },
			5*time.Second, 10*time.Millisecond, "a displaced session is still running")
	}
}

func TestNewServer_DisplacementFromAnotherConnectionRestoresTheOldTerminalAndSaysWhy(t *testing.T) {
	t.Parallel()
	addr, tracker := startInProcessServer(t, &db.User{ID: testutil.UID(98), Username: "roamer"})
	first, out := shellRecording(t, dialInProcess(t, addr, "roamer"))
	require.Eventually(t, func() bool { return tracker.Count() == 1 }, 3*time.Second, 10*time.Millisecond)

	openShell(t, dialInProcess(t, addr, "roamer"))

	within(t, "the displaced session's end", func() { _ = first.Wait() })
	assertRestored(t, out.String())
	assert.Contains(t, out.String(), displacedNotice, "the old terminal was never told why it closed")
}

func TestNewServer_SameConnectionDisplacementRestoresTheOldTerminal(t *testing.T) {
	t.Parallel()
	addr, tracker := startInProcessServer(t, &db.User{ID: testutil.UID(97), Username: "restorer"})
	client := dialInProcess(t, addr, "restorer")
	first, out := shellRecording(t, client)
	require.Eventually(t, func() bool { return tracker.Count() == 1 }, 3*time.Second, 10*time.Millisecond)

	openShell(t, client)

	within(t, "the displaced session's end", func() { _ = first.Wait() })
	assertRestored(t, out.String())
	assert.Contains(t, out.String(), displacedNotice)
}

//nolint:paralleltest // captures the process-global log
func TestNewServer_AFloodOfRefusedChannelsIsOneWarning(t *testing.T) {
	logs := captureLogs(t)
	addr, _ := startInProcessServer(t, &db.User{ID: testutil.UID(1), Username: "opener"})
	client := dialInProcess(t, addr, "opener")
	for range maxSessionsPerConnection {
		openRawSession(t, client)
	}

	const refused = 5
	for range refused {
		openAnotherChannel(client)
	}

	assert.Equal(t, map[slog.Level]int{slog.LevelWarn: 1, slog.LevelDebug: refused - 1},
		logs.levels("too many sessions open on this connection"))
}
