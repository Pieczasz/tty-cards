package ssh

import (
	"io"
	"net"
	"testing"
	"testing/synctest"
	"time"

	"charm.land/ssh"
	"github.com/stretchr/testify/assert"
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

func TestLimitSessionChannels_ClosesASilentConnectionBeforeItCostsTheSeat(t *testing.T) {
	t.Parallel()
	const thirdMissedTurnAtTheEarliest = 65 * time.Second
	synctest.Test(t, func(t *testing.T) {
		const alive = time.Hour + time.Second
		peer := &answeringPeer{diesAt: time.Now().Add(alive), closed: make(chan struct{})}
		ctx := newStubSSHContext(peer.RemoteAddr())
		ctx.SetValue(ctxKeyConnSessions, &connSessions{})
		session := func(*ssh.Server, *gossh.ServerConn, gossh.NewChannel, ssh.Context) { <-peer.closed }
		began := time.Now()

		limitSessionChannels(session)(nil, &gossh.ServerConn{Conn: peer}, nil, ctx)

		silentFor := time.Since(began) - alive
		assert.Positive(t, silentFor, "a client that answers was hung up on")
		assert.Less(t, silentFor, thirdMissedTurnAtTheEarliest)
	})
}
