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

func (m *Manager) finalizeFinishedGame(req finalizeRequest, engine *game.Engine, reason game.EndReason) {
	if m.matchRepo == nil {
		return
	}
	if req.game.Slug == "" {
		slog.ErrorContext(m.appCtx, "finished match dropped; the lobby recorded no game",
			"lobby", req.lobbyCode, "ranked", req.isRanked)
		observability.MatchFinalize(m.appCtx, "dropped", req.isRanked)
		return
	}
	// Detached from the app context: a match ending during the drain must still be written.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(m.appCtx), finalizeTimeout)
	defer cancel()
	m.persistFinishedMatch(ctx, engine, reason, req)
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

func (m *Manager) persistFinishedMatch(
	ctx context.Context, engine *game.Engine, reason game.EndReason, req finalizeRequest,
) {
	res, ok := resultToRecord(ctx, engine.Standings(), reason, req)
	if !ok {
		observability.MatchFinalize(ctx, "dropped", req.isRanked)
		return
	}
	rated := m.isRated(ctx, reason, req)
	written, err := m.recordFinishedMatch(ctx, res, rated)
	if err != nil {
		slog.ErrorContext(ctx, "record finished match",
			"error", err, "lobby", req.lobbyCode, "game", req.game.Slug, "ranked", rated)
		observability.MatchFinalize(ctx, "error", req.isRanked)
		return
	}
	observability.MatchFinalize(ctx, "ok", req.isRanked)
	m.refreshRatings(req.game.Slug, written)
}

func resultToRecord(
	ctx context.Context, standings []game.Standing, reason game.EndReason, req finalizeRequest,
) (matchResult, bool) {
	if len(standings) == 0 {
		slog.WarnContext(ctx, "finished match had no standings; nothing recorded",
			"lobby", req.lobbyCode, "game", req.game.Slug, "ranked", req.isRanked, "reason", reason.String())
		return matchResult{}, false
	}
	res := matchResult{ref: req.game, interrupted: reason == game.EndReasonInterrupted}
	for i, s := range standings {
		if s.Player == nil || s.Player.UserID == uuid.Nil() {
			slog.ErrorContext(ctx, "standing player has no database user; match not recorded",
				"lobby", req.lobbyCode, "game", req.game.Slug, "ranked", req.isRanked, "player_index", i)
			return matchResult{}, false
		}
		res.userIDs = append(res.userIDs, s.Player.UserID)
		res.places = append(res.places, s.Place)
	}
	res.leavers = leaverIDs(standings)
	return res, true
}

func (m *Manager) isRated(ctx context.Context, reason game.EndReason, req finalizeRequest) bool {
	if !req.isRanked {
		return false
	}
	why := unratedReason(reason, m.shuttingDown.Load())
	if why != "" {
		slog.WarnContext(ctx, why, "lobby", req.lobbyCode, "game", req.game.Slug)
	}
	return why == ""
}

func (m *Manager) refreshRatings(slug string, written map[uuid.UUID]uint32) {
	if len(written) == 0 {
		return
	}
	m.mu.Lock()
	var changed []*broadcaster.Broadcaster[Event]
	for l := range m.storeWrittenLocked(slug, written) {
		if bc := l.refreshRatings(m.written); bc != nil {
			changed = append(changed, bc)
		}
	}
	m.mu.Unlock()

	for _, bc := range changed {
		bc.Broadcast(Event{Type: EventPlayersUpdated})
	}
}

func (m *Manager) storeWrittenLocked(slug string, written map[uuid.UUID]uint32) (tables map[*Lobby]struct{}) {
	tables = make(map[*Lobby]struct{}, len(written))
	for id, rating := range written {
		key := id.String()
		if m.written[key] == nil {
			m.written[key] = make(map[string]uint32, 1)
		}
		m.written[key][slug] = rating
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
	m.StopNewGames()
	m.shuttingDown.Store(true)
	m.mu.Lock()
	held := m.heldSeatsLocked(nil)
	m.mu.Unlock()
	for id := range held {
		m.LeaveLobby(&game.Player{ID: id})
	}
}

func (m *Manager) WaitForFinalizers(timeout time.Duration) bool {
	if m == nil {
		return true
	}
	m.watchers.Close()
	m.shuttingDown.Store(true)
	ctx := context.Background()
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	return m.watchers.Wait(ctx)
}
