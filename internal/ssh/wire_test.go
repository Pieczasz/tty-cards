package ssh

import (
	"bytes"
	"io"
	"log/slog"
	"net"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
	"testing/synctest"
	"time"

	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/testutil"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	gossh "golang.org/x/crypto/ssh"
)

type floodingConn struct {
	net.Conn
	left   int
	closed chan struct{}
}

func (c *floodingConn) Read(p []byte) (int, error) {
	if c.left == 0 {
		return 0, io.EOF
	}
	n := min(len(p), c.left)
	c.left -= n
	return n, nil
}

func (*floodingConn) RemoteAddr() net.Addr { return stubAddr{"192.0.2.1:2222"} }

func (c *floodingConn) Close() error {
	close(c.closed)
	return nil
}

func TestCloseSessionless_SlowsAConnectionThatFloods(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		sent int
		want time.Duration
	}{
		"a burst passes at once":         {sent: wireBurstBytes, want: 0},
		"a flood drops to the byte rate": {sent: wireBurstBytes + 10*wireBytesPerSecond, want: 10 * time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				raw := &floodingConn{left: tt.sent, closed: make(chan struct{})}
				conn := closeSessionless(time.Hour)(newStubSSHContext(raw.RemoteAddr()), raw)
				started := time.Now()

				got, err := io.Copy(io.Discard, struct{ io.Reader }{conn})

				require.NoError(t, err)
				assert.Equal(t, int64(tt.sent), got, "a slowed connection lost bytes")
				assert.InDelta(t, tt.want, time.Since(started), float64(time.Millisecond))
			})
		})
	}
}

func TestThrottledConn_ClosesAConnectionWhosePeerStopsReading(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		server, peer := net.Pipe()
		conn := throttleReads(server)
		began := time.Now()

		_, err := conn.Write([]byte("a reply nobody reads"))

		require.ErrorIs(t, err, io.ErrClosedPipe)
		assert.Equal(t, writeStall, time.Since(began))
		_, err = peer.Read(make([]byte, 1))
		assert.ErrorIs(t, err, io.EOF)
	})
}

func TestThrottledConn_NoReadSleepsLongPastAClose(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		conn := throttleReads(&floodingConn{left: 1 << 30})
		_, err := io.CopyN(io.Discard, conn, wireBurstBytes)
		require.NoError(t, err)
		started := time.Now()

		_, err = conn.Read(make([]byte, 1<<20))

		require.NoError(t, err)
		assert.LessOrEqual(t, time.Since(started), 200*time.Millisecond)
	})
}

func TestNewServer_OffersOnlyCheapKeyExchanges(t *testing.T) {
	t.Parallel()
	addr, _ := startInProcessServer(t, &db.User{ID: testutil.UID(110), Username: "exchanger"})

	for exchange, served := range map[string]bool{
		gossh.KeyExchangeMLKEM768X25519:   true,
		gossh.KeyExchangeCurve25519:       true,
		gossh.KeyExchangeECDHP256:         true,
		gossh.KeyExchangeECDHP384:         false,
		gossh.KeyExchangeECDHP521:         false,
		gossh.KeyExchangeDH14SHA256:       false,
		gossh.InsecureKeyExchangeDH14SHA1: false,
		gossh.InsecureKeyExchangeDH1SHA1:  false,
	} {
		t.Run(exchange, func(t *testing.T) {
			t.Parallel()
			signer, err := gossh.NewSignerFromKey(testPrivateKey(t))
			require.NoError(t, err)
			client, err := gossh.Dial("tcp", addr, &gossh.ClientConfig{
				KeyExchanges: []string{exchange}, User: "exchanger",
				Auth: []gossh.AuthMethod{gossh.PublicKeys(signer)}, HostKeyCallback: gossh.InsecureIgnoreHostKey(),
			})
			if !served {
				require.ErrorContains(t, err, "no common algorithm for key exchange")
				return
			}
			require.NoError(t, err)
			require.NoError(t, client.Close())
		})
	}
}

