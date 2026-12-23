package gameviewtest_test

import (
	"slices"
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

func cardsOf(rank deck.Rank, suits ...deck.Suit) []deck.Card {
	cards := make([]deck.Card, len(suits))
	for i, suit := range suits {
		cards[i] = deck.Card{Rank: rank, Suit: suit}
	}
	return cards
}

func TestDoublePress_OnTheLastHeartsPassIsNotAnError(t *testing.T) {
	t.Parallel()
	tb := startTable(t, gameEntry(t, "hearts"))
	leadsTheFirstTrick := slices.Concat(
		cardsOf(deck.Ace, deck.Spades, deck.Diamonds, deck.Hearts), cardsOf(deck.Two, deck.Clubs))
	tb.engine.WithState(func(state *game.State) {
		rest := deck.RemoveEach(deck.Standard(), leadsTheFirstTrick)
		state.Players[0].Cards = slices.Concat(leadsTheFirstTrick, rest[:9])
		for i, p := range state.Players[1:] {
			p.Cards = rest[9+13*i : 9+13*(i+1)]
		}
		state.CurrentTurn = 1
	})
	for _, p := range tb.engine.Snapshot().Players[1:] {
		var first []deck.Card
		tb.engine.WithState(func(state *game.State) {
			first = append(first, state.Players[state.SeatIndex(p.ID)].Cards[:3]...)
		})
		require.NoError(t, tb.engine.SubmitAction(p.ID, hearts.ActionPassCards{Cards: first}))
	}
	m := tb.open(t)
	for _, key := range []string{"space", "right", "space", "right", "space"} {
		_, _ = m.Update(tuitest.Key(key))
	}
	require.Contains(t, m.Screen(), "enter: pass these 3")

	pressEnterTwice(m)

	assert.Contains(t, m.Screen(), "enter play", "the first trick has begun with the two of clubs")
	assert.NotContains(t, m.Screen(), "select exactly 3 cards")
}

func TestDoublePress_OnAWildDrawFourDoesNotOpenThePickerOnTheNextCard(t *testing.T) {
	t.Parallel()
	tb := startTable(t, gameEntry(t, "uno"))
	wild, five := deck.Card{Rank: uno.WildDrawFour, Suit: uno.ColorWild}, deck.Card{Rank: deck.Five, Suit: uno.ColorBlue}
	tb.engine.WithState(func(state *game.State) {
		state.CurrentTurn = 0
		state.Discard.Add(deck.Card{Rank: deck.Nine, Suit: uno.ColorGreen})
		gametest.Extra[*uno.State](t, state).CurrentColor = uno.ColorGreen
		state.Players[0].Cards = []deck.Card{wild, five, five}
	})
	m := tb.open(t)
	_, _ = m.Update(tuitest.Key("enter"))
	require.Contains(t, m.Screen(), "enter pick")

	pressEnterTwice(m)

	require.Contains(t, m.Screen(), "YOUR TURN", "heads up the turn comes straight back")
	assert.NotContains(t, m.Screen(), "enter pick")
}
