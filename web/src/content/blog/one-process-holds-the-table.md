---
title: "Game state"
description: "Live game state in tty.cards lives in memory in a single Go process. What that means for the locking contract, disconnects and restarts."
date: 2026-08-05
draft: false
---

All live game state is a struct in memory in one process. A keypress
reaches the rules without going through Redis or being serialised. Postgres
only hears about a match once it is over.

## One mutex per table

Each table is one `Engine` (`internal/game/engine.go`), and each `Engine` has one
`sync.Mutex`. `Start`, `SubmitAction` and `RemovePlayer` hold it from start to end:

```go
// internal/game/engine.go
func (e *Engine) SubmitAction(playerID string, action Action) (err error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	defer e.recoverRulesPanic(&err)
	current, err := e.checkTurnLocked(playerID, action)
	if err != nil {
		return err
	}
	delete(e.clock.missed, playerID)
	return e.applyActionLocked(current, action)
}
```

`State` has no lock of its own. It is only ever reached with that mutex held, and
every `Rules` method runs under it. So a game's rules can treat `*State` as if they
owned it: mutate the slice, reassign the map, no copying, no retry loop, no version
check.

The price is one rule, written as the first entry in `docs/decisions.md`: **a `Rules`
implementation never calls back into the `Engine`.** `sync.Mutex` is not reentrant,
so calling back deadlocks on the spot. There is nothing else to
remember about concurrency there.

Two details keep that safe:

- `recoverRulesPanic` is deferred directly under the lock. Go's `recover` only stops
  a panic when the deferred function itself calls it, so a helper one call deeper
  would get `nil` back. A panic in one game's rules ends that one table as a rules
  error. The process and the other tables keep going.
- The turn clock follows the same rule. Its `time.AfterFunc` callback takes the same
  mutex and carries a generation number, so a timer that fires after the turn has
  moved on does nothing. The one hook it calls afterwards runs with the lock
  released, because that hook takes locks that come before `Engine.mu` in the
  lock order (account, then manager, then lobby, then engine).

## Turn resolution

After every move the turn cursor is settled in one place, `settleTurnLocked`:

```go
// internal/game/engine.go
func (e *Engine) settleTurnLocked() {
	if e.state.OverrideNextTurn != nil {
		e.state.CurrentTurn = *e.state.OverrideNextTurn
		e.state.OverrideNextTurn = nil
	}
	e.clampTurnLocked()
	e.armTurnTimerLocked()
}
```

A plain move just advances the cursor one seat. A game that needs a different seat
calls `State.SetTurn` or `State.OverrideTurn` (`internal/game/turn.go`) from inside
`ApplyAction`. Poker uses them all the time: when a betting round closes, the next
actor is not the next seat, it is the first to act on the new street. Hearts, Uno
and Gin Rummy use them for leads, skips and the deal. Crazy Eights never touches them.

`ApplyAction` is the whole move. An error from it ends the game with
`EndReasonRulesError`, because rules that cannot reach a consistent state should not
keep dealing. That is why anything you can check up front goes in `ValidateAction`,
whose error is shown to the player instead.

## Disconnects

A player closing a laptop mid-hand is the normal case, and every layer has to agree
on what just happened. A dropped connection does not leave the table straight away:
the lobby holds the seat for 90 seconds (`internal/lobby/disconnect.go`) and the
turn clock plays for the player meanwhile. Reconnect in time and the seat is yours
again. If the hold runs out, or the player misses three turns in a row, they are
removed from the table.

Removal has an optional hook (`internal/game/rules.go`):

```go
// internal/game/rules.go
type PlayerLeaveHandler interface {
	OnPlayerLeave(state *State, playerID string)
	AfterPlayerRemoved(state *State, removedIndex int) (LeaveOutcome, error)
}
```

There are two methods, not one, because poker needs both sides of the removal
(`internal/game/poker/leave.go`). `OnPlayerLeave` folds the leaver while the seat
numbers are still the old ones. `AfterPlayerRemoved` runs once the slice has
shifted: that is where the button and the blinds move to the new numbering and the
next actor is picked. Doing either step in the other hook points a marker at the
wrong player. The returned `LeaveOutcome` tells the engine whether the leave
settled, left a hand open, or interrupted the whole match. An error ends the table the
way one from `ApplyAction` does.

The other half lives in the TUI. A view that holds an event subscription has to give
it back, and the router asks it to through one small interface
(`internal/tui/router/router.go`):

```go
// internal/tui/router/router.go
type Closer interface {
	Close()
}
```

Before the router swaps to a new screen, it calls `Close` on the old one if it has
that method. Skip it and the view's listener command stays blocked on a channel
receive, holding a subscriber slot, until the engine itself shuts down. Nothing
fails and no assertion notices. That is why every package that opens subscriptions,
and a fair number of their neighbours, runs `goleak.VerifyTestMain`: a leaked
goroutine fails the test run instead of showing up later as a slowly climbing graph.

## What a restart costs

Every table in flight. On a deploy the server stops starting new games, gives
sessions up to 30 seconds to finish, then tells everyone still connected that it is
restarting. Matches that did not finish are recorded without a rating change, and
finished matches are already in Postgres, so nothing durable is lost. The match
itself cannot be resumed.

For sessions measured in minutes, that is fine. For sessions measured in hours it
would not be, and the fix would not be a small one.
