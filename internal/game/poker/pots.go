package poker

import (
	"cmp"
	"slices"

	"github.com/Pieczasz/tty-cards/internal/game"
)

func runShowdown(state *game.State, extra *State) {
	extra.Phase = PhaseShowdown
	extra.ReachedShowdown = true
	live := contenders(state, extra)
	scores := extra.handScores(live)
	extra.refundUncalled()
	extra.Pots = extra.buildSidePots(live)
	extra.Winners = awardPots(state, extra, live, scores)
}

func (s *State) awardUncontested(winner *game.Player) {
	s.refundUncalled()
	s.Seats[winner.ID].Chips += s.Pool
	s.Pool = 0
	s.Pots = nil
	s.Winners = []*game.Player{winner}
}

func (s *State) refundUncalled() {
	var topSeat *Seat
	var top, second uint
	for _, seat := range s.Seats {
		switch {
		case seat.Contributed > top:
			topSeat, top, second = seat, seat.Contributed, top
		case seat.Contributed > second:
			second = seat.Contributed
		}
	}
	uncalled := top - second
	if uncalled == 0 || topSeat.Folded {
		return
	}
	topSeat.Contributed = second
	topSeat.Chips += uncalled
	s.Pool -= uncalled
}

func (s *State) handScores(players []*game.Player) map[string]int {
	scores := make(map[string]int, len(players))
	for _, p := range players {
		scores[p.ID] = evaluateHand(slices.Concat(p.Cards, s.Table))
	}
	return scores
}

func (s *State) buildSidePots(live []*game.Player) []Pot {
	var pots []Pot
	var floor uint
	for _, ceiling := range s.contributionLevels() {
		pots = addLayer(pots, s.potLayer(live, floor, ceiling))
		floor = ceiling
	}
	return pots
}

func (s *State) contributionLevels() []uint {
	levels := make([]uint, 0, len(s.Seats))
	for _, seat := range s.Seats {
		if seat.Contributed > 0 {
			levels = append(levels, seat.Contributed)
		}
	}
	slices.Sort(levels)
	return slices.Compact(levels)
}

func (s *State) potLayer(live []*game.Player, floor, ceiling uint) Pot {
	var layer Pot
	for _, seat := range s.Seats {
		if seat.Contributed >= ceiling {
			layer.Amount += ceiling - floor
		}
	}
	for _, p := range live {
		if s.Seats[p.ID].Contributed >= ceiling {
			layer.Eligible = append(layer.Eligible, p.ID)
		}
	}
	slices.Sort(layer.Eligible)
	return layer
}

func addLayer(pots []Pot, layer Pot) []Pot {
	if below := len(pots) - 1; below >= 0 && contestedByTheSamePlayers(pots[below], layer) {
		pots[below].Amount += layer.Amount
		return pots
	}
	return append(pots, layer)
}

func contestedByTheSamePlayers(pot, layerAbove Pot) bool {
	isDeadMoney := len(layerAbove.Eligible) == 0
	return isDeadMoney || slices.Equal(pot.Eligible, layerAbove.Eligible)
}

func awardPots(state *game.State, extra *State, live []*game.Player, scores map[string]int) []*game.Player {
	oddChipFirst := oddChipOrder(state, extra)
	var winners []*game.Player
	for _, pot := range extra.Pots {
		potWinners := holdersOfTheBestHand(pot.Eligible, scores)
		slices.SortFunc(potWinners, oddChipFirst)
		extra.splitEvenly(potWinners, pot.Amount)
		extra.PotWinners = append(extra.PotWinners, potWinners)
		extra.Pool -= pot.Amount
		winners = appendNewWinners(winners, live, potWinners)
	}
	return winners
}

func holdersOfTheBestHand(eligible []string, scores map[string]int) []string {
	byScore := func(a, b string) int { return cmp.Compare(scores[a], scores[b]) }
	best := scores[slices.MaxFunc(eligible, byScore)]
	return slices.DeleteFunc(slices.Clone(eligible), func(id string) bool { return scores[id] < best })
}

func (s *State) splitEvenly(ids []string, amount uint) {
	share := amount / uint(len(ids))
	oddChips := amount % uint(len(ids))
	for i, id := range ids {
		s.Seats[id].Chips += share
		if uint(i) < oddChips {
			s.Seats[id].Chips++
		}
	}
}

func appendNewWinners(winners, live []*game.Player, ids []string) []*game.Player {
	for _, id := range ids {
		if winner := playerByID(live, id); !slices.Contains(winners, winner) {
			winners = append(winners, winner)
		}
	}
	return winners
}

func oddChipOrder(state *game.State, extra *State) func(a, b string) int {
	seated := len(state.Players)
	leftOfButton := make(map[string]int, seated)
	for i, p := range state.Players {
		leftOfButton[p.ID] = game.SeatAt(i-extra.DealerIndex-1, seated)
	}
	position := func(id string) int {
		if seatsLeft, isSeated := leftOfButton[id]; isSeated {
			return seatsLeft
		}
		return seated
	}
	return func(a, b string) int {
		return cmp.Or(cmp.Compare(position(a), position(b)), cmp.Compare(a, b))
	}
}