type fakeChannel struct {
	gossh.Channel
	data, extended *io.PipeReader
	noWindow       <-chan struct{}
}

func (c *fakeChannel) Write(p []byte) (int, error) {
	if c.noWindow != nil {
		<-c.noWindow
		return 0, io.EOF
	}
	return len(p), nil
}

func (c *fakeChannel) Read(p []byte) (int, error) { return c.data.Read(p) }
func (c *fakeChannel) Stderr() io.ReadWriter {
	return struct {
		io.Reader
		io.Writer
	}{c.extended, writerFunc(c.Write)}
}
func (*fakeChannel) Close() error { return nil }

type writerFunc func(p []byte) (int, error)

func (w writerFunc) Write(p []byte) (int, error) { return w(p) }

type fakeNewChannel struct {
	gossh.NewChannel
	channel  *fakeChannel
	requests chan *gossh.Request
}

func (c *fakeNewChannel) Accept() (gossh.Channel, <-chan *gossh.Request, error) {
	return c.channel, c.requests, nil
}

type fakePeer struct {
	data, extended *io.PipeWriter
	requests       chan *gossh.Request
}

func (p *fakePeer) hangUp() {
	close(p.requests)
	_ = p.data.Close()
	_ = p.extended.Close()
}

func acceptFake(t *testing.T, conn net.Conn) (gossh.Channel, *fakePeer) {
	t.Helper()
	return acceptChannel(t, conn, &fakeChannel{})
}

func acceptChannel(t *testing.T, conn net.Conn, channel *fakeChannel) (gossh.Channel, *fakePeer) {
	t.Helper()
	ctx := newStubSSHContext(conn.RemoteAddr())
	closeSessionless(time.Minute)(ctx, conn)
	cs, _ := ctx.Value(ctxKeyConnSessions).(*connSessions)
	peer := &fakePeer{requests: make(chan *gossh.Request)}
	channel.data, peer.data = io.Pipe()
	channel.extended, peer.extended = io.Pipe()

	ch, admitted, err := sessionChannel{
		NewChannel: &fakeNewChannel{channel: channel, requests: peer.requests}, ctx: ctx, conn: cs, peer: conn,
	}.Accept()
	require.NoError(t, err)
	go gossh.DiscardRequests(admitted)
	return ch, peer
}

func TestSessionChannel_KeepsLittleOfWhatTheSessionDoesNotRead(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		ch, peer := acceptFake(t, &floodingConn{closed: make(chan struct{})})
		var data, extended int
		go func() { extended, _ = peer.extended.Write(make([]byte, 1<<20)) }()
		go func() { data, _ = peer.data.Write(make([]byte, 1<<20)) }()

		synctest.Wait()
		assert.Equal(t, 1<<20, extended, "extended data, which no session reads, was left queued")
		assert.Equal(t, 1<<20, data, "input the session is not reading was left queued")

		peer.hangUp()
		kept, err := io.ReadAll(ch)
		require.NoError(t, err)
		assert.Len(t, kept, maxHeldInput)
	})
}

func TestSessionChannel_DeliversInputWholeAndInOrder(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		ch, peer := acceptFake(t, &floodingConn{closed: make(chan struct{})})
		sent := make([]byte, 5*maxHeldInput)
		for i := range sent {
			sent[i] = byte(i / 7)
		}
		go func() {
			for part := range slices.Chunk(sent, 1000) {
				_, _ = peer.data.Write(part)
				time.Sleep(time.Millisecond)
			}
			peer.hangUp()
		}()

		got, err := io.ReadAll(iotest.OneByteReader(ch))

		require.NoError(t, err)
		assert.Equal(t, sent, got)
	})
}

