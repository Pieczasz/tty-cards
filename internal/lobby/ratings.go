package lobby

import (
	"maps"
	"sync"

	"github.com/Pieczasz/tty-cards/internal/broadcaster"
	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/game"

	"uuid"
)

// What finished matches wrote for the players connected now, whose own copy dates from the login.
// mu guards byPlayer. No other lock is taken while it is held.
type writtenRatings struct {
	mu       sync.RWMutex
	byPlayer map[string]map[string]db.StoredRating
}

func newWrittenRatings() writtenRatings {
	return writtenRatings{byPlayer: make(map[string]map[string]db.StoredRating)}
}

func (w *writtenRatings) follow(playerID string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.byPlayer[playerID] == nil {
		w.byPlayer[playerID] = make(map[string]db.StoredRating)
	}
}

func (w *writtenRatings) store(slug string, written map[uuid.UUID]db.StoredRating) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for id, rating := range written {
		latest, connected := w.byPlayer[id.String()]
		if connected && rating.MatchesPlayed >= latest[slug].MatchesPlayed {
			latest[slug] = rating
		}
	}
}

func (w *writtenRatings) forget(playerID string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.byPlayer, playerID)
}

func (w *writtenRatings) appliedTo(p *game.Player) *game.Player {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return withRatings(p, w.byPlayer[p.ID])
}

// A copy, never a write through p: snapshots, sessions and browse rows read seated players without a lock.
func withRatings(p *game.Player, ratings map[string]db.StoredRating) *game.Player {
	next := p
	for slug, rating := range ratings {
		if next.Ratings[slug] == rating.Elo {
			continue
		}
		if next == p {
			cp := *p
			cp.Ratings = maps.Clone(p.Ratings)
			if cp.Ratings == nil {
				cp.Ratings = make(map[string]uint32, len(ratings))
			}
			next = &cp
		}
		next.Ratings[slug] = rating.Elo
	}
	return next
}

func (m *Manager) refreshRatings(slug string, written map[uuid.UUID]db.StoredRating) {
	// Stored before the tables are looked up: whoever sits down in between is seated with the new rating.
	m.ratings.store(slug, written)
	for l := range m.tablesSeating(written) {
		if bc := l.refreshRatings(&m.ratings); bc != nil {
			bc.Broadcast(Event{Type: EventPlayersUpdated})
		}
	}
}

func (m *Manager) tablesSeating(written map[uuid.UUID]db.StoredRating) map[*Lobby]struct{} {
	m.mu.RLock()
	defer m.mu.RUnlock()
	tables := make(map[*Lobby]struct{}, len(written))
	for id := range written {
		if l := m.playerLobby[id.String()]; l != nil {
			tables[l] = struct{}{}
		}
	}
	return tables
}

func (l *Lobby) refreshRatings(latest *writtenRatings) *broadcaster.Broadcaster[Event] {
	l.mu.Lock()
	defer l.mu.Unlock()
	changed := false
	refresh := func(p *game.Player) *game.Player {
		next := latest.appliedTo(p)
		changed = changed || next != p
		return next
	}
	l.leader = refresh(l.leader)
	for i, g := range l.guests {
		l.guests[i] = refresh(g)
	}
	if !changed {
		return nil
	}
	return l.broadcaster
}
