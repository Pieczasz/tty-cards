package game

import (
	"runtime/debug"
	"time"
)

const (
	DefaultTurnTimeout = 30 * time.Second
	MaxMissedTurns     = 3
	minTurnRemaining   = 10 * time.Second
)

func (e *Engine) armTurnTimerLocked() {
	previous := e.clock
	e.stopTurnTimerLocked()
	if !e.clockRunsLocked() {
		return
	}

	e.clock.length, e.clock.playerID = e.turnLengthLocked(), e.currentPlayerIDLocked()
	wait := e.clock.length
	if e.clock.carriesOnTheTurnOf(previous) {
		wait = max(time.Until(previous.deadline), min(minTurnRemaining, wait))
	} else {
		e.clock.missCharged = false
	}

	generation := e.clock.generation
	e.clock.deadline = time.Now().Add(wait)
	e.clock.timer = time.AfterFunc(wait, func() { e.onTurnTimeout(generation) })
}

func (e *Engine) clockRunsLocked() bool {
	return !e.closed && e.clock.defaultLength > 0 && e.state.Phase == Playing && len(e.state.Players) > 0
}

func (e *Engine) turnLengthLocked() time.Duration {
	if h, ok := e.state.Rules.(TurnDurationHandler); ok {
		if override := h.TurnDuration(e.state); override > 0 {
			return override
		}
	}
	return e.clock.defaultLength
}

func (c *turnClock) carriesOnTheTurnOf(previous turnClock) bool {
	return !previous.deadline.IsZero() && c.playerID == previous.playerID && c.length == previous.length
}

func (c *turnClock) endTurn() {
	c.deadline = time.Time{}
}

func (c *turnClock) chargeMissOncePerTurn(playerID string) {
	if c.missCharged || c.held[playerID] {
		return
	}
	c.missed[playerID]++
	c.missCharged = true
}

// One hold for each move made: reconnecting over and over would keep a seat for good without playing.
func (c *turnClock) hold(playerID string) {
	if !c.idleSinceHold[playerID] {
		c.held[playerID] = true
	}
}

func (c *turnClock) release(playerID string) {
	if !c.held[playerID] {
		return
	}
	delete(c.held, playerID)
	delete(c.missed, playerID)
	c.idleSinceHold[playerID] = true
}

func (c *turnClock) forgetIdling(playerID string) {
	delete(c.missed, playerID)
	delete(c.idleSinceHold, playerID)
}

func (c *turnClock) makeTurnChargeableAgain() {
	c.missCharged = false
}

func (e *Engine) stopTurnTimerLocked() {
	e.clock.generation++
	if e.clock.timer != nil {
		e.clock.timer.Stop()
		e.clock.timer = nil
	}
	e.clock.deadline = time.Time{}
}

func (e *Engine) onTurnTimeout(generation uint64) {
	idle := e.expireTurn(generation)
	if idle == "" || e.onIdleRemoved == nil {
		return
	}
	// Called with the engine lock released: the hook takes locks that order before Engine.mu.
	defer e.logIdleHookPanic(idle)
	e.onIdleRemoved(idle)
}

func (e *Engine) logIdleHookPanic(playerID string) {
	if r := recover(); r != nil {
		e.state.Logger().Error("idle-removal hook panicked",
			"panic", r, "player_id", playerID, "stack", string(debug.Stack()))
	}
}

func (e *Engine) expireTurn(generation uint64) (idle string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	defer e.recoverRulesPanic(nil)

	current := e.currentPlayerLocked()
	if e.timerIsStaleLocked(generation) || current == nil {
		return ""
	}
	e.clock.chargeMissOncePerTurn(current.ID)
	if e.clock.missed[current.ID] >= MaxMissedTurns {
		e.takeIdleSeatLocked(current.ID)
		return current.ID
	}
	if e.autoPlayLocked(current) {
		return current.ID
	}
	return ""
}

func (e *Engine) timerIsStaleLocked(generation uint64) bool {
	return generation != e.clock.generation || e.state.Phase != Playing
}

func (e *Engine) autoPlayLocked(current *Player) (removed bool) {
	safe := e.state.Rules.TimeoutAction(e.state)
	if safe == nil {
		e.takeSeatWithNoSafeMoveLocked(current.ID)
		return true
	}
	e.broadcaster.Broadcast(Event{Type: EventTurnTimedOut, PlayerID: current.ID})

	if err := e.state.Rules.ValidateAction(e.state, safe); err != nil {
		e.state.Logger().Warn("auto-play for an expired turn was refused",
			"error", err, "player_id", current.ID, "action", safe.Name())
		e.clock.makeTurnChargeableAgain()
		e.armTurnTimerLocked()
		return false
	}
	_ = e.applyActionLocked(current, safe)
	return false
}

func (e *Engine) takeSeatWithNoSafeMoveLocked(playerID string) {
	e.state.Logger().Warn("rules returned no safe timeout move; taking the seat", "player_id", playerID)
	e.takeIdleSeatLocked(playerID)
}

func (e *Engine) takeIdleSeatLocked(playerID string) {
	e.state.Logger().Info("removing idle player",
		"player_id", playerID, "missed_turns", e.clock.missed[playerID])
	e.broadcaster.Broadcast(Event{Type: EventPlayerIdle, PlayerID: playerID})
	e.removePlayerLocked(playerID)
}

// Must be deferred directly under the lock: recover returns nil when called any deeper.
func (e *Engine) recoverRulesPanic(err *error) {
	r := recover()
	if r == nil {
		return
	}
	e.logRulesPanic(r)
	e.endGameLocked(nil, EndReasonRulesError)
	if err != nil {
		*err = errRulesPanicked
	}
}

// Called from the deferred recover itself: once that returns, the stack no longer shows the rules' frames.
func (e *Engine) logRulesPanic(r any) {
	e.state.Logger().Error("rules panicked; ending the table as a rules error",
		"panic", r, "stack", string(debug.Stack()))
}
