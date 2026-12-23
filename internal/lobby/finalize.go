package lobby

import (
	"context"
	"log/slog"
	"runtime/debug"
	"time"

	"github.com/Pieczasz/tty-cards/internal/broadcaster"
	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/observability"

	"uuid"
)

const finalizeTimeout = 15 * time.Second

type finalizeRequest struct {
	lobbyCode string
	game      db.GameRef
	isRanked  bool
	startedAt time.Time
	playerIDs []string
}

type finishedGame struct {
	finalizeRequest
	engine *game.Engine
	reason game.EndReason
}

func (over finishedGame) logger() *slog.Logger {
	return slog.With("lobby", over.lobbyCode, "game", over.game.Slug, "ranked", over.isRanked,
		"reason", over.reason.String(), "player_ids", over.playerIDs)
}

// Has to be deferred directly: recover returns nil when called any deeper.
func (over finishedGame) recoverLostMatch(ctx context.Context) {
	r := recover()
	if r == nil {
		return
	}
	over.logger().ErrorContext(ctx, "panic while recording a finished match", "panic", r, "stack", string(debug.Stack()))
	observability.MatchFinalize(ctx, "error", over.isRanked)
}

func (m *Manager) finalize(over finishedGame) (written map[uuid.UUID]db.StoredRating) {
	if m.matchRepo == nil {
		return nil
	}
	if over.game.Slug == "" {
		over.logger().ErrorContext(m.appCtx, "finished match dropped; the lobby recorded no game")
		observability.MatchFinalize(m.appCtx, "dropped", over.isRanked)
		return nil
	}
	// Detached from the app context: a match ending during the drain must still be written.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(m.appCtx), finalizeTimeout)
	defer cancel()
	return m.persist(ctx, over)
}

func unratedReason(reason game.EndReason, shuttingDown bool) string {
	switch {
	case reason == game.EndReasonRulesError:
		return "rules error ended the match; recording without Elo"
	case reason == game.EndReasonAbandoned:
		return "every seat left the match; recording without Elo"
	case shuttingDown:
		return "server is shutting down; recording the ranked match without Elo"
	}
	return ""
}

type matchResult struct {
	ref         db.GameRef
	seats       []db.Seat
	interrupted bool
}

func (r matchResult) casualSeats() []db.Seat {
	if r.interrupted {
		return db.WithoutPlaces(r.seats)
	}
	return r.seats
}

func (m *Manager) persist(ctx context.Context, over finishedGame) (written map[uuid.UUID]db.StoredRating) {
	res, ok := over.resultToRecord(ctx)
	if !ok {
		observability.MatchFinalize(ctx, "dropped", over.isRanked)
		return nil
	}
	rated := over.isRanked && m.mayRate(ctx, over)
	written, err := m.recordFinishedMatch(ctx, res, rated)
	if err != nil {
		over.logger().ErrorContext(ctx, "record finished match", "error", err, "rated", rated)
		observability.MatchFinalize(ctx, "error", over.isRanked)
		return nil
	}
	observability.MatchFinalize(ctx, "ok", over.isRanked)
	return written
}

func (over finishedGame) resultToRecord(ctx context.Context) (matchResult, bool) {
	standings := over.engine.Standings()
	if len(standings) == 0 {
		over.logger().WarnContext(ctx, "finished match had no standings; nothing recorded")
		return matchResult{}, false
	}
	res := matchResult{ref: over.game, interrupted: over.reason == game.EndReasonInterrupted}
	for i, s := range standings {
		if s.Player == nil || s.Player.UserID == uuid.Nil() {
			over.logger().ErrorContext(ctx, "standing player has no database user; match not recorded", "player_index", i)
			return matchResult{}, false
		}
		res.seats = append(res.seats, db.Seat{UserID: s.Player.UserID, Place: s.Place, Left: s.Left})
	}
	return res, true
}

func (m *Manager) mayRate(ctx context.Context, over finishedGame) bool {
	why := unratedReason(over.reason, m.shuttingDown.Load())
	if why != "" {
		slog.WarnContext(ctx, why, "lobby", over.lobbyCode, "game", over.game.Slug)
	}
	return why == ""
}

func (m *Manager) refreshRatings(slug string, written map[uuid.UUID]db.StoredRating) {
	if len(written) == 0 {
		return
	}
	m.mu.Lock()
	var changed []*broadcaster.Broadcaster[Event]
	for l := range m.storeFreshRatingsLocked(slug, written) {
		if bc := l.refreshRatings(m.freshRatings); bc != nil {
			changed = append(changed, bc)
		}
	}
	m.mu.Unlock()

	for _, bc := range changed {
		bc.Broadcast(Event{Type: EventPlayersUpdated})
	}
}

func (m *Manager) storeFreshRatingsLocked(slug string, written map[uuid.UUID]db.StoredRating) (tables map[*Lobby]struct{}) {
	tables = make(map[*Lobby]struct{}, len(written))
	for id, rating := range written {
		key := id.String()
		if m.freshRatings[key] == nil {
			m.freshRatings[key] = make(map[string]db.StoredRating, 1)
		}
		if rating.MatchesPlayed < m.freshRatings[key][slug].MatchesPlayed {
			continue
		}
		m.freshRatings[key][slug] = rating
		if l := m.playerLobby[key]; l != nil {
			tables[l] = struct{}{}
		}
	}
	return tables
}

//nolint:wrapcheck // wrapping it again logged "finalize ranked match: finalize ranked match"
func (m *Manager) recordFinishedMatch(ctx context.Context, res matchResult, rated bool) (map[uuid.UUID]db.StoredRating, error) {
	switch {
	case !rated:
		return nil, m.matchRepo.RecordCasualMatch(ctx, res.ref, res.casualSeats())
	case res.interrupted:
		return m.matchRepo.FinalizeInterruptedMatch(ctx, res.ref, res.seats)
	default:
		return m.matchRepo.FinalizeRankedMatch(ctx, res.ref, res.seats)
	}
}

func (m *Manager) StopNewGames() {
	m.watchers.Close()
}

func (m *Manager) BeginShutdown() {
	m.stopRating()
	for id := range m.heldSeats(nil) {
		m.LeaveLobby(&game.Player{ID: id})
	}
}

// The gate closes first: a game admitted after the flag could only end unrated.
func (m *Manager) stopRating() {
	m.watchers.Close()
	m.shuttingDown.Store(true)
}

func (m *Manager) WaitForFinalizers(timeout time.Duration) bool {
	m.stopRating()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return m.watchers.Wait(ctx)
}
