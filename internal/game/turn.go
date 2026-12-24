package game

// A rules hook names who acts next, and the engine moves the cursor there once the hook returns:
//   - SetTurn: this seat, and the rest of the hook already sees it on turn.
//   - OverrideTurn: this seat, while the rest of the hook still sees the one that just moved.
//   - ContinueTurn: the same seat goes on with the same turn, on the same clock.
//
// A hook that names nobody leaves it to the engine: the next seat after a move, and after a
// leave the seat on turn, or the one after the leaver.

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

func (e *Engine) advanceTurnLocked() {
	if e.state.OverrideNextTurn == nil {
		e.state.CurrentTurn++
	}
	e.settleTurnLocked()
}

func (e *Engine) settleTurnLocked() {
	if e.state.OverrideNextTurn != nil {
		e.state.CurrentTurn = *e.state.OverrideNextTurn
		e.state.OverrideNextTurn = nil
	}
	e.state.clampTurn()
	e.armTurnTimerLocked()
}

func (s *State) keepTurnOnATakenSeat(removedSeat int) {
	if s.CurrentTurn > removedSeat {
		s.CurrentTurn--
	}
	s.clampTurn()
}

func (s *State) clampTurn() {
	s.CurrentTurn = SeatAt(s.CurrentTurn, len(s.Players))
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
