package game

import "slices"

func (e *Engine) RemovePlayer(playerID string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	defer e.recoverRulesPanic(nil)
	e.removePlayerLocked(playerID)
}

func (e *Engine) removePlayerLocked(playerID string) {
	seat := e.state.SeatIndex(playerID)
	if e.state.Phase == Finished || seat < 0 {
		return
	}

	leaveHandler := e.leaveHandlerOfLiveTableLocked()
	panicked := e.runOnPlayerLeaveLocked(leaveHandler, playerID)
	e.vacateSeatLocked(seat)
	if panicked {
		e.endGameLocked(nil, EndReasonRulesError)
		return
	}

	outcome := LeaveSettled
	if leaveHandler != nil {
		var err error
		if outcome, err = leaveHandler.AfterPlayerRemoved(e.state, seat); err != nil {
			e.endOnRulesErrorLocked(err, playerID, "leave")
			return
		}
	}
	e.broadcaster.Broadcast(Event{Type: EventPlayerLeft, PlayerID: playerID})
	e.settleAfterLeaveLocked(outcome)
}

func (e *Engine) leaveHandlerOfLiveTableLocked() PlayerLeaveHandler {
	if h, ok := e.state.Rules.(PlayerLeaveHandler); ok && e.state.Phase == Playing {
		return h
	}
	return nil
}

func (e *Engine) runOnPlayerLeaveLocked(h PlayerLeaveHandler, playerID string) (panicked bool) {
	if h == nil {
		return false
	}
	defer func() {
		if r := recover(); r != nil {
			e.logRulesPanic(r)
			panicked = true
		}
	}()
	h.OnPlayerLeave(e.state, playerID)
	return false
}

func (e *Engine) vacateSeatLocked(seat int) {
	leaver := e.state.Players[seat]
	e.state.LeftPlayers = append(e.state.LeftPlayers, leaver)
	e.state.Players = slices.Delete(e.state.Players, seat, seat+1)
	delete(e.clock.held, leaver.ID)
	e.clock.forgetIdling(leaver.ID)
	// Before AfterPlayerRemoved: the poker hook indexes Players by this cursor unguarded.
	e.state.keepTurnOnATakenSeat(seat)
}

func (e *Engine) settleAfterLeaveLocked(outcome LeaveOutcome) {
	if e.state.Phase != Playing {
		return
	}

	switch {
	case len(e.state.Players) == 0:
		e.endGameLocked(nil, EndReasonAbandoned)
	case outcome == LeaveInterruptsMatch:
		e.finishGameLocked(nil, EndReasonInterrupted)
	case e.state.Rules.CheckWinCondition(e.state):
		e.finishGameLocked(nil, EndReasonWin)
	case len(e.state.Players) == 1 && outcome != LeaveKeepsHandOpen:
		e.endGameLocked(e.state.Players[0], EndReasonForfeit)
	default:
		e.settleTurnLocked()
		e.broadcaster.Broadcast(Event{Type: EventTurnAdvanced})
	}
}
