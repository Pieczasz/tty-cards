package poker

import (
	"cmp"
	"slices"

	"github.com/Pieczasz/tty-cards/internal/game"
)

func rankPlayers(state *game.State, extra *State) []game.Placement {
	playedOut, forfeited := extra.splitLeavers(state.LeftPlayers)
	ranked := extra.placeFrom(1, slices.Concat(state.Players, playedOut))
	ranked = append(ranked, extra.placeFrom(len(ranked)+1, forfeited)...)
	for i, s := range ranked {
		ranked[i].PlayedOut = slices.Contains(playedOut, s.Player)
	}
	return ranked
}

func (s *State) splitLeavers(leavers []*game.Player) (playedOut, forfeited []*game.Player) {
	for _, p := range leavers {
		if s.seatOrZero(p.ID).PlayedOut {
			playedOut = append(playedOut, p)
		} else {
			forfeited = append(forfeited, p)
		}
	}
	return playedOut, forfeited
}

func (s *State) placeFrom(first int, players []*game.Player) []game.Placement {
	slices.SortFunc(players, func(a, b *game.Player) int { return cmp.Compare(a.ID, b.ID) })
	return game.RankFrom(first, players, s.byStackThenSurvival)
}

func (s *State) byStackThenSurvival(a, b *game.Player) int {
	seatA, seatB := s.Seats[a.ID], s.Seats[b.ID]
	return cmp.Or(
		cmp.Compare(seatB.Chips, seatA.Chips),
		cmp.Compare(seatB.BustedAtHand, seatA.BustedAtHand),
	)
}
