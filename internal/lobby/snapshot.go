package lobby

import "github.com/Pieczasz/tty-cards/internal/game"

type SeatView struct {
	Player *game.Player
	Elo    uint32
	Ready  bool
}

type Snapshot struct {
	Code           string
	Slug           string
	GameName       string
	GameMinPlayers int
	GameMaxPlayers int
	Limit          int
	Private        bool
	Ranked         bool
	InGame         bool
	Leader         SeatView
	Guests         []SeatView
}

func (l *Lobby) Snapshot() Snapshot {
	l.mu.RLock()
	defer l.mu.RUnlock()

	guests := make([]SeatView, len(l.guests))
	for i, g := range l.guests {
		guests[i] = l.seatViewLocked(g)
	}
	return Snapshot{
		Code:           l.code,
		Slug:           l.game.Slug,
		GameName:       l.game.Name,
		GameMinPlayers: l.game.MinPlayers,
		GameMaxPlayers: l.game.MaxPlayers,
		Limit:          l.options.maxPlayers,
		Private:        l.options.isPrivate,
		Ranked:         l.options.isRanked,
		InGame:         l.state == inGame,
		Leader:         l.seatViewLocked(l.leader),
		Guests:         guests,
	}
}

func (l *Lobby) seatViewLocked(p *game.Player) SeatView {
	return SeatView{Player: p, Elo: ratingFor(p.Ratings, l.game.Slug), Ready: l.ready[p.ID]}
}

func (s Snapshot) Players() int { return 1 + len(s.Guests) }

func (s Snapshot) IsLeader(p *game.Player) bool { return s.Leader.Player.Equal(p) }

func (s Snapshot) SeatOf(p *game.Player) (SeatView, bool) {
	if s.IsLeader(p) {
		return s.Leader, true
	}
	for _, g := range s.Guests {
		if g.Player.Equal(p) {
			return g, true
		}
	}
	return SeatView{}, false
}
