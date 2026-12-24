package game

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/broadcaster"
	"github.com/Pieczasz/tty-cards/internal/deck"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"uuid"
)

type MockRules struct {
	mock.Mock
}

func (m *MockRules) OnGameStart(state *State) error {
	args := m.Called(state)
	return args.Error(0)
}

func (m *MockRules) ValidateAction(state *State, action Action) error {
	args := m.Called(state, action)
	return args.Error(0)
}

func (m *MockRules) ApplyAction(state *State, action Action) error {
	args := m.Called(state, action)
	return args.Error(0)
}

func (m *MockRules) TimeoutAction(state *State) Action {
	args := m.Called(state)
	action, _ := args.Get(0).(Action)
	return action
}

func (m *MockRules) CheckWinCondition(state *State) bool {
	args := m.Called(state)
	return args.Bool(0)
}

func (m *MockRules) Standings(state *State) []Placement {
	return inOrder(m.Called(state).Get(0).([]*Player))
}

func inOrder(players []*Player) []Placement {
	out := make([]Placement, len(players))
	for i, p := range players {
		out[i] = Placement{Player: p, Place: i + 1}
	}
	return out
}

func dealEach(state *State, n int) error {
	state.Deck = deck.New(deck.Standard())
	state.Deck.Shuffle()
	for _, p := range state.Players {
		cards, ok := state.Deck.DrawN(n)
		if !ok {
			return errors.New("not enough cards to deal")
		}
		p.Cards = cards
	}
	return nil
}

func setupMockRules() *MockRules {
	m := new(MockRules)
	m.On("OnGameStart", mock.Anything).Return(nil).Run(func(args mock.Arguments) {
		_ = dealEach(args.Get(0).(*State), 5)
	})
	return m
}

func TestEngine_Start(t *testing.T) {
	t.Parallel()
	players := []*Player{{ID: "p1"}, {ID: "p2"}}
	m := setupMockRules()
	engine := NewEngine(m, players)
	t.Cleanup(engine.Close)

	err := engine.Start()
	require.NoError(t, err)

	engine.WithState(func(state *State) {
		assert.Equal(t, Playing, state.Phase)
		assert.Len(t, state.Players[0].Cards, 5)
		assert.Len(t, state.Players[1].Cards, 5)
	})

	m.AssertExpectations(t)
}

func TestEngine_Start_Failures(t *testing.T) {
	t.Parallel()

	t.Run("a second start is refused", func(t *testing.T) {
		t.Parallel()
		engine := newStartedEngine(t, "p1", "p2")

		require.ErrorContains(t, engine.Start(), "already started")
		engine.WithState(func(state *State) { assert.Equal(t, Playing, state.Phase) })
	})

	t.Run("an OnGameStart error leaves the table Waiting", func(t *testing.T) {
		t.Parallel()
		m := new(MockRules)
		m.On("OnGameStart", mock.Anything).Return(assert.AnError).Run(func(args mock.Arguments) {
			_ = dealEach(args.Get(0).(*State), 5)
		})
		players := []*Player{{ID: "p1"}, {ID: "p2"}}
		engine := NewEngine(m, players)
		t.Cleanup(engine.Close)

		require.ErrorContains(t, engine.Start(), "set up game")
		assert.Equal(t, Waiting, engine.Snapshot().Phase)
		assert.True(t, engine.turnDeadline().IsZero(), "a table that never opened arms no clock")
		assert.Empty(t, players[0].Cards, "a deal never reaches the caller's seats")
		require.Error(t, engine.SubmitAction("p1", MockAction{name: "move"}), "nothing is playable")
	})

	t.Run("a nil seat is refused", func(t *testing.T) {
		t.Parallel()
		engine := NewEngine(new(MockRules), []*Player{{ID: "p1"}, nil, {ID: "p2"}})
		t.Cleanup(engine.Close)

		require.NotPanics(t, func() { _ = engine.Snapshot() })
		require.ErrorContains(t, engine.Start(), "seat 1 is nil")
		assert.Equal(t, Waiting, engine.Snapshot().Phase)
	})
}

type MockAction struct {
	name string
}

func (m MockAction) Name() string {
	return m.name
}

