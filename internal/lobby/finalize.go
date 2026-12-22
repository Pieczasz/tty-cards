package lobby

import (
	"context"
	"log/slog"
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
}

type finishedGame struct {
	finalizeRequest
	engine *game.Engine
	reason game.EndReason
}

func (m *Manager) finalize(over finishedGame) {
	if m.matchRepo == nil {
		return
	}
	if over.game.Slug == "" {
		slog.ErrorContext(m.appCtx, "finished match dropped; the lobby recorded no game",
			"lobby", over.lobbyCode, "ranked", over.isRanked)
		observability.MatchFinalize(m.appCtx, "dropped", over.isRanked)
		return
	}
	// Detached from the app context: a match ending during the drain must still be written.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(m.appCtx), finalizeTimeout)
	defer cancel()
	m.persist(ctx, over)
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
	userIDs     []uuid.UUID
	places      []int
	leavers     []uuid.UUID
	interrupted bool
}

func (r matchResult) finalPlaces() []int {
	if r.interrupted {
		return db.UnplacedSeats(len(r.userIDs))
	}
	return r.places
}

func (m *Manager) persist(ctx context.Context, over finishedGame) {
	res, ok := over.resultToRecord(ctx)
	if !ok {
		observability.MatchFinalize(ctx, "dropped", over.isRanked)
		return
	}
	rated := over.isRanked && m.mayRate(ctx, over)
	written, err := m.recordFinishedMatch(ctx, res, rated)
	if err != nil {
		slog.ErrorContext(ctx, "record finished match",
			"error", err, "lobby", over.lobbyCode, "game", over.game.Slug, "ranked", rated)
		observability.MatchFinalize(ctx, "error", over.isRanked)
		return
	}
	observability.MatchFinalize(ctx, "ok", over.isRanked)
	m.refreshRatings(over.game.Slug, written)
}

func (over finishedGame) resultToRecord(ctx context.Context) (matchResult, bool) {
	standings := over.engine.Standings()
	if len(standings) == 0 {
		slog.WarnContext(ctx, "finished match had no standings; nothing recorded",
			"lobby", over.lobbyCode, "game", over.game.Slug, "ranked", over.isRanked, "reason", over.reason.String())
		return matchResult{}, false
	}
	res := matchResult{ref: over.game, interrupted: over.reason == game.EndReasonInterrupted}
	for i, s := range standings {
		if s.Player == nil || s.Player.UserID == uuid.Nil() {
			slog.ErrorContext(ctx, "standing player has no database user; match not recorded",
				"lobby", over.lobbyCode, "game", over.game.Slug, "ranked", over.isRanked, "player_index", i)
			return matchResult{}, false
		}
		res.userIDs = append(res.userIDs, s.Player.UserID)
		res.places = append(res.places, s.Place)
	}
	res.leavers = leaverIDs(standings)
	return res, true
}

func (m *Manager) mayRate(ctx context.Context, over finishedGame) bool {
	why := unratedReason(over.reason, m.shuttingDown.Load())
	if why != "" {
		slog.WarnContext(ctx, why, "lobby", over.lobbyCode, "game", over.game.Slug)
	}
	return why == ""
}

func (m *Manager) refreshRatings(slug string, written map[uuid.UUID]uint32) {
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

func (m *Manager) storeFreshRatingsLocked(slug string, written map[uuid.UUID]uint32) (tables map[*Lobby]struct{}) {
	tables = make(map[*Lobby]struct{}, len(written))
	for id, rating := range written {
		key := id.String()
		if m.freshRatings[key] == nil {
			m.freshRatings[key] = make(map[string]uint32, 1)
		}
		m.freshRatings[key][slug] = rating
		if l := m.playerLobby[key]; l != nil {
			tables[l] = struct{}{}
		}
	}
	return tables
}

//nolint:wrapcheck // wrapping it again logged "finalize ranked match: finalize ranked match"
func (m *Manager) recordFinishedMatch(ctx context.Context, res matchResult, rated bool) (map[uuid.UUID]uint32, error) {
	switch {
	case !rated:
		return nil, m.matchRepo.RecordCasualMatch(ctx, res.ref, res.userIDs, res.finalPlaces())
	case res.interrupted:
		return m.matchRepo.FinalizeInterruptedMatch(ctx, res.ref, res.userIDs, res.places, res.leavers)
	default:
		return m.matchRepo.FinalizeRankedMatch(ctx, res.ref, res.userIDs, res.places, res.leavers)
	}
}

func leaverIDs(standings []game.Standing) []uuid.UUID {
	var ids []uuid.UUID
	for _, s := range standings {
		if s.Left {
			ids = append(ids, s.Player.UserID)
		}
	}
	return ids
}

func (m *Manager) StopNewGames() {
	if m == nil {
		return
	}
	m.watchers.Close()
}

func (m *Manager) BeginShutdown() {
	if m == nil {
		return
	}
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
	if m == nil {
		return true
	}
	m.stopRating()
	ctx := context.Background()
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	return m.watchers.Wait(ctx)
}
