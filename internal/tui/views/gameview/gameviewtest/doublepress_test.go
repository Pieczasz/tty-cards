package gameviewtest_test

import (
	"testing"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/game/gametest"
	"github.com/Pieczasz/tty-cards/internal/game/hearts"
	"github.com/Pieczasz/tty-cards/internal/game/uno"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"
	"github.com/Pieczasz/tty-cards/internal/tui/views/gameview/gameviewtest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func pressEnterTwice(m *gameviewtest.Seat) {
	m.Watch(func() {
		_, _ = m.Update(tuitest.Key("enter"))
		_, _ = m.Update(tuitest.Key("enter"))
	})
}

func TestDoublePress_OnAUnoSkipThatKeepsTheTurnIsNotAnError(t *testing.T) {
	t.Parallel()
	tb := startTable(t, gameEntry(t, "uno"))
	skip, next := deck.Card{Rank: uno.Skip, Suit: uno.ColorRed}, deck.Card{Rank: deck.Two, Suit: uno.ColorRed}
	tb.engine.WithState(func(state *game.State) {
		state.CurrentTurn = 0
		state.Discard.Add(deck.Card{Rank: deck.Five, Suit: uno.ColorRed})
		gametest.Extra[*uno.State](t, state).CurrentColor = uno.ColorRed
		state.Players[0].Cards = []deck.Card{skip, next, next}
	})
	m := tb.open(t)

	pressEnterTwice(m)

	assert.NotContains(t, m.Screen(), "don't have that card")
	assert.Equal(t, 2, tb.engine.Snapshot().Players[0].HandSize, "only the skip was played")
}

func TestDoublePress_OnATakenHeartsTrickIsNotAnError(t *testing.T) {
	t.Parallel()
	tb := startTable(t, gameEntry(t, "hearts"))
	ranks := []deck.Rank{deck.Ace, deck.Two, deck.Three, deck.Four}
	tb.engine.WithState(func(state *game.State) {
		extra := gametest.Extra[*hearts.State](t, state)
		extra.Phase, extra.PendingPasses, extra.TricksPlayed = hearts.PhaseTrickPlay, nil, 3
		state.CurrentTurn = 1
		for i, p := range state.Players {
			p.Cards = []deck.Card{{Rank: ranks[i], Suit: deck.Clubs}, {Rank: ranks[i], Suit: deck.Spades}}
		}
	})
	for i, p := range tb.engine.Snapshot().Players[1:] {
		card := deck.Card{Rank: ranks[i+1], Suit: deck.Clubs}
		require.NoError(t, tb.engine.SubmitAction(p.ID, hearts.ActionPlayCard{Card: card}))
	}
	m := tb.open(t)

	pressEnterTwice(m)

	assert.NotContains(t, m.Screen(), "don't have that card")
	assert.Equal(t, 1, tb.engine.Snapshot().Players[0].HandSize, "the player never saw the next card come up")
}