func TestEngine_SubmitAction(t *testing.T) {
	t.Parallel()
	players := []*Player{{ID: "p1"}, {ID: "p2"}}
	m := setupMockRules()
	engine := NewEngine(m, players)
	t.Cleanup(engine.Close)
	require.NoError(t, engine.Start())

	currentPlayerID := engine.CurrentPlayerID()
	otherPlayerID := "p2"
	if currentPlayerID == "p2" {
		otherPlayerID = "p1"
	}

	err := engine.SubmitAction(otherPlayerID, MockAction{name: "MockDraw"})
	require.ErrorContains(t, err, "wait for your turn")

	validAction := MockAction{name: "MockDraw"}
	m.On("ValidateAction", mock.Anything, validAction).Return(nil)
	m.On("ApplyAction", mock.Anything, validAction).Return(nil)
	m.On("CheckWinCondition", mock.Anything).Return(false)

	err = engine.SubmitAction(currentPlayerID, validAction)
	require.NoError(t, err)

	assert.Equal(t, otherPlayerID, engine.CurrentPlayerID())

	m.AssertExpectations(t)
}

func TestEngine_SubmitAction_SetsWinnerFromStandings(t *testing.T) {
	t.Parallel()
	winner := &Player{ID: "p2"}
	loser := &Player{ID: "p1"}
	players := []*Player{loser, winner}

	m := setupMockRules()
	engine := NewEngine(m, players)
	t.Cleanup(engine.Close)
	require.NoError(t, engine.Start())

	currentPlayerID := engine.CurrentPlayerID()
	action := MockAction{name: "Win"}
	m.On("ValidateAction", mock.Anything, action).Return(nil)
	m.On("ApplyAction", mock.Anything, action).Return(nil)
	m.On("CheckWinCondition", mock.Anything).Return(true)
	m.On("Standings", mock.Anything).Return([]*Player{winner, loser})

	err := engine.SubmitAction(currentPlayerID, action)
	require.NoError(t, err)

	snap := engine.Snapshot()
	assert.Equal(t, Finished, snap.Phase)
	assert.Equal(t, "p2", snap.WinnerName)
}

func TestEngine_RemovePlayer(t *testing.T) {
	t.Parallel()
	players := []*Player{{ID: "p1"}, {ID: "p2"}, {ID: "p3"}}
	m := setupMockRules()
	m.On("CheckWinCondition", mock.Anything).Return(false)
	engine := NewEngine(m, players)
	t.Cleanup(engine.Close)
	require.NoError(t, engine.Start())

	engine.RemovePlayer("p2")

	engine.WithState(func(state *State) {
		assert.Len(t, state.Players, 2)
		assert.Equal(t, Playing, state.Phase)
	})

	engine.RemovePlayer("p3")

	engine.WithState(func(state *State) {
		assert.Len(t, state.Players, 1)
		assert.Equal(t, Finished, state.Phase)
	})
	assert.Equal(t, "p1", engine.Snapshot().WinnerName)

	m.AssertExpectations(t)
}

type leaveAwareRules struct {
	*MockRules
	onLeave      func(state *State, playerID string)
	afterRemoved func(state *State, removedIndex int)
	outcome      LeaveOutcome
	err          error
}

func (r *leaveAwareRules) OnPlayerLeave(state *State, playerID string) {
	if r.onLeave != nil {
		r.onLeave(state, playerID)
	}
}

func (r *leaveAwareRules) AfterPlayerRemoved(state *State, removedIndex int) (LeaveOutcome, error) {
	if r.afterRemoved != nil {
		r.afterRemoved(state, removedIndex)
	}
	return r.outcome, r.err
}

func TestEngine_RemovePlayer_BeforeStartRunsNoLeaveHooks(t *testing.T) {
	t.Parallel()
	r := &leaveAwareRules{
		MockRules:    setupMockRules(),
		onLeave:      func(*State, string) { t.Error("OnPlayerLeave ran on a table that never started") },
		afterRemoved: func(*State, int) { t.Error("AfterPlayerRemoved ran on a table that never started") },
	}
	engine := NewEngine(r, []*Player{{ID: "p1"}, {ID: "p2"}})
	t.Cleanup(engine.Close)

	engine.RemovePlayer("p1")

	engine.WithState(func(s *State) { assert.Len(t, s.Players, 1, "the seat still goes") })
}

