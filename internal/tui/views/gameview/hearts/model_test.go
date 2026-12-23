package hearts

import (
	"slices"
	"strings"
	"uuid"

	"testing"

	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	logic "github.com/Pieczasz/tty-cards/internal/game/hearts"
	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"
	"github.com/Pieczasz/tty-cards/internal/tui/views"
	"github.com/Pieczasz/tty-cards/internal/tui/views/gameview"

	"github.com/Pieczasz/tty-cards/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func testUser() *db.User {
	return &db.User{ID: testutil.UID(1), Username: "alice"}
}

func startedTable(t *testing.T) (*game.Engine, *model) {
	t.Helper()
	players := testutil.NamedPlayers("alice", "bob", "carol", "dave")
	engine := game.NewEngine(&logic.Rules{}, players)
	require.NoError(t, engine.Start())
	t.Cleanup(engine.Close)

	global := router.GlobalContext{
		Player:       lobby.NewPlayer(testUser()),
		LobbyManager: lobby.NewManager(t.Context(), nil, game.NewRegistry()),
		Width:        80,
		Height:       40,
	}
	m, ok := New(global, game.Bind(engine, views.SessionPlayerID(global)), "hearts").(*model)
	require.True(t, ok)
	return engine, m
}

func TestSyncState_LoadsHeartsExtra(t *testing.T) {
	t.Parallel()
	_, m := startedTable(t)

	assert.Equal(t, 1, m.handNumber)
	assert.Contains(t, []logic.Phase{logic.PhasePassing, logic.PhaseTrickPlay}, m.phase)
	assert.Len(t, m.Base.Seats, 4)
	assert.Equal(t, "alice", m.Base.SeatNames()[testutil.SeatID(1)])
	assert.False(t, m.heartsBroken)
}

func TestPassSelection_FollowsTheCardsNotThePositions(t *testing.T) {
	t.Parallel()

	hand := []deck.Card{
		{Rank: deck.Two, Suit: deck.Clubs},
		{Rank: deck.Five, Suit: deck.Hearts},
		{Rank: deck.King, Suit: deck.Spades},
		{Rank: deck.Nine, Suit: deck.Diamonds},
	}
	m := &model{
		Base:         gameview.BaseState{Hand: slices.Clone(hand), MyTurn: true},
		passSelected: map[deck.Card]struct{}{},
		phase:        logic.PhasePassing,
	}

	m.Selected = 1
	m.togglePassSelection()
	m.Selected = 2
	m.togglePassSelection()
	require.Len(t, m.passSelected, 2)

	m.Base.Hand = []deck.Card{hand[2], hand[3], hand[0], hand[1]}
	assert.Equal(t, map[int]struct{}{0: {}, 3: {}}, m.passSelectedIndexes(),
		"the markers move with the cards")

	m.Base.Hand = []deck.Card{hand[0], hand[2]}
	m.prunePassSelection()
	assert.Equal(t, map[deck.Card]struct{}{hand[2]: {}}, m.passSelected)

	m.phase = logic.PhaseTrickPlay
	m.prunePassSelection()
	assert.Empty(t, m.passSelected)
}

func TestSyncState_CopiesTheMapsItKeepsFromTheEngine(t *testing.T) {
	t.Parallel()
	engine, m := startedTable(t)

	engine.WithState(func(state *game.State) {
		s, ok := state.Extra.(*logic.State)
		require.True(t, ok)
		s.TrickCards = map[string]deck.Card{"2": {Rank: deck.Ace, Suit: deck.Spades}}
		s.HandPoints = map[string]int{"1": 4}
		s.CumulativeScores = map[string]int{"1": 40}
	})
	m.syncState()
	require.Equal(t, 4, m.chargedPoints["1"])

	engine.WithState(func(state *game.State) {
		s, ok := state.Extra.(*logic.State)
		require.True(t, ok)
		s.TrickCards["2"] = deck.Card{Rank: deck.Two, Suit: deck.Clubs}
		s.HandPoints["1"] = 999
		s.CumulativeScores["1"] = 999
	})

	assert.Equal(t, deck.Ace, m.trickCards["2"].Rank, "the trick is cloned, not aliased")
	assert.Equal(t, 4, m.chargedPoints["1"])
	assert.Equal(t, 40, m.cumulativeScores["1"])
}

func TestTogglePassSelection_StagesAtMostThreeCards(t *testing.T) {
	t.Parallel()
	_, m := startedTable(t)
	m.phase = logic.PhasePassing
	m.Base.MyTurn = true
	require.GreaterOrEqual(t, len(m.Base.Hand), 5)

	for i := range 4 {
		m.Selected = i
		_, _ = m.Update(tuitest.Key("space"))
	}
	assert.Len(t, m.passSelected, 3, "the fourth card is refused")

	m.Selected = 0
	_, _ = m.Update(tuitest.Key("space"))
	assert.Len(t, m.passSelected, 2, "space on a staged card takes it back")
}

