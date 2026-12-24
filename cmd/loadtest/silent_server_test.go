package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"
)

// freezableConn reads nothing more once its table is frozen, so the ssh package behind it answers nothing.
type freezableConn struct {
	net.Conn

	frozen *atomic.Bool
	closed chan struct{}
	once   sync.Once
}

func (c *freezableConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if c.frozen.Load() {
		<-c.closed
		return 0, net.ErrClosed
	}
	return n, err
}

func (c *freezableConn) Close() error {
	c.once.Do(func() { close(c.closed) })
	return c.Conn.Close()
}

func silentServer(t *testing.T, serve func(channels <-chan ssh.NewChannel, frozen *atomic.Bool)) (addr string) {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	signer, err := ssh.NewSignerFromKey(key)
	require.NoError(t, err)
	cfg := &ssh.ServerConfig{NoClientAuth: true}
	cfg.AddHostKey(signer)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	var served sync.WaitGroup
	served.Go(func() {
		raw, err := listener.Accept()
		if err != nil {
			return
		}
		conn := &freezableConn{Conn: raw, frozen: &atomic.Bool{}, closed: make(chan struct{})}
		t.Cleanup(func() { _ = conn.Close() })
		_, channels, requests, err := ssh.NewServerConn(conn, cfg)
		if err != nil {
			return
		}
		go ssh.DiscardRequests(requests)
		serve(channels, conn.frozen)
	})
	t.Cleanup(func() {
		_ = listener.Close()
		served.Wait()
	})
	return listener.Addr().String()
}

func clientEnds(t *testing.T, r *runner, release <-chan struct{}) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.client(0, role{}, release)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		require.FailNow(t, "the client is still waiting for a server that stopped answering")
	}
}

func impatientRunner(addr string) *runner {
	return &runner{
		cfg:          config{addr: addr, journey: "idle", prefix: "t", menuSize: playerTermSize},
		results:      &results{},
		setupTimeout: time.Second,
		closeTimeout: 100 * time.Millisecond,
	}
}

func TestClient_GivesUpOnAServerThatNeverOpensTheSession(t *testing.T) {
	t.Parallel()
	r := impatientRunner(silentServer(t, func(<-chan ssh.NewChannel, *atomic.Bool) {}))

	clientEnds(t, r, make(chan struct{}))

	assert.Equal(t, map[string]int{errServerSilent.Error(): 1}, r.results.errs)
}

func TestClient_GivesUpOnAServerThatGoesSilentWhilePlaying(t *testing.T) {
	t.Parallel()
	release := make(chan struct{})
	r := impatientRunner(silentServer(t, func(channels <-chan ssh.NewChannel, frozen *atomic.Bool) {
		channel, requests, err := (<-channels).Accept()
		if err != nil {
			return
		}
		for req := range requests {
			if req.Type == "shell" {
				frozen.Store(true)
			}
			_ = req.Reply(true, nil)
			if req.Type == "shell" {
				_, _ = channel.Write([]byte("a frame"))
				close(release)
				return
			}
		}
	}))

	clientEnds(t, r, release)

	assert.Equal(t, map[string]int{errServerSilent.Error(): 1}, r.results.errs)
	assert.EqualValues(t, 1, r.results.peak.Load(), "the session was up before the server went silent")
}
