package drain

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/goleak"
)

func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}

func TestGate_WaitReturnsOnceEveryEntryIsReleased(t *testing.T) {
	t.Parallel()
	var g Gate
	release, ok := g.Enter()
	require.True(t, ok)

	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancel()
	require.False(t, g.Wait(ctx), "an entry still in flight must hold the drain")

	release()
	require.True(t, g.Wait(t.Context()))
}

func TestGate_EnterAfterCloseIsRefused(t *testing.T) {
	t.Parallel()
	var g Gate
	g.Close()
	release, ok := g.Enter()
	assert.False(t, ok, "a closed gate admitted an entry")
	release()
	require.True(t, g.Wait(t.Context()), "a refused entry was counted")
}

func TestGate_ClosedFollowsCloseAndWait(t *testing.T) {
	t.Parallel()
	var closed, waited Gate
	assert.False(t, closed.Closed(), "the zero gate is open")
	closed.Close()
	assert.True(t, closed.Closed())
	require.True(t, waited.Wait(t.Context()))
	assert.True(t, waited.Closed(), "Wait must close the gate")
}

func TestGate_EnterAfterWaitIsRefused(t *testing.T) {
	t.Parallel()
	var g Gate
	require.True(t, g.Wait(t.Context()))
	_, ok := g.Enter()
	assert.False(t, ok, "Wait must close the gate")
}

func TestGate_ReleaseTwiceDoesNotPanic(t *testing.T) {
	t.Parallel()
	var g Gate
	release, ok := g.Enter()
	require.True(t, ok)
	release()
	release()
	require.True(t, g.Wait(t.Context()))
}

func TestGate_TimedOutWaitsShareOneWaiter(t *testing.T) {
	t.Parallel()
	var g Gate
	release, ok := g.Enter()
	require.True(t, ok)

	first := timedOutWait(t, &g)
	second := timedOutWait(t, &g)
	assert.Equal(t, first, second, "a second Wait started a second waiter")

	release()
	require.True(t, g.Wait(t.Context()))
}

func timedOutWait(t *testing.T, g *Gate) chan struct{} {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Millisecond)
	defer cancel()
	require.False(t, g.Wait(ctx))
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.drained
}