func TestEngine_RemovePlayer_MidTurnOverrideClamped(t *testing.T) {
	t.Parallel()

	const preRemovalCount = 3

	newEngine := func(t *testing.T) *Engine {
		t.Helper()
		players := []*Player{{ID: "p1"}, {ID: "p2"}, {ID: "p3"}}
		base := setupMockRules()
		base.On("CheckWinCondition", mock.Anything).Return(false)
		base.On("Standings", mock.Anything).Return([]*Player{}).Maybe()
		base.On("ValidateAction", mock.Anything, mock.Anything).Return(nil).Maybe()
		base.On("ApplyAction", mock.Anything, mock.Anything).Return(nil).Maybe()

		r := &leaveAwareRules{MockRules: base}
		r.afterRemoved = func(state *State, _ int) {
			state.OverrideNextTurn = new(preRemovalCount)
		}

		engine := NewEngine(r, players)
		t.Cleanup(engine.Close)
		require.NoError(t, engine.Start())
		return engine
	}

	seatedIDs := func(engine *Engine) map[string]bool {
		seated := make(map[string]bool)
		engine.WithState(func(state *State) {
			for _, p := range state.Players {
				seated[p.ID] = true
			}
		})
		return seated
	}

	assertHealthyAfterRemove := func(t *testing.T, engine *Engine) {
		t.Helper()

		var currentID string
		require.NotPanics(t, func() { currentID = engine.CurrentPlayerID() })

		engine.WithState(func(state *State) {
			assert.Len(t, state.Players, 2)
			assert.GreaterOrEqual(t, state.CurrentTurn, 0)
			assert.Less(t, state.CurrentTurn, len(state.Players))
		})

		assert.True(t, seatedIDs(engine)[currentID],
			"current player %q must be a seated player", currentID)

		require.NotPanics(t, func() {
			err := engine.SubmitAction(currentID, MockAction{name: "Move"})
			assert.NoError(t, err)
		})
	}

	t.Run("non-current player leaves", func(t *testing.T) {
		t.Parallel()
		engine := newEngine(t)

		current := engine.CurrentPlayerID()
		victim := "p1"
		for _, id := range []string{"p1", "p2", "p3"} {
			if id != current {
				victim = id
				break
			}
		}
		require.NotEqual(t, current, victim)

		require.NotPanics(t, func() { engine.RemovePlayer(victim) })
		assertHealthyAfterRemove(t, engine)
	})

	t.Run("current player leaves", func(t *testing.T) {
		t.Parallel()
		engine := newEngine(t)

		current := engine.CurrentPlayerID()
		require.NotPanics(t, func() { engine.RemovePlayer(current) })
		assertHealthyAfterRemove(t, engine)
	})
}

func newStartedEngine(t *testing.T, ids ...string) *Engine {
	t.Helper()
	players := make([]*Player, 0, len(ids))
	for _, id := range ids {
		players = append(players, &Player{ID: id})
	}

	m := setupMockRules()
	m.On("ValidateAction", mock.Anything, mock.Anything).Return(nil).Maybe()
	m.On("ApplyAction", mock.Anything, mock.Anything).Return(nil).Maybe()
	m.On("CheckWinCondition", mock.Anything).Return(false).Maybe()
	m.On("Standings", mock.Anything).Return([]*Player{}).Maybe()

	engine := NewEngine(m, players)
	t.Cleanup(engine.Close)
	require.NoError(t, engine.Start())
	return engine
}

