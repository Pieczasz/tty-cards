package lobby

import (
	"maps"

	"github.com/Pieczasz/tty-cards/internal/broadcaster"
	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/game"
)

func NewPlayer(u *db.User) *game.Player {
	if u == nil {
		return nil
	}
	ratings := make(map[string]uint32, len(u.Rankings))
	for _, r := range u.Rankings {
		if r.Game.Slug != "" {
			ratings[r.Game.Slug] = r.Elo
		}
	}
	return &game.Player{
		ID:      u.ID.String(),
		UserID:  u.ID,
		Name:    u.Username,
		Ratings: ratings,
	}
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

func (l *Lobby) refreshRatings(written map[string]map[string]db.StoredRating) *broadcaster.Broadcaster[Event] {
	l.mu.Lock()
	defer l.mu.Unlock()
	changed := false
	refresh := func(p *game.Player) *game.Player {
		next := withRatings(p, written[p.ID])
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
