package game

import (
	"errors"
	"time"
)

func (s *State) SetTurn(seat int) {
	s.CurrentTurn = seat
	s.OverrideTurn(seat)
}

func (s *State) OverrideTurn(seat int) {
	s.OverrideNextTurn = &seat
}

func (s *State) ContinueTurn() {
	s.OverrideTurn(s.CurrentTurn)
	s.continuesTurn = true
}

func (s *State) takeContinuesTurn() bool {
	continues := s.continuesTurn
	s.continuesTurn = false
	return continues
}

func SeatAt(i, n int) int {
	if n <= 0 {
		return 0
	}
	return ((i % n) + n) % n
}

func NextSeat(from, n int, ok func(seat int) bool) int {
	for step := 1; step <= n; step++ {
		if seat := SeatAt(from+step, n); ok(seat) {
			return seat
		}
	}
	return -1
}

var (
	errHandInPlay = errors.New("the hand is still being played")
	errMatchOver  = errors.New("the match is over")
)

const NextHandTurnDuration = time.Minute

func ValidateNextHand(handOver, matchOver bool) error {
	if !handOver {
		return errHandInPlay
	}
	if matchOver {
		return errMatchOver
	}
	return nil
}
