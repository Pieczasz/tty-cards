package poker

import (
	"cmp"
	"errors"
	"slices"

	"github.com/Pieczasz/tty-cards/internal/game"
)

func (s *State) owesAction(seat *Seat) bool {
	return seat.canAct() && (!seat.Acted || seat.Bet < s.CurrentBet)
}

func bettingRoundComplete(state *game.State, extra *State) bool {
	if soleActorIsCovered(state, extra) {
		return true
	}
	return len(seatedWhere(state, extra, extra.owesAction)) == 0
}

func soleActorIsCovered(state *game.State, extra *State) bool {
	actors := playersAbleToAct(state, extra)
	if len(actors) != 1 {
		return false
	}
	sole := actors[0].ID
	return largestCallableBet(state, extra, sole) <= extra.Seats[sole].Bet
}

func playersAbleToAct(state *game.State, extra *State) []*game.Player {
	return seatedWhere(state, extra, (*Seat).canAct)
}

func unfolded(state *game.State, extra *State) []*game.Player {
	return seatedWhere(state, extra, func(seat *Seat) bool { return !seat.Folded })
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

func nextToAct(state *game.State, extra *State, from int) int {
	return nextSeatWhere(state, extra, from, extra.owesAction)
}

func firstToActPostflop(state *game.State, extra *State) int {
	return nextSeatWhere(state, extra, extra.DealerIndex, (*Seat).canAct)
}

func settleAndAdvance(state *game.State, extra *State) error {
	extra.closeBettingRound()
	dealt, err := advanceStreet(state, extra)
	if err != nil {
		return err
	}
	if !dealt {
		return runShowdown(state, extra)
	}
	if len(playersAbleToAct(state, extra)) < MinPlayers {
		return runOutBoard(state, extra)
	}
	return nil
}

func (s *State) closeBettingRound() {
	for _, seat := range s.Seats {
		seat.Bet = 0
		seat.Acted = false
		seat.LastBetLevel = 0
	}
	s.CurrentBet = 0
	s.MinRaise = s.BigBlind
}

func advanceStreet(state *game.State, extra *State) (dealt bool, err error) {
	var next Phase
	var cards int
	switch extra.Phase {
	case PhasePreFlop:
		next, cards = PhaseFlop, flopCards
	case PhaseFlop:
		next, cards = PhaseTurn, 1
	case PhaseTurn:
		next, cards = PhaseRiver, 1
	case PhaseUnknown, PhaseRiver, PhaseShowdown:
		return false, nil
	}
	if err := dealCommunity(state, extra, cards); err != nil {
		return false, err
	}
	extra.Phase = next
	return true, nil
}

func dealCommunity(state *game.State, extra *State, n int) error {
	if _, ok := state.Deck.Draw(); !ok {
		state.Logger().Error("poker deck empty during burn", "phase", extra.Phase.String(), "hand", extra.HandNumber)
		return errors.New("deck empty during burn")
	}
	for range n {
		c, ok := state.Deck.Draw()
		if !ok {
			state.Logger().Error("poker deck empty during community deal",
				"phase", extra.Phase.String(), "hand", extra.HandNumber, "want", n)
			return errors.New("deck empty during community deal")
		}
		extra.Table = append(extra.Table, c)
	}
	return nil
}

func runOutBoard(state *game.State, extra *State) error {
	for {
		dealt, err := advanceStreet(state, extra)
		if err != nil {
			return err
		}
		if !dealt {
			return runShowdown(state, extra)
		}
	}
}

func runShowdown(state *game.State, extra *State) error {
	extra.Phase = PhaseShowdown
	extra.ReachedShowdown = true
	live := contenders(state, extra)
	scores := handScores(extra, live)
	refundUncalled(extra)
	extra.Pots = buildSidePots(extra, live)
	extra.Winners = awardPots(state, extra, live, scores)
	return nil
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
		seat := slices.IndexFunc(live, func(p *game.Player) bool { return p.ID == id })
		if !slices.Contains(winners, live[seat]) {
			winners = append(winners, live[seat])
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

func handScores(extra *State, players []*game.Player) map[string]int {
	scores := make(map[string]int, len(players))
	for _, p := range players {
		scores[p.ID] = evaluateHand(slices.Concat(p.Cards, extra.Table))
	}
	return scores
}

func awardUncontested(extra *State, winner *game.Player) {
	refundUncalled(extra)
	extra.Seats[winner.ID].Chips += extra.Pool
	extra.Pool = 0
	extra.Pots = nil
}

func chipsInPlay(extra *State) uint {
	total := extra.Pool
	for _, seat := range extra.Seats {
		total += seat.Chips
	}
	return total
}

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
	slices.SortFunc(players, func(a, b *game.Player) int {
		return cmp.Or(level(a, b), cmp.Compare(a.ID, b.ID))
	})
	out := make([]game.Standing, len(players))
	for i, p := range players {
		out[i] = game.Standing{Player: p, Place: first + i}
		if i > 0 && level(players[i-1], p) == 0 {
			out[i].Place = out[i-1].Place
		}
	}
	return out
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
