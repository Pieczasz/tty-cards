package ssh

import (
	"errors"
	"sync"
	"sync/atomic"

	"uuid"
)

var errServerFull = errors.New("server is at capacity")

type account struct {
	mu   sync.Mutex
	gen  uint64
	conn any
	sess Displaceable
	refs int
}

type Displaceable interface {
	Displace(withConnection bool)
}

// Lock order is an account's mu, then the tracker's; the tracker's is never held while taking an account's.
type SessionTracker struct {
	mu          sync.Mutex
	accounts    map[uuid.UUID]*account
	live        atomic.Int64
	next        uint64
	maxSessions int
}

func NewSessionTracker(maxSessions int) *SessionTracker {
	return &SessionTracker{
		accounts:    make(map[uuid.UUID]*account),
		maxSessions: maxSessions,
	}
}

func (t *SessionTracker) acquire(userID uuid.UUID, create bool) *account {
	t.mu.Lock()
	defer t.mu.Unlock()
	a, ok := t.accounts[userID]
	if !ok {
		if !create {
			return nil
		}
		a = &account{}
		t.accounts[userID] = a
	}
	a.refs++
	return a
}

// Called after a.mu is unlocked: with no reference left nobody can be writing gen.
func (t *SessionTracker) unref(userID uuid.UUID, a *account) {
	t.mu.Lock()
	defer t.mu.Unlock()
	a.refs--
	if a.refs == 0 && a.gen == 0 {
		delete(t.accounts, userID)
	}
}

func (t *SessionTracker) Connect(userID uuid.UUID, conn any, sess Displaceable) (uint64, error) {
	a := t.acquire(userID, true)
	defer t.unref(userID, a)
	a.mu.Lock()
	gen, err := t.claim(a)
	if err != nil {
		a.mu.Unlock()
		return 0, err
	}
	displaced, otherConn := a.sess, a.conn != conn
	a.gen, a.conn, a.sess = gen, conn, sess
	a.mu.Unlock()

	if displaced != nil {
		displaced.Displace(otherConn)
	}
	return gen, nil
}

func (t *SessionTracker) claim(a *account) (uint64, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if a.gen == 0 {
		if t.maxSessions > 0 && t.live.Load() >= int64(t.maxSessions) {
			return 0, errServerFull
		}
		t.live.Add(1)
	}
	t.next++
	return t.next, nil
}

func (t *SessionTracker) Count() int {
	return int(t.live.Load())
}

func (t *SessionTracker) ReleaseWith(userID uuid.UUID, gen uint64, fn func()) bool {
	return t.withLive(userID, gen, func(a *account) {
		defer t.free(a)
		fn()
	})
}

func (t *SessionTracker) whileLive(userID uuid.UUID, gen uint64, fn func()) bool {
	return t.withLive(userID, gen, func(*account) { fn() })
}

func (t *SessionTracker) withLive(userID uuid.UUID, gen uint64, fn func(*account)) bool {
	a := t.acquire(userID, false)
	if a == nil {
		return false
	}
	defer t.unref(userID, a)
	a.mu.Lock()
	defer a.mu.Unlock()
	if gen == 0 || a.gen != gen {
		return false
	}
	fn(a)
	return true
}

func (t *SessionTracker) free(a *account) {
	a.gen, a.conn, a.sess = 0, nil, nil
	t.mu.Lock()
	t.live.Add(-1)
	t.mu.Unlock()
}
