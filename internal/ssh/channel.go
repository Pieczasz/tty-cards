package ssh

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Pieczasz/tty-cards/internal/observability"
	"github.com/Pieczasz/tty-cards/internal/ratelimit"

	"charm.land/ssh"
	gossh "golang.org/x/crypto/ssh"
)

const (
	maxSessionsPerConnection = 2
	maxChannelsPerConnection = 16
	maxEnvRequests           = 32
	maxEnvBytes              = 8 << 10
	discardEvery             = time.Second
	readChunk                = 4 << 10
	writeStall               = 10 * time.Second
)

type connSessions struct {
	open     atomic.Int32
	opened   atomic.Int32
	handlers atomic.Int32
	watch    sync.Once
	idle     *time.Timer
	timeout  time.Duration
}

func (cs *connSessions) handlerStarted() { cs.handlers.Add(1) }

func (cs *connSessions) handlerEnded() {
	if cs.handlers.Add(-1) == 0 {
		cs.idle.Reset(cs.timeout)
	}
}

func closeSessionless(timeout time.Duration) ssh.ConnCallback {
	return func(ctx ssh.Context, conn net.Conn) net.Conn {
		cs := &connSessions{timeout: timeout}
		ctx.SetValue(ctxKeyConnSessions, cs)
		cs.idle = time.AfterFunc(timeout, func() {
			// The last handler's end re-arms the timer even after the connection's own end stopped it.
			if ctx.Err() != nil || cs.handlers.Load() > 0 {
				return
			}
			slog.InfoContext(ctx, "closing ssh connection with no session running",
				"client_net", clientNet(conn.RemoteAddr()), "timeout", timeout)
			_ = conn.Close()
		})
		context.AfterFunc(ctx, func() { cs.idle.Stop() })
		return throttleReads(conn)
	}
}

func limitSessionChannels(next ssh.ChannelHandler) ssh.ChannelHandler {
	warned := ratelimit.New(1, refusalWarnEvery)
	return func(srv *ssh.Server, conn *gossh.ServerConn, newChan gossh.NewChannel, ctx ssh.Context) {
		cs, _ := ctx.Value(ctxKeyConnSessions).(*connSessions)
		if cs.opened.Add(1) > maxChannelsPerConnection {
			// Closed without a refusal: writing one would wait on a client that has stopped reading.
			_ = conn.Close()
			noteRefusal(ctx, warned, "rejected_channel_total", "too many sessions opened on this connection")
			return
		}
		cs.watch.Do(func() { go hangUpWhenDead(ctx, conn) })
		if cs.open.Add(1) > maxSessionsPerConnection {
			cs.open.Add(-1)
			const reason = "too many sessions open on this connection"
			noteRefusal(ctx, warned, "rejected_channel_limit", reason)
			_ = newChan.Reject(gossh.ResourceShortage, reason)
			return
		}
		defer cs.open.Add(-1)
		next(srv, conn, sessionChannel{NewChannel: newChan, ctx: ctx, conn: cs, peer: conn}, ctx)
	}
}

func noteRefusal(ctx ssh.Context, warned *ratelimit.SlidingWindow, outcome, reason string) {
	observability.SSHSession(ctx, outcome)
	host, _ := clientHost(ctx.RemoteAddr())
	slog.Log(ctx, refusalLogLevel(warned, host), reason, "remote_addr", addrString(ctx.RemoteAddr()))
}

type sessionChannel struct {
	gossh.NewChannel
	ctx  ssh.Context
	conn *connSessions
	peer io.Closer
}

func (c sessionChannel) Accept() (gossh.Channel, <-chan *gossh.Request, error) {
	ch, reqs, err := c.NewChannel.Accept()
	if err != nil {
		return nil, nil, fmt.Errorf("accept session channel: %w", err)
	}
	admitted := make(chan *gossh.Request)
	drained := newDrainedChannel(ch, &requestGate{conn: c.conn}, c.hangUpStalled)
	go drained.takeInput()
	go discard(ch.Stderr(), drained.closed)
	go c.admitRequests(drained, reqs, admitted)
	return drained, admitted, nil
}

func (c sessionChannel) hangUpStalled() {
	slog.InfoContext(c.ctx, "closing ssh connection: the client stopped taking output",
		"client_net", clientNet(c.ctx.RemoteAddr()), "stalled", writeStall)
	_ = c.peer.Close()
}

