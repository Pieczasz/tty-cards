package ssh

import (
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Pieczasz/tty-cards/internal/config"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	gossh "golang.org/x/crypto/ssh"
)

func TestNewAuthLimit_ServesNeighbouringNetworksButNotAWholePrefix(t *testing.T) {
	t.Parallel()
	const neighbours, prefix = 8, 1000
	allowed := newAuthLimit(&config.Config{RateLimitCount: 1, RateLimitWindow: time.Hour})
	key := testPublicKey(t)

	served := 0
	for network := range prefix {
		if allowed(newStubSSHContext(stubAddr{fmt.Sprintf("[2001:db8:1:%x::1]:22", network)}), key) {
			served++
		}
		if network < neighbours {
			require.Equal(t, network+1, served, "a household was refused for its neighbours")
		}
	}

	assert.Less(t, served, prefix/10, "one /48 rotating its /64s is served as if it were many clients")
}

func TestSessionFilter_PassesLittleOfASustainedFlood(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const flood = 10_000

		passed := passedOf(budgetedSession(), tea.KeyPressMsg{Code: 'j', Text: "j"}, flood, time.Millisecond)

		assert.Less(t, passed, flood/10)
	})
}

type parkedChannel struct {
	gossh.Channel
	readers, most atomic.Int32
	eof           chan struct{}
}

func (c *parkedChannel) Read([]byte) (int, error) {
	c.most.Store(max(c.most.Load(), c.readers.Add(1)))
	defer c.readers.Add(-1)
	<-c.eof
	return 0, io.EOF
}

func TestSessionChannel_HasOneReaderAtATime(t *testing.T) {
	t.Parallel()
	inner := &parkedChannel{eof: make(chan struct{})}
	ch := newDrainedChannel(inner, nil, nil)
	go ch.takeInput()
	var reads sync.WaitGroup
	read := func() { _, _ = ch.Read(make([]byte, 1)) }
	reads.Go(read)
	require.Eventually(t, func() bool { return inner.readers.Load() == 1 }, 5*time.Second, time.Millisecond)

	reads.Go(read)
	time.Sleep(50 * time.Millisecond)

	assert.EqualValues(t, 1, inner.most.Load(), "x/crypto parks a second reader for good at EOF")
	close(ch.closed)
	close(inner.eof)
	reads.Wait()
}
