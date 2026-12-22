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

	"charm.land/ssh"
	gossh "golang.org/x/crypto/ssh"
)

const (
	maxSessionsPerConnection = 2
	maxChannelsPerConnection = 16
	maxEnvRequests           = 32
	maxEnvBytes              = 8 << 10
)

type connSessions struct {
	open     atomic.Int32
	opened   atomic.Int32
	handlers atomic.Int32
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
	return func(srv *ssh.Server, conn *gossh.ServerConn, newChan gossh.NewChannel, ctx ssh.Context) {
		cs, _ := ctx.Value(ctxKeyConnSessions).(*connSessions)
		if cs.opened.Add(1) > maxChannelsPerConnection {
			refuseChannel(ctx, conn, newChan, "rejected_channel_total", "too many sessions opened on this connection")
			_ = conn.Close()
			return
		}
		if cs.open.Add(1) > maxSessionsPerConnection {
			cs.open.Add(-1)
			refuseChannel(ctx, conn, newChan, "rejected_channel_limit", "too many sessions open on this connection")
			return
		}
		defer cs.open.Add(-1)
		next(srv, conn, sessionChannel{NewChannel: newChan, ctx: ctx, conn: cs}, ctx)
	}
}

func refuseChannel(ctx ssh.Context, conn *gossh.ServerConn, newChan gossh.NewChannel, outcome, reason string) {
	observability.SSHSession(ctx, outcome)
	slog.WarnContext(ctx, reason, "remote_addr", conn.RemoteAddr().String())
	_ = newChan.Reject(gossh.ResourceShortage, reason)
}

type sessionChannel struct {
	gossh.NewChannel
	ctx  ssh.Context
	conn *connSessions
}

func (c sessionChannel) Accept() (gossh.Channel, <-chan *gossh.Request, error) {
	ch, reqs, err := c.NewChannel.Accept()
	if err != nil {
		return nil, nil, fmt.Errorf("accept session channel: %w", err)
	}
	admitted := make(chan *gossh.Request)
	drained := &drainedChannel{Channel: ch, gate: &requestGate{conn: c.conn}}
	go discard(ch.Stderr())
	go c.admitRequests(drained, reqs, admitted)
	return drained, admitted, nil
}

// x/crypto queues what a client sends until it is read, even after our own close, at up to 100 MiB of heap a channel.
type drainedChannel struct {
	gossh.Channel
	gate    *requestGate
	reading sync.Mutex
}

// One reader at a time: x/crypto wakes a single waiter at EOF and would park a second one for good.
func (c *drainedChannel) Read(p []byte) (int, error) {
	c.reading.Lock()
	defer c.reading.Unlock()
	return c.Channel.Read(p) //nolint:wrapcheck // io.EOF has to reach the session as itself
}

// Ends the session itself: a client that never confirms the close would otherwise hold its connection open for good.
func (c *drainedChannel) Close() error {
	c.gate.end()
	err := c.Channel.Close()
	go discard(c)
	return err //nolint:wrapcheck // a pass-through
}

func discard(r io.Reader) { _, _ = io.Copy(io.Discard, r) }

func (c sessionChannel) admitRequests(ch *drainedChannel, reqs <-chan *gossh.Request, admitted chan<- *gossh.Request) {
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
