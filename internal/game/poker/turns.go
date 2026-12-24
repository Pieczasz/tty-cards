package poker

import "github.com/Pieczasz/tty-cards/internal/game"

// Every deal, bet and leave ends here with one seat put on turn: the next to act, the first to act
// on a new street or, from finishHand, the one that deals the next hand.
func continueHand(state *game.State, extra *State, lastActor int) error {
	if live := contenders(state, extra); len(live) == 1 {
		awardUncontested(extra, live[0])
		return finishHand(state, extra)
	}
	if bettingRoundComplete(state, extra) {
		return playNextStreet(state, extra)
	}
	state.SetTurn(nextToAct(state, extra, lastActor))
	return nil
}

func playNextStreet(state *game.State, extra *State) error {
	if err := dealNextStreets(state, extra); err != nil {
		return err
	}
	if extra.HandComplete() {
		return finishHand(state, extra)
	}
	state.SetTurn(firstToActPostflop(state, extra))
	return nil
}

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

func nextToAct(state *game.State, extra *State, from int) int {
	return nextSeatWhere(state, extra, from, extra.owesAction)
}

func firstToActPostflop(state *game.State, extra *State) int {
	return nextSeatWhere(state, extra, extra.DealerIndex, (*Seat).canAct)
}
