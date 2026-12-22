package router

import (
	"context"
	"sync"

	tea "charm.land/bubbletea/v2"
)

// One read runs and only the newest waits, so no number of keystrokes holds a second pool connection.
type LoadQueue struct {
	running chan struct{}

	mu     sync.Mutex
	newest chan struct{}
}

func NewLoadQueue() *LoadQueue {
	return &LoadQueue{running: make(chan struct{}, 1)}
}

func (g *GlobalContext) Load(query tea.Cmd) tea.Cmd {
	session, queue := g.RequestContext(), g.Loads
	return func() tea.Msg { return queue.run(session, query) }
}

func (q *LoadQueue) run(session context.Context, query tea.Cmd) tea.Msg {
	if q == nil {
		return query()
	}
	superseded := q.supersedeWaiting()
	select {
	case q.running <- struct{}{}:
		defer func() { <-q.running }()
		return query()
	case <-superseded:
		return nil
	case <-session.Done():
		return nil
	}
}

func (q *LoadQueue) supersedeWaiting() <-chan struct{} {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.newest != nil {
		close(q.newest)
	}
	q.newest = make(chan struct{})
	return q.newest
}