func TestSessionChannel_CloseEndsAWaitingReadAndDropsWhatWasHeld(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		ch, peer := acceptFake(t, &floodingConn{closed: make(chan struct{})})
		defer peer.hangUp()
		ended := make(chan error, 1)
		go func() {
			_, err := ch.Read(make([]byte, 1))
			ended <- err
		}()
		synctest.Wait()

		require.NoError(t, ch.Close())

		require.ErrorIs(t, <-ended, io.EOF)
		n, err := peer.data.Write(make([]byte, 1<<20))
		require.NoError(t, err)
		assert.Equal(t, 1<<20, n, "input to a channel the server closed was left queued")
		n, err = ch.Read(make([]byte, 1))
		require.ErrorIs(t, err, io.EOF)
		assert.Zero(t, n)
	})
}

func TestSessionChannel_HangsUpOnAClientThatStopsTakingOutput(t *testing.T) {
	t.Parallel()
	for name, output := range map[string]func(gossh.Channel) io.Writer{
		"frames":  func(ch gossh.Channel) io.Writer { return ch },
		"notices": func(ch gossh.Channel) io.Writer { return ch.Stderr() },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				conn := &floodingConn{closed: make(chan struct{})}
				ch, peer := acceptChannel(t, conn, &fakeChannel{noWindow: conn.closed})
				defer peer.hangUp()
				began := time.Now()

				_, err := output(ch).Write([]byte("never taken"))

				require.ErrorIs(t, err, io.EOF)
				assert.Equal(t, writeStall, time.Since(began))
			})
		})
	}
}

func TestSessionChannel_KeepsAClientThatTakesItsOutput(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		conn := &floodingConn{closed: make(chan struct{})}
		ch, peer := acceptFake(t, conn)
		defer peer.hangUp()
		peer.requests <- &gossh.Request{Type: "shell"}
		_, err := ch.Write([]byte("taken"))
		require.NoError(t, err)

		time.Sleep(time.Hour)

		select {
		case <-conn.closed:
			t.Fatal("a client that reads was hung up on")
		default:
		}
	})
}

type afterEOF struct {
	io.Reader
	ended bool
}

func (r *afterEOF) Read(p []byte) (int, error) {
	if !r.ended {
		r.ended = true
		return 0, io.EOF
	}
	return r.Reader.Read(p)
}

func TestDiscard_KeepsReadingWhatFollowsAnEOF(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		late, client := io.Pipe()
		closed, returned := make(chan struct{}), make(chan struct{})
		go func() {
			defer close(returned)
			discard(&afterEOF{Reader: late}, closed)
		}()

		n, err := client.Write(make([]byte, 1<<20))

		require.NoError(t, err)
		assert.Equal(t, 1<<20, n)
		close(closed)
		require.NoError(t, client.Close())
		<-returned
	})
}

func TestSessionChannel_DrainsInputTheClientSendsAfterItsEOF(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		late, client := io.Pipe()
		ch := newDrainedChannel(&lateChannel{afterEOF{Reader: late}}, nil, nil)
		go ch.takeInput()
		_, err := ch.Read(make([]byte, 1))
		require.ErrorIs(t, err, io.EOF)

		n, err := client.Write(make([]byte, 1<<20))

		require.NoError(t, err)
		assert.Equal(t, 1<<20, n)
		close(ch.closed)
		require.NoError(t, client.Close())
	})
}

type lateChannel struct{ afterEOF }

func (*lateChannel) Write(p []byte) (int, error)                    { return len(p), nil }
func (*lateChannel) Close() error                                   { return nil }
func (*lateChannel) CloseWrite() error                              { return nil }
func (*lateChannel) SendRequest(string, bool, []byte) (bool, error) { return false, nil }
func (*lateChannel) Stderr() io.ReadWriter                          { return nil }

type deafPeer struct {
	gossh.Conn
	gossh.NewChannel
	closed chan struct{}
}

func (*deafPeer) RemoteAddr() net.Addr { return stubAddr{"192.0.2.1:2222"} }
func (p *deafPeer) Close() error {
	close(p.closed)
	return nil
}

