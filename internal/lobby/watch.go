package lobby

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"

	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/observability"
)

type gameStart struct {
	engine *game.Engine
	feed   <-chan game.Event
	req    finalizeRequest
}

func (l *Lobby) watchLocked(engine *game.Engine, ref db.GameRef) (gameStart, error) {
	ch, err := engine.Subscribe()
	if err != nil {
		observability.SubscribeFailure(context.Background(), "game")
		return gameStart{}, fmt.Errorf("subscribe to game feed: %w", err)
	}
	return gameStart{engine: engine, feed: ch, req: finalizeRequest{
		lobbyCode: l.code,
		game:      ref,
		isRanked:  l.options.isRanked,
		startedAt: l.startedAt,
	}}, nil
}

func (m *Manager) watchGame(l *Lobby, start gameStart) {
	defer m.recoverGoroutine("watch")
	engine := start.engine
	defer engine.Unsubscribe(start.feed)
	ctx := m.appCtx
	slug := start.req.game.Slug
	defer func() {
		if n := engine.Dropped(); n > 0 {
			observability.BroadcastDropped(ctx, "game", n)
		}
	}()

	for event := range start.feed {
		switch event.Type {
		case game.EventTurnTimedOut:
			observability.TurnTimedOut(ctx, slug)
		case game.EventPlayerIdle:
			observability.PlayerIdleRemoved(ctx, slug)
		case game.EventGameEnded:
			m.requestFinalize(l, engine, event.Reason, start.req)
			return
		default:
		}
	}

	// RemoveLobby can close the feed before a leave in flight ends the game on the closed engine.
	if engine.IsFinished() {
		m.requestFinalize(l, engine, engine.EndReason(), start.req)
	}
}

func (m *Manager) requestFinalize(l *Lobby, engine *game.Engine, reason game.EndReason, req finalizeRequest) {
	observability.GameFinished(m.appCtx, req.game.Slug, req.isRanked, reason.String(),
		time.Since(req.startedAt))
	m.releaseFinishedGame(l)
	m.finalizeFinishedGame(req, engine, reason)
}

func (m *Manager) releaseFinishedGame(l *Lobby) {
	l.mu.Lock()
	finished := l.releaseFinishedGameLocked()
	bc := l.broadcaster
	l.mu.Unlock()

	if finished == nil {
		return
	}
	finished.Close()
	m.releaseHeldSeats(l)
	if bc != nil {
		bc.Broadcast(Event{Type: EventPlayersUpdated})
	}
}

func (m *Manager) recoverGoroutine(where string) {
	r := recover()
	if r == nil || m == nil {
		return
	}
	slog.ErrorContext(m.appCtx, "lobby goroutine panicked",
		"where", where, "panic", r, "stack", string(debug.Stack()))
}
