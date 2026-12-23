package ssh

import (
	"io"
	"net"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	gossh "golang.org/x/crypto/ssh"
)

type answeringPeer struct {
	gossh.Conn
	diesAt time.Time
	closed chan struct{}
	once   sync.Once
}

func newAnsweringPeer(lives time.Duration) *answeringPeer {
	return &answeringPeer{diesAt: time.Now().Add(lives), closed: make(chan struct{})}
}

func (*answeringPeer) RemoteAddr() net.Addr { return stubAddr{"192.0.2.1:2222"} }

func (p *answeringPeer) Close() error {
	p.once.Do(func() { close(p.closed) })
	return nil
}

func (p *answeringPeer) SendRequest(string, bool, []byte) (bool, []byte, error) {
	if time.Now().Before(p.diesAt) {
		return false, nil, nil
	}
	<-p.closed
	return false, nil, io.EOF
}

func TestHangUpWhenDead_ClosesASilentConnectionBeforeItCostsTheSeat(t *testing.T) {
	t.Parallel()
	const thirdMissedTurnAtTheEarliest = 65 * time.Second
	synctest.Test(t, func(t *testing.T) {
		const alive = time.Hour + time.Second
		peer := newAnsweringPeer(alive)
		began := time.Now()

		hangUpWhenDead(newStubSSHContext(peer.RemoteAddr()), peer)

		silentFor := time.Since(began) - alive
		assert.Positive(t, silentFor, "a client that answers was hung up on")
		assert.Less(t, silentFor, thirdMissedTurnAtTheEarliest)
	})
}