func TestTogglePassSelection_IsInertOutsideThePassPhase(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		phase  logic.Phase
		myTurn bool
	}{
		{name: "during trick play", phase: logic.PhaseTrickPlay, myTurn: true},
		{name: "off turn", phase: logic.PhasePassing, myTurn: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, m := startedTable(t)
			m.phase, m.Base.MyTurn, m.Selected = tc.phase, tc.myTurn, 0

			_, _ = m.Update(tuitest.Key("space"))
			assert.Empty(t, m.passSelected)
		})
	}
}

func TestSubmitPass_RefusesAnythingButThreeCards(t *testing.T) {
	t.Parallel()
	_, m := startedTable(t)
	m.phase = logic.PhasePassing
	m.Base.MyTurn = true
	m.Selected = 0
	_, _ = m.Update(tuitest.Key("space"))

	_, _ = m.Update(tuitest.Key("enter"))
	require.ErrorIs(t, m.ActionErr, errNeedThreeCards)
	assert.Len(t, m.passSelected, 1, "the staging survives a refused pass")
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

	t.Run("between hands only the seat on turn deals", func(t *testing.T) {
		t.Parallel()
		_, m := startedTable(t)
		m.phase = logic.PhaseHandOver
		m.Base.MyTurn = false

		_, cmd := m.Update(tuitest.Key("enter"))
		assert.Nil(t, cmd)
		assert.NoError(t, m.ActionErr, "waiting for another seat is not an error")
	})

	t.Run("off turn nothing is played", func(t *testing.T) {
		t.Parallel()
		_, m := startedTable(t)
		m.phase = logic.PhaseTrickPlay
		m.Base.MyTurn = false

		_, _ = m.Update(tuitest.Key("enter"))
		assert.NoError(t, m.ActionErr, "the play never reaches the engine")
	})
}

func TestHandleKey_CursorAndEscape(t *testing.T) {
	t.Parallel()
	_, m := startedTable(t)

	_, _ = m.Update(tuitest.Key("l"))
	require.Equal(t, 1, m.Selected)
	_, _ = m.Update(tuitest.Key("h"))
	require.Equal(t, 0, m.Selected)
	_, _ = m.Update(tuitest.Key("4"))
	require.Equal(t, 4, m.Selected)

	_, cmd := m.Update(tuitest.Key("esc"))
	require.Nil(t, cmd, "esc asks before forfeiting")
	assert.Contains(t, m.View().Content, "forfeit")
	_, cmd = m.Update(tuitest.Key("y"))
	assert.NotNil(t, cmd, "y leaves the table")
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
	m, ok := New(global, game.Bind(engine, views.SessionPlayerID(global)), "hearts").(*model)
	require.True(t, ok)
	require.True(t, m.Base.MyTurn, "the view has to be bound to the seat on turn")
	return engine, m
}

func TestSubmitPass_RefusalClearsOnceThePassIsMade(t *testing.T) {
	t.Parallel()
	engine, m := tableOnTurn(t)
	require.Equal(t, logic.PhasePassing, m.phase)
	m.Selected = 0
	_, _ = m.Update(tuitest.Key("space"))
	_, _ = m.Update(tuitest.Key("enter"))
	require.ErrorIs(t, m.ActionErr, errNeedThreeCards)

	hero := m.HeroID()
	require.NoError(t, engine.SubmitAction(hero, logic.ActionPassCards{Cards: m.Base.Hand[:3]}))
	m.syncState()

	require.NotEqual(t, hero, m.Base.CurrentPlayerID, "the pass moved the turn on")
	assert.NoError(t, m.ActionErr)
}

func TestSubmitPass_SendsTheThreeStagedCards(t *testing.T) {
	t.Parallel()
	engine, m := tableOnTurn(t)
	require.Equal(t, logic.PhasePassing, m.phase)

	var staged []deck.Card
	for i := range 3 {
		m.Selected = i
		staged = append(staged, m.Base.Hand[i])
		_, _ = m.Update(tuitest.Key("space"))
	}
	_, _ = m.Update(tuitest.Key("enter"))

	require.NoError(t, m.ActionErr)
	assert.Empty(t, m.passSelected, "an accepted pass clears the staging")
	engine.WithState(func(state *game.State) {
		s, ok := state.Extra.(*logic.State)
		require.True(t, ok)
		assert.ElementsMatch(t, staged, s.PendingPasses[m.HeroID()])
	})
}