func TestEngine_Snapshot(t *testing.T) {
	t.Parallel()

	t.Run("public table state", func(t *testing.T) {
		t.Parallel()
		engine := newStartedEngine(t, "p1", "p2")

		snap := engine.Snapshot()

		assert.Equal(t, Playing, snap.Phase)
		assert.Equal(t, len(deck.Standard())-2*5, snap.DeckSize, "what is left after dealing five each")
		assert.NotEmpty(t, snap.CurrentPlayerName, "somebody is always on turn while playing")
		require.Len(t, snap.Players, 2, "every seat is listed")
		assert.Equal(t, "p1", snap.Players[0].ID)
		assert.Equal(t, 5, snap.Players[0].HandSize)
		assert.Empty(t, snap.WinnerName, "nobody has won yet")
		assert.Equal(t, EndReasonUnknown, snap.EndReason, "nor has the table ended")
		assert.Equal(t, EndReasonUnknown, engine.EndReason())
	})

	t.Run("a finished game says why it ended", func(t *testing.T) {
		t.Parallel()
		engine := newStartedEngine(t, "p1", "p2")
		engine.RemovePlayer("p1")

		assert.Equal(t, EndReasonForfeit, engine.Snapshot().EndReason)
		assert.Equal(t, EndReasonForfeit, engine.EndReason())
	})

	t.Run("a finished game names the winner", func(t *testing.T) {
		t.Parallel()
		engine := newStartedEngine(t, "p1", "p2")
		engine.WithState(func(state *State) {
			state.Phase = Finished
			engine.winner = state.Players[1]
		})

		assert.Equal(t, "p2", engine.Snapshot().WinnerName)
	})

	t.Run("cursor out of range names nobody", func(t *testing.T) {
		t.Parallel()

		tests := []struct {
			name        string
			currentTurn int
			want        string
		}{
			{name: "first seat", currentTurn: 0, want: "p1"},
			{name: "last seat", currentTurn: 1, want: "p2"},
			{name: "one past the end", currentTurn: 2, want: ""},
			{name: "negative", currentTurn: -1, want: ""},
		}

		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				t.Parallel()
				engine := newStartedEngine(t, "p1", "p2")
				engine.WithState(func(state *State) { state.CurrentTurn = tt.currentTurn })

				var snap StateSnapshot
				require.NotPanics(t, func() { snap = engine.Snapshot() })
				assert.Equal(t, tt.want, snap.CurrentPlayerName)
			})
		}
	})

	t.Run("a state without piles is still readable", func(t *testing.T) {
		t.Parallel()
		engine := newStartedEngine(t, "p1", "p2")
		engine.WithState(func(state *State) {
			state.Deck = nil
			state.Discard = nil
		})

		var snap StateSnapshot
		require.NotPanics(t, func() { snap = engine.Snapshot() })
		assert.Zero(t, snap.DeckSize)
		assert.Len(t, snap.Players, 2)
	})
}

func TestEngine_Standings_MarksThePlayersWhoLeft(t *testing.T) {
	t.Parallel()
	stayed := &Player{ID: "p1"}
	left := &Player{ID: "p2"}

	m := setupMockRules()
	m.On("Standings", mock.Anything).Return([]*Player{stayed, left})
	engine := NewEngine(m, []*Player{stayed})
	t.Cleanup(engine.Close)
	engine.WithState(func(state *State) { state.LeftPlayers = []*Player{left} })

	standings := engine.Standings()

	assert.Equal(t, []string{"p1", "p2"}, standingIDs(engine))
	require.Len(t, standings, 2)
	assert.False(t, standings[0].Left)
	assert.True(t, standings[1].Left)
}

type playedOutRules struct{ MockRules }

func (*playedOutRules) Standings(s *State) []Placement {
	return []Placement{{Player: s.Players[0], Place: 1}, {Player: s.LeftPlayers[0], Place: 2, PlayedOut: true}}
}

func TestEngine_Standings_APlayedOutPlayerIsNotALeaver(t *testing.T) {
	t.Parallel()
	engine := NewEngine(&playedOutRules{}, []*Player{{ID: "p1"}})
	t.Cleanup(engine.Close)
	engine.WithState(func(state *State) { state.LeftPlayers = []*Player{{ID: "p2"}} })

	standings := engine.Standings()

	assert.Equal(t, []string{"p1", "p2"}, standingIDs(engine))
	assert.False(t, standings[1].Left)
}

func TestEngine_RemovePlayer_UnknownIDIsANoOp(t *testing.T) {
	t.Parallel()
	engine := newStartedEngine(t, "p1", "p2", "p3")

	before := engine.CurrentPlayerID()
	engine.RemovePlayer("nobody")

	engine.WithState(func(state *State) {
		assert.Len(t, state.Players, 3, "no seat belongs to an unknown ID")
		assert.Empty(t, state.LeftPlayers)
	})
	assert.Equal(t, before, engine.CurrentPlayerID(), "and the turn does not move")
}

func TestEngine_GameEndedNamesTheWinner(t *testing.T) {
	t.Parallel()
	winner := &Player{ID: "p2"}
	loser := &Player{ID: "p1"}

	m := setupMockRules()
	action := MockAction{name: "Win"}
	m.On("ValidateAction", mock.Anything, action).Return(nil)
	m.On("ApplyAction", mock.Anything, action).Return(nil)
	m.On("CheckWinCondition", mock.Anything).Return(true)
	m.On("Standings", mock.Anything).Return([]*Player{winner, loser})

	engine := NewEngine(m, []*Player{loser, winner})
	t.Cleanup(engine.Close)
	events, err := engine.Subscribe()
	require.NoError(t, err)
	require.NoError(t, engine.Start())

	require.NoError(t, engine.SubmitAction(engine.CurrentPlayerID(), action))

	var ended []Event
	for {
		select {
		case ev := <-events:
			if ev.Type == EventGameEnded {
				ended = append(ended, ev)
			}
			continue
		default:
		}
		break
	}
	require.Len(t, ended, 1)
	assert.Equal(t, "p2", ended[0].PlayerID, "the winner has to be named on the wire")
	assert.Equal(t, EndReasonWin, ended[0].Reason, "and a real win has to be rateable")
}

