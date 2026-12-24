package game

import (
	"bytes"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type applyPanicRules struct{ *timeoutRules }

func (*applyPanicRules) ApplyAction(*State, Action) error { panic("rules bug in apply") }

type standingsPanicRules struct{ *timeoutRules }

func (*standingsPanicRules) TimeoutAction(*State) Action  { panic("rules bug in auto-play") }
func (*standingsPanicRules) Standings(*State) []Placement { panic("rules bug in standings") }

func endedEvent(t *testing.T, events []Event) Event {
	t.Helper()
	ended := slices.DeleteFunc(events, func(ev Event) bool { return ev.Type != EventGameEnded })
	require.Len(t, ended, 1, "the lobby finalizes on the one announcement of the end")
	return ended[0]
}

func TestEngine_SubmitAction_RulesPanicEndsTheTable(t *testing.T) {
	t.Parallel()
	engine := newTimeoutEngine(t, &applyPanicRules{&timeoutRules{safe: namedAction{name: "safe"}}}, "a", "b")
	events, err := engine.Subscribe()
	require.NoError(t, err)

	var submitErr error
	require.NotPanics(t, func() {
		submitErr = engine.SubmitAction(engine.CurrentPlayerID(), namedAction{name: "boom"})
	})

	require.EqualError(t, submitErr, "the game hit an internal error and has ended", "the player reads this error")
	assert.True(t, engine.IsFinished())
	assert.True(t, engine.turnDeadline().IsZero(), "a finished table must not auto-play")
	assert.Equal(t, EndReasonRulesError, endedEvent(t, drainEvents(events)).Reason)
}

func TestEngine_TurnTimeout_PanickingStandingsDoesNotEscape(t *testing.T) {
	t.Parallel()
	engine := newTimeoutEngine(t, &standingsPanicRules{&timeoutRules{safe: namedAction{name: "safe"}}}, "a", "b")
	events, err := engine.Subscribe()
	require.NoError(t, err)

	require.NotPanics(t, func() { fireTurnTimeout(t, engine) })

	assert.True(t, engine.IsFinished())
	assert.Equal(t, EndReasonRulesError, endedEvent(t, drainEvents(events)).Reason)

	var standings []Standing
	require.NotPanics(t, func() { standings = engine.Standings() },
		"finalize reads standings on the lobby's goroutine; a panic there kills it")
	assert.Empty(t, standings, "empty standings are what finalize drops as unrecordable")
}

type leavePanicRules struct{ *timeoutRules }

func (*leavePanicRules) OnPlayerLeave(*State, string) { panic("rules bug in leave") }
func (*leavePanicRules) AfterPlayerRemoved(*State, int) (LeaveOutcome, error) {
	return LeaveSettled, nil
}

func TestEngine_RemovePlayer_RulesPanicEndsTheTable(t *testing.T) {
	t.Parallel()
	engine := newTimeoutEngine(t, &leavePanicRules{&timeoutRules{safe: namedAction{name: "safe"}}}, "a", "b", "c")
	events, err := engine.Subscribe()
	require.NoError(t, err)

	require.NotPanics(t, func() { engine.RemovePlayer("a") })

	assert.True(t, engine.IsFinished())
	assert.True(t, engine.turnDeadline().IsZero(), "a finished table must not auto-play")
	assert.Equal(t, EndReasonRulesError, endedEvent(t, drainEvents(events)).Reason)
	engine.WithState(func(s *State) {
		require.True(t, slices.ContainsFunc(s.LeftPlayers, func(p *Player) bool { return p.ID == "a" }),
			"a leave-hook panic must still record the leaver")
		assert.False(t, slices.ContainsFunc(s.Players, func(p *Player) bool { return p.ID == "a" }))
	})
}

func TestEngine_RemovePlayer_RulesPanicOnAClosedEngineIsRecorded(t *testing.T) {
	t.Parallel()
	engine := newTimeoutEngine(t, &leavePanicRules{&timeoutRules{safe: namedAction{name: "safe"}}}, "a", "b", "c")
	engine.Close()

	require.NotPanics(t, func() { engine.RemovePlayer("a") })

	assert.True(t, engine.IsFinished())
	assert.Equal(t, EndReasonRulesError, engine.EndReason())
}

type afterRemovalPanicRules struct{ leavePanicRules }

func (*afterRemovalPanicRules) OnPlayerLeave(*State, string) {}
func (*afterRemovalPanicRules) AfterPlayerRemoved(*State, int) (LeaveOutcome, error) {
	panic("rules bug after the removal")
}

func TestEngine_RemovePlayer_RulesPanicAfterTheRemovalEndsTheTable(t *testing.T) {
	t.Parallel()
	rules := &afterRemovalPanicRules{leavePanicRules{&timeoutRules{safe: namedAction{name: "safe"}}}}
	engine := newTimeoutEngine(t, rules, "a", "b", "c")
	events, err := engine.Subscribe()
	require.NoError(t, err)

	require.NotPanics(t, func() { engine.RemovePlayer("a") })

	assert.True(t, engine.IsFinished())
	assert.True(t, engine.turnDeadline().IsZero(), "a finished table must not auto-play")
	assert.Equal(t, EndReasonRulesError, endedEvent(t, drainEvents(events)).Reason)
}

type startPanicRules struct{ *timeoutRules }

func (*startPanicRules) OnGameStart(*State) error { panic("deal bug") }

func TestEngine_Start_RulesPanicEndsTheTable(t *testing.T) {
	t.Parallel()
	engine := NewEngine(&startPanicRules{&timeoutRules{}}, []*Player{{ID: "a"}, {ID: "b"}}, WithTurnTimeout(0))
	t.Cleanup(engine.Close)

	var err error
	require.NotPanics(t, func() { err = engine.Start() })
	require.Error(t, err)
	assert.True(t, engine.IsFinished())
	assert.Equal(t, EndReasonRulesError, engine.EndReason())
}

func TestOnTurnTimeout_IdleHookPanicDoesNotEscape(t *testing.T) {
	t.Parallel()
	engine := newTimeoutEngine(t, &timeoutRules{safe: namedAction{name: "safe"}}, "a", "b")
	engine.onIdleRemoved = func(string) { panic("roster") }
	engine.mu.Lock()
	id := engine.state.Players[engine.state.CurrentTurn].ID
	engine.clock.missed[id] = MaxMissedTurns - 1
	engine.mu.Unlock()

	require.NotPanics(t, func() { fireTurnTimeout(t, engine) })
}

func TestEngine_RemovePlayer_TheLoggedStackShowsTheRulesThatPanicked(t *testing.T) {
	t.Parallel()
	var logs bytes.Buffer
	engine := NewEngine(&leavePanicRules{&timeoutRules{}}, []*Player{{ID: "a"}, {ID: "b"}, {ID: "c"}},
		WithTurnTimeout(time.Hour), WithLogger(slog.New(slog.NewTextHandler(&logs, nil))))
	t.Cleanup(engine.Close)
	require.NoError(t, engine.Start())

	engine.RemovePlayer("a")

	assert.Contains(t, logs.String(), "leavePanicRules).OnPlayerLeave")
}
