package poker

import (
	"errors"
	"fmt"

	"github.com/Pieczasz/tty-cards/internal/game"
)

func (s *Seat) canAct() bool {
	return !s.Folded && !s.AllIn && s.funded()
}

func (s *Seat) funded() bool {
	return s.Chips > 0
}

func checkBettingReopened(extra *State, seat *Seat) error {
	if seat.Acted && extra.CurrentBet-seat.LastBetLevel < extra.MinRaise {
		return errors.New("betting is not reopened, you may only call or fold")
	}
	return nil
}

func validateRaiseTo(state *game.State, extra *State, playerID string, amount uint) error {
	seat := extra.Seats[playerID]
	if err := checkBettingReopened(extra, seat); err != nil {
		return err
	}
	if amount <= extra.CurrentBet {
		return errors.New("raise must be above current bet")
	}
	if callable := largestCallableBet(state, extra, playerID); amount > callable {
		return fmt.Errorf("no opponent can call more than %d", callable)
	}
	if amount-seat.Bet > seat.Chips {
		return errors.New("not enough chips")
	}
	if lo, _ := raiseRange(state, extra, playerID); amount < lo {
		return fmt.Errorf("minimum raise is %d", lo-extra.CurrentBet)
	}
	return nil
}

func raiseRange(state *game.State, extra *State, playerID string) (lo, hi uint) {
	seat := extra.Seats[playerID]
	hi = min(seat.Bet+seat.Chips, largestCallableBet(state, extra, playerID))
	return min(extra.CurrentBet+extra.MinRaise, hi), hi
}

func RaiseBounds(state *game.State, playerID string) (lo, hi uint, ok bool) {
	extra, seat := seatAbleToAct(state, playerID)
	if seat == nil || checkBettingReopened(extra, seat) != nil {
		return 0, 0, false
	}
	lo, hi = raiseRange(state, extra, playerID)
	if hi <= extra.CurrentBet {
		return 0, 0, false
	}
	return lo, hi, true
}

func AllInOK(state *game.State, playerID string) bool {
	extra, seat := seatAbleToAct(state, playerID)
	return seat != nil && validateAllIn(extra, seat) == nil
}

func seatAbleToAct(state *game.State, playerID string) (*State, *Seat) {
	extra, isPoker := state.Extra.(*State)
	if !isPoker || extra.HandComplete() {
		return nil, nil
	}
	if seat := extra.Seats[playerID]; seat != nil && seat.canAct() {
		return extra, seat
	}
	return nil, nil
}

func validateAllIn(extra *State, seat *Seat) error {
	if !seat.funded() {
		return errors.New("no chips to go all-in")
	}
	shoveIsARaise := seat.Bet+seat.Chips > extra.CurrentBet
	if shoveIsARaise {
		return checkBettingReopened(extra, seat)
	}
	return nil
}

func largestCallableBet(state *game.State, extra *State, bettorID string) uint {
	var largest uint
	for _, opponent := range contenders(state, extra) {
		if opponent.ID == bettorID {
			continue
		}
		seat := extra.Seats[opponent.ID]
		largest = max(largest, seat.Bet+seat.Chips)
	}
	return largest
}

func (s *State) commitTo(seat *Seat, streetTotal uint) {
	if streetTotal < seat.Bet {
		return
	}
	additional := min(streetTotal-seat.Bet, seat.Chips)
	seat.Chips -= additional
	seat.Bet += additional
	seat.Contributed += additional
	s.Pool += additional
	if !seat.funded() {
		seat.AllIn = true
	}
}

func applyBetIncrease(state *game.State, extra *State, raiserID string, newBet uint) {
	if newBet <= extra.CurrentBet {
		return
	}
	raiseSize := newBet - extra.CurrentBet
	isFullRaise := raiseSize >= extra.MinRaise
	extra.CurrentBet = newBet
	if isFullRaise {
		extra.MinRaise = raiseSize
		reopenBettingForEveryoneBut(state, extra, raiserID)
	}
}

func reopenBettingForEveryoneBut(state *game.State, extra *State, raiserID string) {
	for _, p := range state.Players {
		seat := extra.Seats[p.ID]
		if p.ID == raiserID || seat.Folded || seat.AllIn {
			continue
		}
		seat.Acted = false
	}
}

func resolveAfterChange(state *game.State, extra *State, from int) error {
	live := contenders(state, extra)
	if len(live) == 1 {
		awardUncontested(extra, live[0])
		extra.Winners = live
		return finishHand(state, extra)
	}
	if !bettingRoundComplete(state, extra) {
		state.SetTurn(nextToAct(state, extra, from))
		return nil
	}
	if err := settleAndAdvance(state, extra); err != nil {
		return err
	}
	if extra.HandComplete() {
		return finishHand(state, extra)
	}
	state.SetTurn(firstToActPostflop(state, extra))
	return nil
}