func TestEngine_SubscriberHeadroomAbovePlayerCount(t *testing.T) {
	t.Parallel()
	players := []*Player{{ID: "p1"}, {ID: "p2"}}
	engine := NewEngine(setupMockRules(), players)
	t.Cleanup(engine.Close)

	for i := range 2*len(players) + 8 {
		_, err := engine.Subscribe()
		require.NoErrorf(t, err, "subscriber %d must fit", i)
	}

	_, err := engine.Subscribe()
	require.ErrorIs(t, err, broadcaster.ErrAtCapacity, "the cap is 2n plus headroom, not unbounded")
}

func TestEngine_CloseClosesTheBroadcaster(t *testing.T) {
	t.Parallel()
	engine := newStartedEngine(t, "p1", "p2")

	engine.Close()

	_, err := engine.Subscribe()
	assert.ErrorIs(t, err, broadcaster.ErrClosed)
}

func TestEngine_ConcurrentOperations(t *testing.T) {
	t.Parallel()

	const playerCount = 8
	players := make([]*Player, playerCount)
	ids := make([]string, playerCount)
	for i := range players {
		id := fmt.Sprintf("p%d", i)
		players[i] = &Player{ID: id}
		ids[i] = id
	}

	base := setupMockRules()
	base.On("ValidateAction", mock.Anything, mock.Anything).Return(nil).Maybe()
	base.On("ApplyAction", mock.Anything, mock.Anything).Return(nil).Maybe()
	base.On("CheckWinCondition", mock.Anything).Return(false).Maybe()
	base.On("Standings", mock.Anything).Return(players).Maybe()

	engine := NewEngine(base, players)
	t.Cleanup(engine.Close)
	require.NoError(t, engine.Start())

	var wg sync.WaitGroup

	for _, id := range ids {
		wg.Go(func() {
			for range 50 {
				_ = engine.SubmitAction(id, MockAction{name: "Move"})
			}
		})
	}

	for range 4 {
		wg.Go(func() {
			for range 200 {
				_ = engine.CurrentPlayerID()
				_ = engine.Snapshot()
				_ = engine.Standings()
			}
		})
	}

	for _, id := range ids[:playerCount-2] {
		wg.Go(func() { engine.RemovePlayer(id) })
	}

	wg.Wait()

	engine.WithState(func(state *State) {
		assert.GreaterOrEqual(t, len(state.Players), 1)
		assert.True(t, state.Phase == Playing || state.Phase == Finished,
			"unexpected phase %v", state.Phase)
		assert.GreaterOrEqual(t, state.CurrentTurn, 0)
		assert.Less(t, state.CurrentTurn, len(state.Players))
	})
	require.NotPanics(t, func() { _ = engine.CurrentPlayerID() })
}

func TestEngine_Standings_AreCopiesOfTheSeatsIdentity(t *testing.T) {
	t.Parallel()
	var userID uuid.UUID
	userID[15] = 1
	seat := &Player{ID: "p1", UserID: userID, Name: "alice", Ratings: map[string]uint32{"g": 1500}}

	engine := NewEngine(bindRules{}, []*Player{seat, {ID: "p2"}})
	t.Cleanup(engine.Close)
	require.NoError(t, engine.Start())
	var live *Player
	engine.WithState(func(state *State) { live = state.Players[0] })
	assert.Nil(t, live.Ratings, "the ratings are the lobby's, not the table's")

	standings := engine.Standings()

	require.Len(t, standings, 2)
	got := standings[0].Player
	assert.NotSame(t, live, got)
	assert.Equal(t, Player{ID: "p1", UserID: userID, Name: "alice"}, *got, "identity only: no cards, no ratings")
}

func standingIDs(e *Engine) []string {
	ids := make([]string, 0)
	for _, s := range e.Standings() {
		ids = append(ids, s.Player.ID)
	}
	return ids
}

