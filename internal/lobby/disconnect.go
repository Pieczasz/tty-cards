package lobby

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Pieczasz/tty-cards/internal/game"
)

const disconnectGrace = 90 * time.Second

type graceHold struct {
	gen     uint64
	timer   *time.Timer
	done    <-chan struct{}
	finish  func()
	claimed atomic.Bool
}

// Once: the timer's callback and a claim that passed the gate just before StopNewGames can both finish it.
func newGraceHold(gen uint64) *graceHold {
	done := make(chan struct{})
	return &graceHold{gen: gen, done: done, finish: sync.OnceFunc(func() { close(done) })}
}

// Guarded by Manager.mu, which the caller of every method holds.
type graceTimers struct {
	seq      uint64
	pending  map[string]*graceHold
	expiring map[string]*graceHold
}

func newGraceTimers() graceTimers {
	return graceTimers{
		pending:  make(map[string]*graceHold),
		expiring: make(map[string]*graceHold),
	}
}

func (d *graceTimers) clearLocked(id string) {
	if h, ok := d.pending[id]; ok {
		// A failed Stop leaves the finish to the running callback, or a waiter resumes before the leave.
		if h.timer.Stop() {
			h.finish()
		}
		delete(d.pending, id)
	}
	delete(d.expiring, id)
}

func (d *graceTimers) armLocked(id string, wait time.Duration, fire func(gen uint64)) {
	if old, ok := d.pending[id]; ok && old.timer.Stop() {
		old.finish()
	}
	d.seq++
	h := newGraceHold(d.seq)
	h.timer = time.AfterFunc(wait, func() {
		fire(h.gen)
		if !h.claimed.Load() {
			h.finish()
		}
	})
	d.pending[id] = h
}

func (d *graceTimers) claimExpiredLocked(id string, gen uint64) *graceHold {
	h, ok := d.pending[id]
	if !ok || h.gen != gen {
		return nil
	}
	h.timer.Stop()
	h.claimed.Store(true)
	delete(d.pending, id)
	d.expiring[id] = h
	return h
}

func (d *graceTimers) tryCancelLocked(id string) (cancelled bool, expiryDone <-chan struct{}) {
	if h, ok := d.expiring[id]; ok {
		return false, h.done
	}
	h, ok := d.pending[id]
	if !ok {
		return false, nil
	}
	if !h.timer.Stop() {
		return false, h.done
	}
	delete(d.pending, id)
	h.finish()
	return true, nil
}

func (m *Manager) DisconnectPlayer(ctx context.Context, p *game.Player) {
	if p == nil {
		return
	}
	m.ratings.forget(p.ID)
	switch m.seatAfterDrop(p) {
	case seatGivenUp:
		m.LeaveLobby(p)
	case seatHeld:
		slog.InfoContext(ctx, "session dropped mid-game, holding the seat",
			"player_id", p.ID, "grace", disconnectGrace.String())
	case notSeated:
	}
}

type dropOutcome uint8

const (
	notSeated dropOutcome = iota
	seatGivenUp
	seatHeld
)

func (m *Manager) seatAfterDrop(p *game.Player) dropOutcome {
	m.mu.Lock()
	defer m.mu.Unlock()
	// Read under m.mu: BeginShutdown sets the flag, then takes m.mu to drain the holds.
	if m.shuttingDown.Load() {
		return seatGivenUp
	}
	l := m.playerLobby[p.ID]
	if l == nil {
		return notSeated
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.state != inGame {
		// The leave runs after the locks drop: a standing ready flag could start the game with this seat in it.
		delete(l.ready, p.ID)
		return seatGivenUp
	}
	l.unsubscribePlayerLocked(p.ID)
	l.activeEngine.HoldSeat(p.ID)
	m.grace.armLocked(p.ID, disconnectGrace, func(gen uint64) { m.expireHold(p, gen) })
	return seatHeld
}

// Inside the drain the hold stays: giving it up would be a rated forfeit for a player the closed listener keeps out.
func (m *Manager) expireHold(p *game.Player, gen uint64) {
	defer m.recoverGoroutine("disconnect grace")
	if m.watchers.Closed() {
		return
	}
	m.mu.Lock()
	h := m.grace.claimExpiredLocked(p.ID, gen)
	m.mu.Unlock()
	if h == nil {
		return
	}
	defer h.finish()
	slog.InfoContext(m.appCtx, "disconnect grace expired, giving up the seat", "player_id", p.ID)
	m.LeaveLobby(p)
}

func (m *Manager) ResumePlayer(ctx context.Context, p *game.Player) {
	if p == nil {
		return
	}
	// Before the wait below: the expiry it waits for can end a match and rate this player.
	m.ratings.follow(p.ID)
	m.mu.Lock()
	cancelled, expiryDone := m.grace.tryCancelLocked(p.ID)
	if l := m.playerLobby[p.ID]; cancelled && l != nil {
		l.endHold(p.ID)
	}
	m.mu.Unlock()
	if cancelled {
		slog.InfoContext(ctx, "player reconnected inside the grace window", "player_id", p.ID)
		return
	}
	if expiryDone != nil {
		<-expiryDone
	}
}

func (m *Manager) giveUpHeldSeats(l *Lobby) {
	m.expireHolds(m.heldSeats(l))
}

// By generation: a player who resumed since has no hold to claim, and one who dropped again keeps the newer.
func (m *Manager) expireHolds(generations map[string]uint64) {
	for id, gen := range generations {
		m.expireHold(&game.Player{ID: id}, gen)
	}
}

func (m *Manager) heldSeats(l *Lobby) (generations map[string]uint64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	generations = make(map[string]uint64, len(m.grace.pending))
	for id, h := range m.grace.pending {
		if l == nil || m.playerLobby[id] == l {
			generations[id] = h.gen
		}
	}
	return generations
}
