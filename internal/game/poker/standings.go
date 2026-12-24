package poker

import (
	"cmp"
	"slices"

	"github.com/Pieczasz/tty-cards/internal/game"
)

func rankPlayers(state *game.State, extra *State) []game.Standing {
	level := stackThenSurvival(extra)
	playedOut, forfeited := splitLeavers(state.LeftPlayers, extra)
	ranked := placeByResult(slices.Concat(state.Players, playedOut), level, 1)
	ranked = append(ranked, placeByResult(forfeited, level, len(ranked)+1)...)
	for i, s := range ranked {
		ranked[i].PlayedOut = slices.Contains(playedOut, s.Player)
	}
	return ranked
}

func splitLeavers(leavers []*game.Player, extra *State) (playedOut, forfeited []*game.Player) {
	for _, p := range leavers {
		if extra.seatOrZero(p.ID).PlayedOut {
			playedOut = append(playedOut, p)
		} else {
			forfeited = append(forfeited, p)
		}
	}
	return playedOut, forfeited
}

func placeByResult(players []*game.Player, level func(a, b *game.Player) int, first int) []game.Standing {
	slices.SortFunc(players, func(a, b *game.Player) int { return cmp.Compare(a.ID, b.ID) })
	return game.RankFrom(first, players, level)
}

func stackThenSurvival(extra *State) func(a, b *game.Player) int {
	return func(a, b *game.Player) int {
		sa, sb := extra.Seats[a.ID], extra.Seats[b.ID]
		return cmp.Or(
			cmp.Compare(sb.Chips, sa.Chips),
			cmp.Compare(sb.BustedAtHand, sa.BustedAtHand),
		)
	}
}