func TestHandleEnter_PlaysTheCardUnderTheCursor(t *testing.T) {
	t.Parallel()
	_, m := tableOnTurn(t)
	m.phase = logic.PhaseTrickPlay
	card := m.Base.Hand[0]
	m.Selected = 0

	_, _ = m.Update(tuitest.Key("enter"))

	// The engine is still passing: its refusal is the proof the card reached it.
	require.Error(t, m.ActionErr)
	assert.Contains(t, m.Base.Hand, card, "a refused card stays in the hand")
}

func TestHandleEnter_TheSeatOnTurnDealsTheNextHand(t *testing.T) {
	t.Parallel()
	_, m := tableOnTurn(t)
	m.phase = logic.PhaseHandOver

	_, _ = m.Update(tuitest.Key("enter"))

	assert.Error(t, m.ActionErr)
}

func TestUpdate_IgnoresWhatIsNotAKey(t *testing.T) {
	t.Parallel()
	_, m := startedTable(t)
	before := m.Selected

	_, cmd := m.Update(struct{}{})
	assert.Nil(t, cmd)
	assert.Equal(t, before, m.Selected)
}

func playTheLastTrickOfAMoonShot(t *testing.T, engine *game.Engine) {
	t.Helper()
	seats := []string{testutil.SeatID(1), testutil.SeatID(2), testutil.SeatID(3), testutil.SeatID(4)}
	lastCards := []deck.Card{
		{Rank: deck.Ace, Suit: deck.Hearts}, {Rank: deck.Two, Suit: deck.Diamonds},
		{Rank: deck.Three, Suit: deck.Diamonds}, {Rank: deck.Four, Suit: deck.Diamonds},
	}
	engine.WithState(func(state *game.State) {
		s, ok := state.Extra.(*logic.State)
		require.True(t, ok)
		s.Phase = logic.PhaseTrickPlay
		s.PendingPasses = nil
		s.TricksPlayed = 12
		s.HeartsBroken = true
		s.HandPoints = map[string]int{seats[0]: 25}
		for i, p := range state.Players {
			p.Cards = []deck.Card{lastCards[i]}
		}
		state.CurrentTurn = 0
	})
	for i, id := range seats {
		require.NoError(t, engine.SubmitAction(id, logic.ActionPlayCard{Card: lastCards[i]}))
	}
}

func scoreboardRow(t *testing.T, screen, name string) string {
	t.Helper()
	for line := range strings.SplitSeq(screen, "\n") {
		row := strings.Join(strings.Fields(strings.Trim(line, "│ ")), " ")
		if strings.HasPrefix(row, name+" ") && !strings.Contains(row, "shot the moon") {
			return row
		}
	}
	require.Fail(t, "no scoreboard row for "+name)
	return ""
}

func TestView_HandOverAfterAMoonShotShowsWhatEachSeatWasCharged(t *testing.T) {
	t.Parallel()
	engine, m := startedTable(t)
	playTheLastTrickOfAMoonShot(t, engine)
	m.syncState()

	out := tuitest.StripANSI(m.View().Content)

	assert.Contains(t, out, "alice shot the moon: +26 to everyone else")
	assert.Regexp(t, `^alice .* 0 0$`, scoreboardRow(t, out, "alice"))
	for _, charged := range []string{"bob", "carol", "dave"} {
		assert.Regexp(t, `^`+charged+` .* 26 26$`, scoreboardRow(t, out, charged))
	}
}

func TestView_HandOverShowsTheLastTrickAndWhoTookIt(t *testing.T) {
	t.Parallel()
	engine, m := startedTable(t)
	playTheLastTrickOfAMoonShot(t, engine)
	m.syncState()

	out := tuitest.StripANSI(m.View().Content)

	assert.Contains(t, out, "last trick")
	assert.Contains(t, scoreboardRow(t, out, "alice"), "[ A♥] took it")
	assert.Contains(t, scoreboardRow(t, out, "bob"), "[ 2♦]")
	assert.Contains(t, scoreboardRow(t, out, "carol"), "[ 3♦]")
	assert.Contains(t, scoreboardRow(t, out, "dave"), "[ 4♦]")
	assert.NotContains(t, scoreboardRow(t, out, "bob"), "took it")
}

func TestSyncState_NothingStaysChosenOnceTheClockPassed(t *testing.T) {
	t.Parallel()
	engine, m := tableOnTurn(t)
	kept := m.Base.Hand[len(m.Base.Hand)-1]
	m.passSelected[kept] = struct{}{}

	require.NoError(t, engine.SubmitAction(m.HeroID(), logic.ActionPassCards{Cards: m.Base.Hand[:3]}))
	m.syncState()

	require.Equal(t, logic.PhasePassing, m.phase, "the other seats are still passing")
	assert.Empty(t, m.passSelected)
}