func (p *deafPeer) Reject(gossh.RejectionReason, string) error {
	<-p.closed
	return net.ErrClosed
}

func TestLimitSessionChannels_ClosesAConnectionThatHasStoppedReading(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(*testing.T) {
		peer := &deafPeer{closed: make(chan struct{})}
		cs := &connSessions{}
		cs.opened.Store(maxChannelsPerConnection)
		ctx := newStubSSHContext(peer.RemoteAddr())
		ctx.SetValue(ctxKeyConnSessions, cs)

		limitSessionChannels(nil)(nil, &gossh.ServerConn{Conn: peer}, peer, ctx)

		<-peer.closed
	})
}

func TestSessionChannel_AnUnconfirmedCloseDoesNotHoldTheConnection(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		conn := &floodingConn{closed: make(chan struct{})}
		ch, peer := acceptFake(t, conn)
		defer peer.hangUp()
		peer.requests <- &gossh.Request{Type: "shell"}
		synctest.Wait()

		time.Sleep(time.Hour)
		select {
		case <-conn.closed:
			t.Fatal("a connection with a session running was closed")
		default:
		}
		require.NoError(t, ch.Close())
		ended := time.Now()
		<-conn.closed

		assert.Equal(t, time.Minute, time.Since(ended))
	})
}

func TestRequestGate_AChannelClosedWhileItStartsStillArmsTheNoSessionTimer(t *testing.T) {
	t.Parallel()
	const tries = 50_000
	unarmed := 0
	for range tries {
		cs := &connSessions{timeout: time.Hour, idle: time.NewTimer(time.Hour)}
		cs.idle.Stop()
		gate := &requestGate{conn: cs, shellDeadline: time.NewTimer(time.Hour)}
		closed := make(chan struct{})
		go func() {
			defer close(closed)
			gate.end()
		}()
		gate.start()
		<-closed
		gate.close()
		if !cs.idle.Stop() {
			unarmed++
		}
	}
	assert.Zero(t, unarmed, "a connection with no session left is never closed")
}

func TestNewServer_RefusesSignals(t *testing.T) {
	t.Parallel()
	addr, _ := startInProcessServer(t, &db.User{ID: testutil.UID(111), Username: "signaller"})
	s := newSession(t, dialInProcess(t, addr, "signaller"))

	for _, stage := range []string{"before the shell", "with the shell running"} {
		accepted, err := s.SendRequest("signal", true, gossh.Marshal(struct{ Name string }{"INT"}))
		require.NoError(t, err)
		assert.False(t, accepted, stage)
		if stage == "before the shell" {
			require.NoError(t, s.RequestPty("xterm", 40, 80, gossh.TerminalModes{}))
			require.NoError(t, s.Shell())
		}
	}
}

func TestPacedReader_GathersADripIntoFewReads(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		fromClient, client := io.Pipe()
		paced := &pacedReader{r: fromClient}
		started := time.Now()
		go func() {
			for range 100 {
				_, _ = io.Copy(client, bytes.NewReader([]byte("a")))
			}
			_ = client.Close()
		}()

		buf := make([]byte, 16)
		n, err := paced.Read(buf)
		require.NoError(t, err)
		assert.Equal(t, 1, n)
		assert.Zero(t, time.Since(started), "the first key waited")
		_, err = io.Copy(io.Discard, paced)

		require.NoError(t, err)
		assert.Equal(t, 100*inputReadEvery, time.Since(started))
	})
}

func TestNewServer_PacesTheInputOfASession(t *testing.T) {
	t.Parallel()
	reg := newSessionRegistry(cellBudget, extraCellBudget)
	addr, _ := startServerWithRegistry(t, stubUserRepo{user: &db.User{ID: testutil.UID(112), Username: "dripper"}}, reg)
	openShell(t, dialInProcess(t, addr, "dripper"))

	var running *sessionState
	require.Eventually(t, func() bool {
		reg.states.Range(func(_, v any) bool {
			running, _ = v.(*sessionState)
			return false
		})
		return running != nil && running.program.Load() != nil
	}, 5*time.Second, 10*time.Millisecond)

	assert.IsType(t, &pacedReader{}, running.input.r)
}

