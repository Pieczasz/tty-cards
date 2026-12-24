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

func (over finishedGame) recoverLostMatch(ctx context.Context) {
	r := recover()
	if r == nil {
		return
	}
	over.logger().ErrorContext(ctx, "panic while recording a finished match", "panic", r, "stack", string(debug.Stack()))
	observability.MatchFinalize(ctx, "error", over.isRanked)
}

type matchRecorder struct {
	repo db.MatchRepository
}

func (r matchRecorder) record(
	ctx context.Context, over finishedGame, shuttingDown bool,
) (written map[uuid.UUID]db.StoredRating) {
	// Detached so that a cancelled app context cannot lose a match. SIGTERM does not cancel it: cmd/server does, after the finalizers.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), finalizeTimeout)
	defer cancel()
	res, ok := r.resultToRecord(ctx, over)
	if !ok {
		observability.MatchFinalize(ctx, "dropped", over.isRanked)
		return nil
	}
	rated := over.isRanked && over.mayRate(ctx, shuttingDown)
	written, err := r.write(ctx, res, rated)
	if err != nil {
		over.logger().ErrorContext(ctx, "record finished match", "error", err, "rated", rated)
		observability.MatchFinalize(ctx, "error", over.isRanked)
		return nil
	}
	observability.MatchFinalize(ctx, "ok", over.isRanked)
	return written
}

func (r matchRecorder) resultToRecord(ctx context.Context, over finishedGame) (matchResult, bool) {
	switch {
	case r.repo == nil:
		over.logger().ErrorContext(ctx, "finished match dropped; there is no match repository")
		return matchResult{}, false
	case over.game.Slug == "":
		over.logger().ErrorContext(ctx, "finished match dropped; the lobby recorded no game")
		return matchResult{}, false
	}
	return over.result(ctx)
}

//nolint:wrapcheck // wrapping it again logged "finalize ranked match: finalize ranked match"
func (r matchRecorder) write(ctx context.Context, res matchResult, rated bool) (map[uuid.UUID]db.StoredRating, error) {
	switch {
	case !rated:
		return nil, r.repo.RecordCasualMatch(ctx, res.ref, res.casualSeats())
	case res.interrupted:
		return r.repo.FinalizeInterruptedMatch(ctx, res.ref, res.seats)
	default:
		return r.repo.FinalizeRankedMatch(ctx, res.ref, res.seats)
	}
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

func (over finishedGame) result(ctx context.Context) (matchResult, bool) {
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

func (over finishedGame) mayRate(ctx context.Context, shuttingDown bool) bool {
	why := unratedReason(over.reason, shuttingDown)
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
