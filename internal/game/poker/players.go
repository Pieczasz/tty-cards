package poker

import "github.com/Pieczasz/tty-cards/internal/game"

func (s *Seat) canAct() bool {
	return !s.Folded && !s.AllIn && s.funded()
}

func (s *Seat) funded() bool {
	return s.Chips > 0
}

func seatedWhere(state *game.State, extra *State, keep func(*Seat) bool) []*game.Player {
	kept := make([]*game.Player, 0, len(state.Players))
	for _, p := range state.Players {
		if keep(extra.Seats[p.ID]) {
			kept = append(kept, p)
		}
	}
	return kept
}

func nextSeatWhere(state *game.State, extra *State, from int, keep func(*Seat) bool) int {
	return game.NextSeat(from, len(state.Players), func(seat int) bool {
		return keep(extra.Seats[state.Players[seat].ID])
	})
}

func fundedPlayers(state *game.State, extra *State) []*game.Player {
	return seatedWhere(state, extra, (*Seat).funded)
}

func nextFundedSeat(state *game.State, extra *State, from int) int {
	return nextSeatWhere(state, extra, from, (*Seat).funded)
}

func playersAbleToAct(state *game.State, extra *State) []*game.Player {
	return seatedWhere(state, extra, (*Seat).canAct)
}

func unfolded(state *game.State, extra *State) []*game.Player {
	return seatedWhere(state, extra, func(seat *Seat) bool { return !seat.Folded })
}

func contenders(state *game.State, extra *State) []*game.Player {
	out := unfolded(state, extra)
	for _, leaver := range state.LeftPlayers {
		if seat := extra.Seats[leaver.ID]; !seat.Folded && seat.AllIn {
			out = append(out, leaver)
		}
	}
	return out
}
