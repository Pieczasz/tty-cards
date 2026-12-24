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
	scores := handScores(extra, live)
	refundUncalled(extra)
	extra.Pots = buildSidePots(extra, live)
	extra.Winners = awardPots(state, extra, live, scores)
}

func awardUncontested(extra *State, winner *game.Player) {
	refundUncalled(extra)
	extra.Seats[winner.ID].Chips += extra.Pool
	extra.Pool = 0
	extra.Pots = nil
	extra.Winners = []*game.Player{winner}
}

func refundUncalled(extra *State) {
	var topSeat *Seat
	var top, second uint
	for _, seat := range extra.Seats {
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
	extra.Pool -= uncalled
}

func handScores(extra *State, players []*game.Player) map[string]int {
	scores := make(map[string]int, len(players))
	for _, p := range players {
		scores[p.ID] = evaluateHand(slices.Concat(p.Cards, extra.Table))
	}
	return scores
}

func buildSidePots(extra *State, live []*game.Player) []Pot {
	var pots []Pot
	var floor uint
	for _, ceiling := range contributionLevels(extra) {
		pots = addLayer(pots, potLayer(extra, live, floor, ceiling))
		floor = ceiling
	}
	return pots
}

func contributionLevels(extra *State) []uint {
	levels := make([]uint, 0, len(extra.Seats))
	for _, seat := range extra.Seats {
		if seat.Contributed > 0 {
			levels = append(levels, seat.Contributed)
		}
	}
	slices.Sort(levels)
	return slices.Compact(levels)
}

func potLayer(extra *State, live []*game.Player, floor, ceiling uint) Pot {
	var layer Pot
	for _, seat := range extra.Seats {
		if seat.Contributed >= ceiling {
			layer.Amount += ceiling - floor
		}
	}
	for _, p := range live {
		if extra.Seats[p.ID].Contributed >= ceiling {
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
		splitEvenly(extra, potWinners, pot.Amount)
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

func splitEvenly(extra *State, ids []string, amount uint) {
	share := amount / uint(len(ids))
	oddChips := amount % uint(len(ids))
	for i, id := range ids {
		extra.Seats[id].Chips += share
		if uint(i) < oddChips {
			extra.Seats[id].Chips++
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