// x/crypto queues what a client sends until it is read, even after our own close, at up to 100 MiB of heap a channel.
// So it is read whether or not the session does, and at most maxHeldInput of it is kept.
type drainedChannel struct {
	gossh.Channel
	gate      *requestGate
	onStall   func()
	closed    chan struct{}
	mu        sync.Mutex
	changed   *sync.Cond
	held      []byte
	inputDone error
}

func newDrainedChannel(ch gossh.Channel, gate *requestGate, onStall func()) *drainedChannel {
	c := &drainedChannel{Channel: ch, gate: gate, onStall: onStall, closed: make(chan struct{})}
	c.changed = sync.NewCond(&c.mu)
	return c
}

func (c *drainedChannel) takeInput() {
	chunk := make([]byte, readChunk)
	for {
		n, err := c.Channel.Read(chunk)
		c.hold(chunk[:n], err)
		if err != nil {
			discard(c.Channel, c.closed)
			return
		}
	}
}

func (c *drainedChannel) hold(input []byte, done error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.inputDone != nil {
		return
	}
	c.held = append(c.held, input[:min(len(input), maxHeldInput-len(c.held))]...)
	c.inputDone = done
	c.changed.Broadcast()
}

func (c *drainedChannel) Read(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for len(c.held) == 0 && c.inputDone == nil {
		c.changed.Wait()
	}
	if len(c.held) == 0 {
		return 0, c.inputDone
	}
	n := copy(p, c.held)
	c.held = append(c.held[:0], c.held[n:]...)
	return n, nil
}

func (c *drainedChannel) Write(p []byte) (int, error) {
	return stallWriter{c.Channel, c.onStall}.Write(p)
}

func (c *drainedChannel) Stderr() io.ReadWriter {
	return stallWriter{c.Channel.Stderr(), c.onStall}
}

// A client that grants no window blocks a write for good, and with it the session's event loop or the refusal it was owed.
type stallWriter struct {
	io.ReadWriter
	onStall func()
}

func (w stallWriter) Write(p []byte) (int, error) {
	stalled := time.AfterFunc(writeStall, w.onStall)
	defer stalled.Stop()
	return w.ReadWriter.Write(p) //nolint:wrapcheck // a pass-through
}

// Ends the session itself: a client that never confirms the close would otherwise hold its connection open for good.
func (c *drainedChannel) Close() error {
	c.gate.end()
	c.hold(nil, io.EOF)
	return c.Channel.Close() //nolint:wrapcheck // a pass-through
}

// A client may go on sending after its EOF, and x/crypto queues that too: only the channel's close ends it.
func discard(r io.Reader, closed <-chan struct{}) {
	for {
		_, _ = io.Copy(io.Discard, r)
		select {
		case <-closed:
			return
		case <-time.After(discardEvery):
		}
	}
}

func (c sessionChannel) admitRequests(ch *drainedChannel, reqs <-chan *gossh.Request, admitted chan<- *gossh.Request) {
	defer close(ch.closed)
	defer close(admitted)
	gate := ch.gate
	gate.shellDeadline = time.AfterFunc(c.conn.timeout, func() {
		slog.InfoContext(c.ctx, "closing ssh session channel that never asked for a shell",
			"client_net", clientNet(c.ctx.RemoteAddr()), "timeout", c.conn.timeout)
		_ = ch.Close()
	})
	defer gate.close()
	for req := range reqs {
		if gate.admits(req) {
			admitted <- req
		} else {
			_ = req.Reply(false, nil)
		}
	}
}

type requestGate struct {
	conn          *connSessions
	shellDeadline *time.Timer
	envRequests   int
	envBytes      int
	started       atomic.Bool
	ended         sync.Once
}

func (g *requestGate) admits(req *gossh.Request) bool {
	switch req.Type {
	case "env":
		g.envRequests++
		g.envBytes += len(req.Payload)
		return g.envRequests <= maxEnvRequests && g.envBytes <= maxEnvBytes
	case "window-change":
		// charm ssh parks a resize on a one-slot channel nothing reads before the handler runs: a second one wedges the connection.
		return g.started.Load()
	case "signal":
		// charm ssh would keep 128 of them at up to 256 KiB each, for a reader this server does not have.
		return false
	case "shell", "exec":
		g.start()
	}
	return true
}

func (g *requestGate) start() {
	if g.started.Swap(true) {
		return
	}
	g.shellDeadline.Stop()
	g.conn.handlerStarted()
}

func (g *requestGate) close() {
	g.shellDeadline.Stop()
	g.end()
}

func (g *requestGate) end() {
	if g.started.Load() {
		g.ended.Do(g.conn.handlerEnded)
	}
}
