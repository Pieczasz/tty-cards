package ssh

import (
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Pieczasz/tty-cards/internal/config"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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
