package ginrummy

import (
	"testing"
	"uuid"

	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	logic "github.com/Pieczasz/tty-cards/internal/game/ginrummy"
	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"
	"github.com/Pieczasz/tty-cards/internal/tui/views"

	"github.com/Pieczasz/tty-cards/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func testUser() *db.User {
	return &db.User{ID: testutil.UID(1), Username: "alice"}
}

func startedTable(t *testing.T) (*game.Engine, *model) {
	t.Helper()
	engine := game.NewEngine(&logic.Rules{}, testutil.NamedPlayers("alice", "bob"))
	require.NoError(t, engine.Start())
	t.Cleanup(engine.Close)

	global := router.GlobalContext{
		Player:       lobby.NewPlayer(testUser()),
		LobbyManager: lobby.NewManager(t.Context(), nil, game.NewRegistry()),
		Width:        80,
		Height:       40,
	}
	m, ok := New(global, game.Bind(engine, views.SessionPlayerID(global)), "gin_rummy").(*model)
	require.True(t, ok)
	return engine, m
}

func TestSyncState_LoadsGinExtra(t *testing.T) {
	t.Parallel()
	_, m := startedTable(t)

	assert.Equal(t, 1, m.handNumber)
	assert.Equal(t, logic.PhaseAwaitingDraw, m.phase)
	assert.Len(t, m.Base.Hand, 10)
	assert.Len(t, m.Base.SeatOrder(), 2)
	assert.Equal(t, "alice", m.Base.SeatNames()[testutil.SeatID(1)])
	assert.Equal(t, 31, m.Base.DeckSize)
}

func TestSyncState_CopiesEverythingItKeepsFromTheEngine(t *testing.T) {
	t.Parallel()
	engine, m := startedTable(t)

	engine.WithState(func(state *game.State) {
		s, ok := state.Extra.(*logic.State)
		require.True(t, ok)
		s.CumulativeScores = map[string]int{"1": 11, "2": 22}
		s.LastHandResult = &logic.HandResult{
			ScoreDelta:       7,
			Winner:           "1",
			DefenderDeadwood: []deck.Card{{Rank: deck.King, Suit: deck.Spades}},
			KnockerMelds:     [][]deck.Card{{{Rank: deck.Two, Suit: deck.Spades}}},
			KnockerDeadwood:  []deck.Card{{Rank: deck.Nine, Suit: deck.Hearts}},
		}
	})
	m.syncState()
	require.Equal(t, 11, m.cumulativeScores["1"])
	require.Equal(t, 7, m.lastHandResult.ScoreDelta)

	engine.WithState(func(state *game.State) {
		s, ok := state.Extra.(*logic.State)
		require.True(t, ok)
		s.CumulativeScores["1"] = 999
		s.LastHandResult.ScoreDelta = 999
		s.LastHandResult.DefenderDeadwood[0] = deck.Card{Rank: deck.Ace, Suit: deck.Clubs}
		s.LastHandResult.KnockerMelds[0][0] = deck.Card{Rank: deck.Ace, Suit: deck.Clubs}
		s.LastHandResult.KnockerDeadwood[0] = deck.Card{Rank: deck.Ace, Suit: deck.Clubs}
	})

	assert.Equal(t, 11, m.cumulativeScores["1"], "the score map is cloned, not aliased")
	assert.Equal(t, 7, m.lastHandResult.ScoreDelta)
	assert.Equal(t, deck.King, m.lastHandResult.DefenderDeadwood[0].Rank, "deadwood is cloned too")
	assert.Equal(t, deck.Two, m.lastHandResult.KnockerMelds[0][0].Rank, "and so is every meld")
	assert.Equal(t, deck.Nine, m.lastHandResult.KnockerDeadwood[0].Rank, "and the knocker's deadwood")
}

func TestHandleKnock_OnlyFiresWhenAKnockIsLegal(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name      string
		myTurn    bool
		phase     logic.Phase
		wantReach bool
	}{
		{name: "off turn", myTurn: false, phase: logic.PhaseAwaitingDiscard},
		{name: "before drawing", myTurn: true, phase: logic.PhaseAwaitingDraw},
		{name: "on turn holding eleven", myTurn: true, phase: logic.PhaseAwaitingDiscard, wantReach: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, m := startedTable(t)
			m.Base.MyTurn = tc.myTurn
			m.phase = tc.phase
			m.Selected = 0

			_, _ = m.Update(tuitest.Key("k"))
			if tc.wantReach {
				// The seat holds ten cards: the engine's refusal is the proof the key reached it.
				assert.Error(t, m.ActionErr)
				return
			}
			assert.NoError(t, m.ActionErr, "the key must not reach the engine")
		})
	}
}

func TestDrawKeys_OnlyActOnYourOwnTurn(t *testing.T) {
	t.Parallel()

	for _, key := range []string{"s", "t"} {
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			_, m := startedTable(t)
			m.Base.MyTurn = false

			_, _ = m.Update(tuitest.Key(key))
			require.NoError(t, m.ActionErr, "an off-turn draw never reaches the engine")

			m.Base.MyTurn = true
			m.phase = logic.PhaseAwaitingDraw
			_, _ = m.Update(tuitest.Key(key))
			m.syncState()
			assert.True(t, m.phase == logic.PhaseAwaitingDiscard || m.ActionErr != nil,
				"on turn the draw either lands or is rejected, but it is not swallowed")
		})
	}
}

