package game

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type twoStepRules struct {
	*timeoutRules
	drawn bool
}

func (r *twoStepRules) ApplyAction(state *State, action Action) error {
	_ = r.timeoutRules.ApplyAction(state, action)
	r.drawn = action.Name() == "draw"
	if r.drawn {
		state.ContinueTurn()
	}
	return nil
}

func (r *twoStepRules) TimeoutAction(*State) Action {
	if r.drawn {
		return namedAction{name: "discard"}
	}
	return namedAction{name: "draw"}
}

type stretchOnDrawRules struct{ *twoStepRules }

func (r stretchOnDrawRules) TurnDuration(*State) time.Duration {
	if r.drawn {
		return 2 * time.Hour
	}
	return 0
}

func newTwoStep() *twoStepRules {
	return &twoStepRules{timeoutRules: &timeoutRules{}}
}

func setDeadline(e *Engine, d time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.clock.deadline = d
}

func TestEngine_TurnClock_SameSeatKeepsItsDeadline(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name          string
		remaining     time.Duration
		action        string
		wantRemaining time.Duration
	}{
		{name: "draw keeps the running deadline", remaining: 20 * time.Minute, action: "draw", wantRemaining: 20 * time.Minute},
		{name: "a nearly spent turn gets the floor", remaining: time.Second, action: "draw", wantRemaining: minTurnRemaining},
		{name: "passing the turn starts a fresh clock", remaining: time.Second, action: "discard", wantRemaining: time.Hour},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			engine := newTimeoutEngine(t, newTwoStep(), "a", "b")
			setDeadline(engine, time.Now().Add(tt.remaining))

			require.NoError(t, engine.SubmitAction(engine.CurrentPlayerID(), namedAction{name: tt.action}))

			assert.InDelta(t, tt.wantRemaining.Seconds(), time.Until(engine.turnDeadline()).Seconds(), 1)
		})
	}
}

func TestEngine_TurnClock_ALongerTurnIsAFreshTurn(t *testing.T) {
	t.Parallel()
	engine := newTimeoutEngine(t, stretchOnDrawRules{newTwoStep()}, "a", "b")
	setDeadline(engine, time.Now().Add(time.Second))

	require.NoError(t, engine.SubmitAction(engine.CurrentPlayerID(), namedAction{name: "draw"}))

	assert.InDelta(t, (2 * time.Hour).Seconds(), time.Until(engine.turnDeadline()).Seconds(), 1,
		"the rules asked for a different length, so this is a new turn and gets it whole")
}

func TestEngine_TurnClock_SomeoneElseLeavingKeepsTheClock(t *testing.T) {
	t.Parallel()
	engine := newTimeoutEngine(t, &timeoutRules{safe: namedAction{name: "safe"}}, "a", "b", "c")
	onTurn := engine.CurrentPlayerID()
	deadline := time.Now().Add(20 * time.Minute)
	setDeadline(engine, deadline)

	leaver := "a"
	if onTurn == leaver {
		leaver = "b"
	}
	engine.RemovePlayer(leaver)

	require.Equal(t, onTurn, engine.CurrentPlayerID())
	assert.WithinDuration(t, deadline, engine.turnDeadline(), time.Millisecond,
		"a leave elsewhere at the table must not hand the seat on turn a fresh clock")
}

func TestEngine_TurnClock_TheSeatAfterALateLeaverGetsAFullClock(t *testing.T) {
	t.Parallel()
	engine := newTimeoutEngine(t, &timeoutRules{safe: namedAction{name: "safe"}}, "a", "b", "c")
	setDeadline(engine, time.Now().Add(time.Second))
	leaver := engine.CurrentPlayerID()

	engine.RemovePlayer(leaver)

	require.NotEqual(t, leaver, engine.CurrentPlayerID())
	assert.InDelta(t, time.Hour.Seconds(), time.Until(engine.turnDeadline()).Seconds(), 1,
		"the next seat was left with the end of the leaver's turn")
}

func TestEngine_TurnClock_OneMissPerSeatTurn(t *testing.T) {
	t.Parallel()
	engine := newTimeoutEngine(t, newTwoStep(), "a", "b")
	first := engine.CurrentPlayerID()

	for range 2 * 2 * 2 {
		fireTurnTimeout(t, engine)
	}
	require.False(t, engine.IsFinished(), "two absent turns each is not yet the limit")
	engine.WithState(func(state *State) {
		for _, p := range state.Players {
			assert.Equal(t, 2, engine.clock.missed[p.ID], "one miss per turn for %s", p.ID)
		}
	})

	fireTurnTimeout(t, engine)
	assert.True(t, engine.IsFinished(), "the third absent turn takes the seat")
	assert.Zero(t, engine.missedTurns(first), "reaped with the seat")
}

type sameSeatRules struct{ *timeoutRules }

func (r sameSeatRules) ApplyAction(state *State, action Action) error {
	_ = r.timeoutRules.ApplyAction(state, action)
	state.SetTurn(state.CurrentTurn)
	return nil
}

func TestEngine_TurnClock_ANewTurnForTheSameSeatIsFresh(t *testing.T) {
	t.Parallel()
	engine := newTimeoutEngine(t, sameSeatRules{&timeoutRules{}}, "a", "b")
	setDeadline(engine, time.Now().Add(time.Second))

	require.NoError(t, engine.SubmitAction(engine.CurrentPlayerID(), namedAction{name: "play"}))

	assert.InDelta(t, time.Hour.Seconds(), time.Until(engine.turnDeadline()).Seconds(), 1,
		"only State.ContinueTurn carries the old deadline over")
}

func TestEngine_TurnClock_AnIdleSeatHandedTheTurnBackIsChargedEachTurn(t *testing.T) {
	t.Parallel()
	engine := newTimeoutEngine(t, sameSeatRules{&timeoutRules{safe: namedAction{name: "safe"}}}, "a", "b")
	idle := engine.CurrentPlayerID()

	for range MaxMissedTurns {
		fireTurnTimeout(t, engine)
	}

	assert.True(t, engine.IsFinished(), "the idle seat was taken and the table forfeited")
	assert.NotEqual(t, idle, engine.Snapshot().Players[0].ID)
}

func TestNewEngine_EnginesNeverShareSeats(t *testing.T) {
	t.Parallel()
	players := []*Player{{ID: "a"}, {ID: "b"}}

	finished := NewEngine(bindRules{}, players)
	t.Cleanup(finished.Close)
	require.NoError(t, finished.Start())
	finished.RemovePlayer("b")
	require.True(t, finished.IsFinished())

	next := NewEngine(bindRules{}, players)
	t.Cleanup(next.Close)

	var wg sync.WaitGroup
	wg.Go(func() {
		for range 100 {
			_, _, _ = finished.Frame("a", nil)
		}
	})
	require.NoError(t, next.Start())
	wg.Wait()

	assert.Nil(t, players[0].Cards, "the caller's seat is not the engine's")
	next.WithState(func(s *State) { assert.NotSame(t, players[0], s.Players[0]) })
}
