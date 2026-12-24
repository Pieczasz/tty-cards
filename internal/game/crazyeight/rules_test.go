package crazyeight

import (
	"testing"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/game/gametest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func createTestState() *game.State {
	rules := &Rules{}
	players := []*game.Player{{ID: "p1", Cards: []deck.Card{
		{Rank: deck.Two, Suit: deck.Spades},
		{Rank: deck.King, Suit: deck.Hearts},
		{Rank: deck.Eight, Suit: deck.Diamonds},
	}}}
	state := game.NewState(rules, players, deck.Standard())
	state.Extra = &State{CurrentSuit: deck.Spades}
	state.Discard = deck.New([]deck.Card{{Rank: deck.Nine, Suit: deck.Spades}})
	state.CurrentTurn = 0
	return state
}

func TestRules_ValidateAction_PlayCard(t *testing.T) {
	t.Parallel()

	t.Run("valid matching suit", func(t *testing.T) {
		t.Parallel()
		state := createTestState()
		rules := &Rules{}
		action := ActionPlayCard{Card: deck.Card{Rank: deck.Two, Suit: deck.Spades}}

		err := rules.ValidateAction(state, action)
		require.NoError(t, err)
	})

	t.Run("valid matching rank", func(t *testing.T) {
		t.Parallel()
		state := createTestState()
		state.Discard = deck.New([]deck.Card{{Rank: deck.King, Suit: deck.Clubs}})
		rules := &Rules{}
		action := ActionPlayCard{Card: deck.Card{Rank: deck.King, Suit: deck.Hearts}}

		err := rules.ValidateAction(state, action)
		require.NoError(t, err)
	})

	t.Run("valid eight wildcard", func(t *testing.T) {
		t.Parallel()
		state := createTestState()
		rules := &Rules{}
		action := ActionPlayCard{
			Card:       deck.Card{Rank: deck.Eight, Suit: deck.Diamonds},
			ChosenSuit: deck.Clubs,
		}

		err := rules.ValidateAction(state, action)
		require.NoError(t, err)
	})

	t.Run("invalid mismatch", func(t *testing.T) {
		t.Parallel()
		state := createTestState()
		rules := &Rules{}
		action := ActionPlayCard{Card: deck.Card{Rank: deck.King, Suit: deck.Hearts}}

		err := rules.ValidateAction(state, action)
		require.ErrorContains(t, err, "card doesn't match top discard")
	})
}

func TestRules_ApplyAction(t *testing.T) {
	t.Parallel()

	t.Run("card that matches rank or suit", func(t *testing.T) {
		t.Parallel()
		state := createTestState()
		rules := &Rules{}
		action := ActionPlayCard{Card: deck.Card{Rank: deck.Two, Suit: deck.Spades}}

		rules.ApplyAction(state, action)

		extra := gametest.Extra[*State](t, state)

		assert.Equal(t, deck.Spades, extra.CurrentSuit)
		assert.Len(t, state.Players[0].Cards, 2)

		top, _ := state.Discard.Peek()
		assert.Equal(t, deck.Two, top.Rank)
		assert.Equal(t, deck.Spades, top.Suit)
	})

	t.Run("an eight changes the current suit and moves to the discard", func(t *testing.T) {
		t.Parallel()
		state := createTestState()
		state.Players[0].Cards = []deck.Card{{Rank: deck.Eight, Suit: deck.Diamonds}, {Rank: deck.King, Suit: deck.Hearts}}
		rules := &Rules{}
		action := ActionPlayCard{Card: deck.Card{Rank: deck.Eight, Suit: deck.Diamonds}, ChosenSuit: deck.Clubs}

		rules.ApplyAction(state, action)

		extra := gametest.Extra[*State](t, state)

		assert.Equal(t, deck.Clubs, extra.CurrentSuit)
		assert.Len(t, state.Players[0].Cards, 1)
	})
}

func TestRules_Init(t *testing.T) {
	t.Parallel()
	rules := &Rules{}

	state := createTestState()
	err := rules.OnGameStart(state)
	require.NoError(t, err)

	assert.Len(t, state.Players[0].Cards, 7, "the deal replaces whatever the seat held")
	assert.Equal(t, 52, gametest.CardsInPlay(state))

	top, ok := state.Discard.Peek()
	require.True(t, ok, "the game opens a discard pile")
	assert.Equal(t, top.Suit, gametest.Extra[*State](t, state).CurrentSuit)
}

func TestRules_ApplyAction_ShedsOneCopyOfADuplicate(t *testing.T) {
	t.Parallel()
	state := createTestState()
	card := deck.Card{Rank: deck.Two, Suit: deck.Spades}
	state.Players[0].Cards = []deck.Card{card, card, {Rank: deck.King, Suit: deck.Hearts}}

	(&Rules{}).ApplyAction(state, ActionPlayCard{Card: card})

	assert.Equal(t, []deck.Card{card, {Rank: deck.King, Suit: deck.Hearts}}, state.Players[0].Cards)
}

func TestRules_OnGameStart_NeverOpensOnAnEight(t *testing.T) {
	t.Parallel()
	rules := &Rules{}

	stockBottomToTop := []deck.Card{
		{Rank: deck.Seven, Suit: deck.Clubs},
		{Rank: deck.Four, Suit: deck.Hearts},
		{Rank: deck.Eight, Suit: deck.Spades},
		{Rank: deck.Eight, Suit: deck.Diamonds},
	}
	state := game.NewState(rules, []*game.Player{{ID: "p1"}, {ID: "p2"}}, nil)
	state.Deck = deck.New(stockBottomToTop)

	require.NoError(t, openTable(state))

	top, ok := state.Discard.Peek()
	require.True(t, ok)
	assert.NotEqual(t, deck.Eight, top.Rank, "opened on %v", top)
	assert.Equal(t, top.Suit, gametest.Extra[*State](t, state).CurrentSuit)
	assert.Equal(t, len(stockBottomToTop), state.Deck.Size()+state.Discard.Size(),
		"the skipped eights go back into the stock")
}

func TestRules_TableSize(t *testing.T) {
	t.Parallel()
	assert.Equal(t, 2, MinPlayers, "crazy eights needs somebody to play against")
	assert.Equal(t, 6, MaxPlayers)
}

func TestRules_ValidateAction_EightNeedsARealSuit(t *testing.T) {
	t.Parallel()
	rules := &Rules{}
	eight := deck.Card{Rank: deck.Eight, Suit: deck.Diamonds}

	for _, suit := range []deck.Suit{deck.NoSuit, deck.Suit(200)} {
		state := createTestState()
		state.Players[0].Cards = append(state.Players[0].Cards, eight)

		err := rules.ValidateAction(state, ActionPlayCard{Card: eight, ChosenSuit: suit})

		require.ErrorContains(t, err, "must choose a suit when playing an eight",
			"suit %d", suit)
	}
}

func TestRules_AfterPlayerRemoved_LeavesTheCursorAlone(t *testing.T) {
	t.Parallel()
	state := suite.Table(t, 3, 3, 3)
	state.CurrentTurn = 1

	outcome, err := (&Rules{}).AfterPlayerRemoved(state, 0)

	require.NoError(t, err)
	assert.Equal(t, game.LeaveSettled, outcome)

	assert.Equal(t, 1, state.CurrentTurn)
	assert.Nil(t, state.OverrideNextTurn)
}

func TestRules_OnGameStart_AllEightsCannotOpen(t *testing.T) {
	t.Parallel()
	state := game.NewState(&Rules{}, []*game.Player{{ID: "a"}, {ID: "b"}}, []deck.Card{
		{Rank: deck.Eight, Suit: deck.Spades},
		{Rank: deck.Eight, Suit: deck.Hearts},
	})

	err := openTable(state)

	require.ErrorContains(t, err, "not enough cards to start")
	assert.Equal(t, 2, state.Deck.Size(), "the stock comes back whole")
}
