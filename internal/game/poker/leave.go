package poker

import (
	"github.com/Pieczasz/tty-cards/internal/game"
)

func (r *Rules) OnPlayerLeave(state *game.State, playerID string) {
	extra := game.ExtraOf[State](state)
	seat := extra.Seats[playerID]
	if seat == nil {
		return
	}
	seat.LeftAtHand = extra.HandNumber
	seat.PlayedOut = seat.BustedAtHand > 0
	if extra.HandComplete() || seat.AllIn {
		return
	}
	seat.Folded = true
	seat.Acted = true
}

func (r *Rules) AfterPlayerRemoved(state *game.State, removedIndex int) (game.LeaveOutcome, error) {
	extra := game.ExtraOf[State](state)
	seated := len(state.Players)
	if seated == 0 {
		return game.LeaveSettled, payAllInLeavers(state, extra)
	}
	extra.DealerIndex = adjustSeatIndex(extra.DealerIndex, removedIndex, seated)
	if extra.HandComplete() {
		return game.LeaveSettled, finishHand(state, extra)
	}

	seatBeforeTheCursor := game.SeatAt(state.CurrentTurn-1, seated)
	if err := resolveAfterChange(state, extra, seatBeforeTheCursor); err != nil {
		return game.LeaveSettled, err
	}
	if extra.HandComplete() {
		return game.LeaveSettled, nil
	}
	return game.LeaveKeepsHandOpen, nil
}

func payAllInLeavers(state *game.State, extra *State) error {
	if len(contenders(state, extra)) == 0 || extra.HandComplete() {
		return nil
	}
	return resolveAfterChange(state, extra, 0)
}

func adjustSeatIndex(seat, removed, nAfter int) int {
	switch {
	case seat > removed:
		seat--
	case seat == removed:
		seat = game.SeatAt(removed-1, nAfter)
	}
	return min(max(seat, 0), nAfter-1)
}