func TestHandleEnter_MeansWhateverTheScreenSays(t *testing.T) {
	t.Parallel()

	t.Run("a finished match leaves the table", func(t *testing.T) {
		t.Parallel()
		_, m := startedTable(t)
		m.Base.Phase = game.Finished

		_, cmd := m.Update(tuitest.Key("enter"))
		assert.NotNil(t, cmd)
	})

	t.Run("between hands only the dealer deals", func(t *testing.T) {
		t.Parallel()
		_, m := startedTable(t)
		m.phase = logic.PhaseHandOver
		m.Base.MyTurn = false

		_, cmd := m.Update(tuitest.Key("enter"))
		assert.Nil(t, cmd)
		assert.NoError(t, m.ActionErr, "waiting for the other seat is not an error")
	})

	t.Run("before drawing there is nothing to discard", func(t *testing.T) {
		t.Parallel()
		_, m := startedTable(t)
		m.Base.MyTurn = true
		m.phase = logic.PhaseAwaitingDraw

		_, _ = m.Update(tuitest.Key("enter"))
		assert.NoError(t, m.ActionErr, "the discard never reaches the engine")
	})
}

func TestHandleKey_EscapeAsksThenLeavesTheTable(t *testing.T) {
	t.Parallel()
	_, m := startedTable(t)

	_, cmd := m.Update(tuitest.Key("esc"))
	require.Nil(t, cmd, "esc asks before forfeiting")
	assert.Contains(t, m.View().Content, "forfeit")
	_, cmd = m.Update(tuitest.Key("y"))
	assert.NotNil(t, cmd)
}

func TestInit_ArmsBothTheFeedAndTheClock(t *testing.T) {
	t.Parallel()
	_, m := startedTable(t)
	assert.NotNil(t, m.Init())
}

func tableOnTurn(t *testing.T) (*game.Engine, *model) {
	t.Helper()
	engine, _ := startedTable(t)

	id, err := uuid.Parse(engine.CurrentPlayerID())
	require.NoError(t, err)
	global := router.GlobalContext{
		Player:       lobby.NewPlayer(&db.User{ID: id, Username: "hero"}),
		LobbyManager: lobby.NewManager(t.Context(), nil, game.NewRegistry()),
		Width:        80,
		Height:       40,
	}
	m, ok := New(global, game.Bind(engine, views.SessionPlayerID(global)), "gin_rummy").(*model)
	require.True(t, ok)
	require.True(t, m.Base.MyTurn, "the view has to be bound to the seat on turn")
	return engine, m
}

func TestHandleEnter_DiscardsTheCardUnderTheCursor(t *testing.T) {
	t.Parallel()
	_, m := tableOnTurn(t)

	_, _ = m.Update(tuitest.Key("s"))
	m.syncState()
	require.NoError(t, m.ActionErr)
	require.Equal(t, logic.PhaseAwaitingDiscard, m.phase)
	require.Len(t, m.Base.Hand, 11)

	m.Selected = 0
	discard := m.Base.Hand[0]
	_, _ = m.Update(tuitest.Key("enter"))
	m.syncState()

	require.NoError(t, m.ActionErr)
	assert.Len(t, m.Base.Hand, 10)
	assert.NotContains(t, m.Base.Hand, discard)
	assert.Equal(t, discard, m.Base.TopDiscard, "the card lands on the pile")
	assert.False(t, m.Base.MyTurn, "and the turn passes on")
}

func TestHandleEnter_TheSeatOnTurnDealsTheNextHand(t *testing.T) {
	t.Parallel()
	_, m := tableOnTurn(t)
	m.phase = logic.PhaseHandOver

	_, _ = m.Update(tuitest.Key("enter"))

	assert.Error(t, m.ActionErr)
}

func TestHandleEnter_ASecondEnterDoesNotDealAgain(t *testing.T) {
	t.Parallel()
	engine, m := tableOnTurn(t)
	engine.WithState(func(state *game.State) {
		s, ok := state.Extra.(*logic.State)
		require.True(t, ok)
		s.Phase = logic.PhaseHandOver
		s.FirstActor = state.CurrentTurn
	})
	m.syncState()
	require.Equal(t, logic.PhaseHandOver, m.phase)

	_, _ = m.Update(tuitest.Key("enter"))
	require.NoError(t, m.ActionErr, "the first enter deals")
	_, _ = m.Update(tuitest.Key("enter"))

	require.NoError(t, m.ActionErr, "the second enter is a no-op in the new hand's draw phase")
	assert.Equal(t, logic.PhaseAwaitingDraw, m.phase)
	assert.Equal(t, 2, m.handNumber)
}

func TestView_AForfeitKeepsTheLeaverOnTheScoreboard(t *testing.T) {
	t.Parallel()
	engine, m := startedTable(t)
	bob := testutil.SeatID(2)
	engine.WithState(func(state *game.State) {
		s, ok := state.Extra.(*logic.State)
		require.True(t, ok)
		s.CumulativeScores[bob] = 8
	})
	engine.RemovePlayer(bob)
	m.syncState()
	require.Equal(t, game.Finished, m.Base.Phase)
	require.Equal(t, game.EndReasonForfeit, m.Base.EndReason)

	out := tuitest.StripANSI(m.View().Content)
	assert.Contains(t, out, "MATCH COMPLETE - alice wins")
	assert.Contains(t, out, "bob left the table", "the screen says why the match ended")
	assert.Regexp(t, `alice\s+0`, out)
	assert.Regexp(t, `bob\s+8`, out, "the leaver keeps their row and their total")
}

func TestUpdate_IgnoresWhatIsNotAKey(t *testing.T) {
	t.Parallel()
	_, m := startedTable(t)

	_, cmd := m.Update(struct{}{})
	assert.Nil(t, cmd)
	assert.NoError(t, m.ActionErr)
}
