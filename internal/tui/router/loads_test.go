package router

import (
	"context"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
)

type slowQuery struct {
	latency          time.Duration
	started, running atomic.Int64
	peak             atomic.Int64
}

func (q *slowQuery) run() tea.Msg {
	q.started.Add(1)
	q.peak.Store(max(q.peak.Load(), q.running.Add(1)))
	defer q.running.Add(-1)
	time.Sleep(q.latency)
	return "loaded"
}

func TestLoadQueue_RunsOneLoadAtATimeAndOnlyTheNewestWaiter(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		g := GlobalContext{Loads: NewLoadQueue(), SessionCtx: t.Context()}
		query := &slowQuery{latency: 50 * time.Millisecond}
		var delivered atomic.Int64

		for range 3000 {
			go func() {
				if g.Load(query.run)() != nil {
					delivered.Add(1)
				}
			}()
			synctest.Wait()
		}
		time.Sleep(time.Second)
		synctest.Wait()

		assert.EqualValues(t, 1, query.peak.Load(), "loads overlapped")
		assert.EqualValues(t, 2, query.started.Load(), "the running load and the newest waiter")
		assert.EqualValues(t, 2, delivered.Load())
	})
}

func TestLoadQueue_AWaiterGivesUpWhenTheSessionEnds(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		session, end := context.WithCancel(t.Context())
		g := GlobalContext{Loads: NewLoadQueue(), SessionCtx: session}
		query := &slowQuery{latency: time.Minute}
		waiter := make(chan tea.Msg, 1)

		go g.Load(query.run)()
		synctest.Wait()
		go func() { waiter <- g.Load(query.run)() }()
		synctest.Wait()
		end()

		assert.Nil(t, <-waiter)
		time.Sleep(query.latency)
		assert.EqualValues(t, 1, query.started.Load())
	})
}

func TestLoad_WithoutAQueueRunsTheQuery(t *testing.T) {
	t.Parallel()
	g := GlobalContext{}

	assert.Equal(t, "loaded", g.Load(func() tea.Msg { return "loaded" })())
}
