package ssh

import (
	"net"
	"time"

	"charm.land/ssh"
	gossh "golang.org/x/crypto/ssh"
)

const (
	wireBytesPerSecond = 32 << 10
	wireBurstBytes     = 256 << 10
	// Bounds how long a read can still sleep once its connection is closed.
	wireReadBytes = 4 << 10
)

// Slows a flood of tiny packets, key exchanges or requests, which cost the server far more than their sender.
type throttledConn struct {
	net.Conn
	budget tokenBucket
}

func throttleReads(conn net.Conn) net.Conn {
	return &throttledConn{Conn: conn, budget: newTokenBucket(wireBytesPerSecond, wireBurstBytes)}
}

func (c *throttledConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p[:min(len(p), wireReadBytes)])
	time.Sleep(c.budget.overdraw(float64(n), time.Now()))
	return n, err //nolint:wrapcheck // x/crypto needs io.EOF as itself
}

// A peer that stops reading its socket holds up every writer, also the replies and window updates stallWriter never sees.
func (c *throttledConn) Write(p []byte) (int, error) {
	stalled := time.AfterFunc(writeStall, func() { _ = c.Close() })
	defer stalled.Stop()
	return c.Conn.Write(p) //nolint:wrapcheck // a pass-through
}

// Without the library's finite-field and P-384/P-521 exchanges: a client may ask for a new one at any time, at up to 10ms of CPU each.
func cheapKeyExchanges(ssh.Context) *gossh.ServerConfig {
	return &gossh.ServerConfig{KeyExchanges: []string{
		gossh.KeyExchangeMLKEM768X25519, gossh.KeyExchangeCurve25519, gossh.KeyExchangeECDHP256,
	}}
}
