package gameviewtest_test

import (
	"testing"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var shedGames = []string{"crazy_eights", "uno"}

func TestShed_DrawOnlyActsOnYourOwnTurn(t *testing.T) {
	t.Parallel()
	for _, slug := range shedGames {
		t.Run(slug, func(t *testing.T) {
			t.Parallel()
			tb := seat(t, gameEntry(t, slug), 3)
			m := tb.openOnTurn(t)

			before := tb.engine.Snapshot().DeckSize
			m.Watch(func() { press(m, "d") })
			require.Equal(t, before-1, tb.engine.Snapshot().DeckSize, "drawing takes a card off the stock")
			require.NotContains(t, m.Screen(), "YOUR TURN", "drawing passes the turn on")

			press(m, "d")
			assert.Equal(t, before-1, tb.engine.Snapshot().DeckSize)
			assert.NotContains(t, m.Screen(), "wait for your turn", "d off-turn must not reach the engine")
		})
	}
}

func TestShed_AnOrdinaryCardIsPlayedStraightAway(t *testing.T) {
	t.Parallel()
	for _, slug := range shedGames {
		t.Run(slug, func(t *testing.T) {
			t.Parallel()
			tb := seat(t, gameEntry(t, slug), 3)
			var hero *game.Player
			tb.engine.WithState(func(state *game.State) {
				top, _ := state.Discard.Peek()
				hero = state.Players[state.CurrentTurn]
				hero.Cards = []deck.Card{top, top}
			})
			m := tb.openOnTurn(t)

			press(m, "enter")
			assert.NotContains(t, m.Screen(), "enter pick", "only a wild opens the picker")
			tb.engine.WithState(func(*game.State) { assert.Len(t, hero.Cards, 1) })
		})
	}
}
