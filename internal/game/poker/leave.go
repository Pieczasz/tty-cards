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

func (r *Rules) AfterPlayerRemoved(state *game.State, removedIndex int) game.LeaveOutcome {
	extra := game.ExtraOf[State](state)
	seated := len(state.Players)
	if seated == 0 {
		payAllInLeavers(state, extra)
		return game.LeaveSettled
	}
	extra.moveSeatMarkers(removedIndex, seated)
	if extra.HandComplete() {
		panicToEndTheTable(finishHand(state, extra))
		return game.LeaveSettled
	}

	seatBeforeTheCursor := game.SeatAt(state.CurrentTurn-1, seated)
	panicToEndTheTable(resolveAfterChange(state, extra, seatBeforeTheCursor))
	if extra.HandComplete() {
		return game.LeaveSettled
	}
	return game.LeaveKeepsHandOpen
}

func payAllInLeavers(state *game.State, extra *State) {
	if len(contenders(state, extra)) > 0 && !extra.HandComplete() {
		panicToEndTheTable(resolveAfterChange(state, extra, 0))
	}
}

func panicToEndTheTable(err error) {
	if err != nil {
		panic(err)
	}
}

func (s *State) moveSeatMarkers(removed, seatedAfter int) {
	s.DealerIndex = adjustSeatIndex(s.DealerIndex, removed, seatedAfter)
	s.SBIndex = adjustSeatIndex(s.SBIndex, removed, seatedAfter)
	s.BBIndex = adjustSeatIndex(s.BBIndex, removed, seatedAfter)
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