func places(standings []Placement) []int {
	out := make([]int, len(standings))
	for i, s := range standings {
		out[i] = s.Place
	}
	return out
}

func drainEvents(ch <-chan Event) []Event {
	var out []Event
	for {
		select {
		case ev := <-ch:
			out = append(out, ev)
			continue
		default:
		}
		return out
	}
}

func TestEngine_SubmitAction_ApplyErrorFinishesTheGame(t *testing.T) {
	t.Parallel()
	players := []*Player{{ID: "p1"}, {ID: "p2"}}
	m := setupMockRules()
	engine := NewEngine(m, players)
	t.Cleanup(engine.Close)

	ch, err := engine.Subscribe()
	require.NoError(t, err)
	require.NoError(t, engine.Start())
	require.Empty(t, drainEvents(ch))

	action := MockAction{name: "Boom"}
	m.On("ValidateAction", mock.Anything, action).Return(nil)
	m.On("ApplyAction", mock.Anything, action).Return(assert.AnError)

	require.ErrorContains(t, engine.SubmitAction(engine.CurrentPlayerID(), action), "apply action")

	engine.WithState(func(state *State) { assert.Equal(t, Finished, state.Phase) })

	events := drainEvents(ch)
	require.Equal(t, []EventType{EventGameEnded}, eventTypes(events),
		"the half-applied move must not be published, but the table has to be told it is over")
	assert.Equal(t, EndReasonRulesError, events[0].Reason)
	assert.Empty(t, events[0].PlayerID, "a half-applied state is not ranked, so it names no winner")
	m.AssertNotCalled(t, "Standings", mock.Anything)
}

func eventTypes(events []Event) []EventType {
	types := make([]EventType, 0, len(events))
	for _, ev := range events {
		types = append(types, ev.Type)
	}
	return types
}

func TestEngine_GameEndedCarriesItsReason(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		keepHandOpen bool
		leave        []string
		want         EndReason
		wantWin      string
	}{
		{
			name:    "the last player standing wins by forfeit",
			leave:   []string{"p2", "p3"},
			want:    EndReasonForfeit,
			wantWin: "p1",
		},
		{
			name:         "a table everybody walked out of is abandoned",
			keepHandOpen: true,
			leave:        []string{"p2", "p3", "p1"},
			want:         EndReasonAbandoned,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			base := setupMockRules()
			base.On("CheckWinCondition", mock.Anything).Return(false).Maybe()
			base.On("Standings", mock.Anything).Return([]*Player{}).Maybe()
			r := &leaveAwareRules{MockRules: base}
			if tt.keepHandOpen {
				r.outcome = LeaveKeepsHandOpen
			}

			engine := NewEngine(r, []*Player{{ID: "p1"}, {ID: "p2"}, {ID: "p3"}})
			t.Cleanup(engine.Close)
			require.NoError(t, engine.Start())

			ch, err := engine.Subscribe()
			require.NoError(t, err)

			for _, id := range tt.leave {
				engine.RemovePlayer(id)
			}

			var ended []Event
			for _, ev := range drainEvents(ch) {
				if ev.Type == EventGameEnded {
					ended = append(ended, ev)
				}
			}
			require.Len(t, ended, 1, "a game ends exactly once")
			assert.Equal(t, tt.want, ended[0].Reason)
			assert.Equal(t, tt.wantWin, ended[0].PlayerID)
		})
	}
}

func TestEngine_RemovePlayer_KeepsHandOpenKeepsTheLastSeatPlaying(t *testing.T) {
	t.Parallel()

	base := setupMockRules()
	base.On("CheckWinCondition", mock.Anything).Return(false)
	r := &leaveAwareRules{MockRules: base, outcome: LeaveKeepsHandOpen}
	r.afterRemoved = func(state *State, _ int) { state.OverrideNextTurn = new(int) }

	engine := NewEngine(r, []*Player{{ID: "p1"}, {ID: "p2"}})
	t.Cleanup(engine.Close)
	require.NoError(t, engine.Start())

	engine.RemovePlayer("p2")

	engine.WithState(func(state *State) {
		assert.Equal(t, Playing, state.Phase, "the rules said the hand is not over")
		assert.Nil(t, state.OverrideNextTurn, "and the override was consumed")
	})
	assert.Equal(t, "p1", engine.CurrentPlayerID())
}

