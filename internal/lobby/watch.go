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

	"uuid"
)

type gameStart struct {
	engine *game.Engine
	feed   <-chan game.Event
	req    finalizeRequest
}

func (l *Lobby) watchLocked(engine *game.Engine) (gameStart, error) {
	ch, err := engine.Subscribe()
	if err != nil {
		observability.SubscribeFailure(context.Background(), "game")
		return gameStart{}, fmt.Errorf("subscribe to game feed: %w", err)
	}
	return gameStart{engine: engine, feed: ch, req: finalizeRequest{
		lobbyCode: l.code,
		game:      db.GameRef{Slug: l.game.Slug, Name: l.game.Name},
		isRanked:  l.options.isRanked,
		startedAt: time.Now(),
		playerIDs: l.seatIDsLocked(),
	}}, nil
}

func (l *Lobby) seatIDsLocked() []string {
	ids := make([]string, 0, l.seatCountLocked())
	for p := range l.seatsLocked() {
		ids = append(ids, p.ID)
	}
	return ids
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
			m.settle(l, finishedGame{start.req, engine, event.Reason})
			return
		default:
		}
	}

	// RemoveLobby can close the feed before a leave in flight ends the game on the closed engine.
	if engine.IsFinished() {
		m.settle(l, finishedGame{start.req, engine, engine.EndReason()})
	}
}

func (m *Manager) settle(l *Lobby, over finishedGame) {
	observability.GameFinished(m.appCtx, over.game.Slug, over.isRanked, over.reason.String(),
		time.Since(over.startedAt))
	m.refreshRatings(over.game.Slug, m.reopenAndRecord(l, over))
}

func (m *Manager) reopenAndRecord(l *Lobby, over finishedGame) (written map[uuid.UUID]db.StoredRating) {
	defer over.recoverLostMatch(m.appCtx)
	m.releaseFinishedGame(l)
	return m.matches.record(m.appCtx, over, m.shuttingDown.Load())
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
	m.giveUpHeldSeats(l)
	if bc != nil {
		bc.Broadcast(Event{Type: EventPlayersUpdated})
	}
}

func (m *Manager) recoverGoroutine(where string) {
	r := recover()
	if r == nil {
		return
	}
	slog.ErrorContext(m.appCtx, "lobby goroutine panicked",
		"where", where, "panic", r, "stack", string(debug.Stack()))
}
