package game

import (
	"errors"
	"runtime/debug"
)

var errRulesPanicked = errors.New("the game hit an internal error and has ended")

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