func TestEngine_RemovePlayer_AnOverrideAloneDoesNotKeepTheHandOpen(t *testing.T) {
	t.Parallel()

	base := setupMockRules()
	base.On("CheckWinCondition", mock.Anything).Return(false)
	base.On("Standings", mock.Anything).Return([]*Player{}).Maybe()
	r := &leaveAwareRules{MockRules: base}
	r.afterRemoved = func(state *State, _ int) { state.SetTurn(0) }

	engine := NewEngine(r, []*Player{{ID: "p1"}, {ID: "p2"}})
	t.Cleanup(engine.Close)
	require.NoError(t, engine.Start())

	engine.RemovePlayer("p2")

	assert.True(t, engine.IsFinished())
	assert.Equal(t, EndReasonForfeit, engine.EndReason())
}

func TestEngine_FinishWithoutStandingsFallsBackToASeat(t *testing.T) {
	t.Parallel()

	m := setupMockRules()
	m.On("Standings", mock.Anything).Return([]*Player{})
	m.On("CheckWinCondition", mock.Anything).Return(true)
	engine := NewEngine(m, []*Player{{ID: "p1"}, {ID: "p2"}, {ID: "p3"}})
	t.Cleanup(engine.Close)
	require.NoError(t, engine.Start())

	engine.RemovePlayer("p2")

	snap := engine.Snapshot()
	assert.Equal(t, Finished, snap.Phase)
	assert.Equal(t, "p1", snap.WinnerName)
}

func TestEngine_StartRefusesAnEmptyOrClosedTable(t *testing.T) {
	t.Parallel()

	t.Run("no players", func(t *testing.T) {
		t.Parallel()
		engine := NewEngine(setupMockRules(), nil)
		t.Cleanup(engine.Close)
		require.ErrorContains(t, engine.Start(), "no players")
	})

	t.Run("already closed", func(t *testing.T) {
		t.Parallel()
		engine := NewEngine(setupMockRules(), []*Player{{ID: "p1"}})
		engine.Close()
		require.ErrorContains(t, engine.Start(), "game is closed")
	})

	t.Run("submitting to a closed game", func(t *testing.T) {
		t.Parallel()
		engine := newStartedEngine(t, "p1", "p2")
		current := engine.CurrentPlayerID()
		engine.Close()
		require.ErrorContains(t, engine.SubmitAction(current, MockAction{name: "Move"}), "game is closed")
	})

	t.Run("submitting before the deal", func(t *testing.T) {
		t.Parallel()
		engine := NewEngine(setupMockRules(), []*Player{{ID: "p1"}})
		t.Cleanup(engine.Close)
		require.ErrorContains(t, engine.SubmitAction("p1", MockAction{name: "Move"}), "not in playing phase")
	})
}

func TestEngine_RemovePlayer_OutsideThePlayingPhase(t *testing.T) {
	t.Parallel()

	t.Run("a finished game keeps its standings", func(t *testing.T) {
		t.Parallel()
		engine := newStartedEngine(t, "p1", "p2")
		engine.WithState(func(state *State) { state.Phase = Finished })

		engine.RemovePlayer("p1")

		engine.WithState(func(state *State) {
			assert.Len(t, state.Players, 2, "the result is already recorded")
			assert.Empty(t, state.LeftPlayers)
		})
	})

	t.Run("a waiting table cannot be won by leaving it", func(t *testing.T) {
		t.Parallel()
		m := setupMockRules()
		engine := NewEngine(m, []*Player{{ID: "p1"}, {ID: "p2"}})
		t.Cleanup(engine.Close)

		engine.RemovePlayer("p2")

		snap := engine.Snapshot()
		assert.Equal(t, Waiting, snap.Phase, "nobody wins a hand that was never dealt")
		assert.Empty(t, snap.WinnerName)
		m.AssertNotCalled(t, "CheckWinCondition", mock.Anything)
	})
}

func BenchmarkEngine_Frame(b *testing.B) {
	players := make([]*Player, 4)
	for i := range players {
		players[i] = &Player{ID: fmt.Sprintf("p%d", i)}
	}
	m := setupMockRules()
	engine := NewEngine(m, players)
	defer engine.Close()
	if err := engine.Start(); err != nil {
		b.Fatal(err)
	}

	b.ReportAllocs()
	for b.Loop() {
		_, _, _ = engine.Frame("p0", nil)
	}
}