// goleak finds what a session left behind once the package's tests are over.
func TestNewServer_KeysTypedAtTheHangUpAreLetGo(t *testing.T) {
	t.Parallel()
	addr, _ := startInProcessServer(t, &db.User{ID: testutil.UID(114), Username: "typist"})
	for range 5 {
		client := dialInProcess(t, addr, "typist")
		s := newSession(t, client)
		in, err := s.StdinPipe()
		require.NoError(t, err)
		require.NoError(t, s.RequestPty("xterm", 40, 80, gossh.TerminalModes{}))
		require.NoError(t, s.Shell())
		_, err = in.Write([]byte(strings.Repeat("j", 200)))
		require.NoError(t, err)
		require.NoError(t, client.Close())
	}
}

func loggedFor(logs *logSink, message, clientVersion string) bool {
	for _, r := range logs.snapshot() {
		found := false
		r.Attrs(func(a slog.Attr) bool {
			found = a.Key == "client_version" && a.Value.String() == clientVersion
			return !found
		})
		if found && r.Message == message {
			return true
		}
	}
	return false
}

//nolint:paralleltest // swaps the process-wide logger
func TestNewServer_LogsAPrintableClientVersion(t *testing.T) {
	logs := captureLogs(t)
	addr, _ := startInProcessServer(t, &db.User{ID: testutil.UID(113), Username: "painter"})
	signer, err := gossh.NewSignerFromKey(testPrivateKey(t))
	require.NoError(t, err)
	client, err := gossh.Dial("tcp", addr, &gossh.ClientConfig{
		User: "painter", ClientVersion: "SSH-2.0-A\u009b31m\x7f\u202eB",
		Auth: []gossh.AuthMethod{gossh.PublicKeys(signer)}, HostKeyCallback: gossh.InsecureIgnoreHostKey(),
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Close() })
	openShell(t, client)
	require.Eventually(t, func() bool { return loggedFor(logs, "ssh session connected", "SSH-2.0-A?31m??B") },
		5*time.Second, 10*time.Millisecond)
	require.NoError(t, client.Close())
	require.Eventually(t, func() bool { return loggedFor(logs, "ssh session disconnected", "SSH-2.0-A?31m??B") },
		5*time.Second, 10*time.Millisecond)

	const leftByAnEarlierTest = "SSH-2.0-Go"
	for _, r := range logs.snapshot() {
		r.Attrs(func(a slog.Attr) bool {
			if a.Key == "client_version" && a.Value.String() != leftByAnEarlierTest {
				assert.Equal(t, "SSH-2.0-A?31m??B", a.Value.String())
			}
			assert.False(t, strings.ContainsRune(a.Value.String(), '\u009b'), a.Key)
			return true
		})
	}
}

func TestPacedReader_KeepsASequenceSplitAcrossPacketsWhole(t *testing.T) {
	t.Parallel()
	require.Less(t, inputReadEvery, uv.DefaultEscTimeout/2, "a read may come after the decoder gave up on a split sequence")
	synctest.Test(t, func(t *testing.T) {
		events := make(chan uv.Event, 10)

		err := uv.NewTerminalReader(&pacedReader{r: &chunkedReader{data: []byte("\x1b[1;5A"), size: 1}}, "xterm-256color").
			StreamEvents(t.Context(), events)

		require.NoError(t, err)
		require.Len(t, events, 1, "the decoder gave up on the sequence between two reads")
		assert.Equal(t, uv.KeyPressEvent{Code: uv.KeyUp, Mod: uv.ModCtrl}, <-events)
	})
}
