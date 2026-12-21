// Package drain is shutdown's "stop admitting, then wait for what got in".
package drain

import (
	"context"
	"sync"
)

type Gate struct {
	// A WaitGroup alone permits Add after Wait saw zero; mu makes Enter and closing exclude each other.
	mu      sync.Mutex
	closed  bool
	wg      sync.WaitGroup
	drained chan struct{}
}

func (g *Gate) Enter() (release func(), ok bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return func() {}, false
	}
	g.wg.Add(1)
	return sync.OnceFunc(g.wg.Done), true
}

func (g *Gate) Close() {
	g.mu.Lock()
	g.closed = true
	g.mu.Unlock()
}

func (g *Gate) Closed() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.closed
}

func (g *Gate) Wait(ctx context.Context) bool {
	select {
	case <-g.closeAndWatch():
		return true
	case <-ctx.Done():
		return false
	}
}

func (g *Gate) closeAndWatch() <-chan struct{} {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.closed = true
	if g.drained == nil {
		drained := make(chan struct{})
		g.drained = drained
		go func() {
			g.wg.Wait()
			close(drained)
		}()
	}
	return g.drained
}
