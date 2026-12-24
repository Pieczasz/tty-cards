package gameviewtest_test

import (
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/game/gametest"
	"github.com/Pieczasz/tty-cards/internal/game/ginrummy"
	"github.com/Pieczasz/tty-cards/internal/game/hearts"
	"github.com/Pieczasz/tty-cards/internal/game/poker"
	"github.com/Pieczasz/tty-cards/internal/game/uno"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"
	"github.com/Pieczasz/tty-cards/internal/tui/views/gameview/gameviewtest"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func pressBeforeTheTableAnswers(m *gameviewtest.Seat, keys ...string) {
	m.Watch(func() {
		for _, key := range keys {
			_, _ = m.Update(tuitest.Key(key))
		}
	})
}

func pressEnterTwice(m *gameviewtest.Seat) {
	pressBeforeTheTableAnswers(m, "enter", "enter")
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
	synctest.Test(t, func(t *testing.T) {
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

		time.Sleep(theGuardIsOver)
		pressEnterTwice(m)

		require.Contains(t, m.Screen(), "YOUR TURN", "heads up the turn comes straight back")
		assert.NotContains(t, m.Screen(), "enter pick")
	})
}

func (tb table) openOnTurn(t *testing.T) *gameviewtest.Seat {
	t.Helper()
	tb.global.Player = &game.Player{ID: tb.engine.CurrentPlayerID()}
	return tb.open(t)
}

func facingARaise(t *testing.T) (table, *gameviewtest.Seat) {
	t.Helper()
	tb := startTable(t, gameEntry(t, "poker"))
	require.NoError(t, tb.engine.SubmitAction(tb.engine.CurrentPlayerID(), poker.ActionRaiseTo{Amount: 100}))
	return tb, tb.openOnTurn(t)
}

func (tb table) street(t *testing.T) (street poker.Phase) {
	t.Helper()
	tb.engine.WithState(func(state *game.State) { street = gametest.Extra[*poker.State](t, state).Phase })
	return street
}

func TestDoublePress_OnAPokerCallDoesNotCheckAFlopNobodySaw(t *testing.T) {
	t.Parallel()
	tb, m := facingARaise(t)
	caller := tb.engine.CurrentPlayerID()

	pressBeforeTheTableAnswers(m, "c", "c")

	require.Equal(t, poker.PhaseFlop, tb.street(t))
	assert.Equal(t, caller, tb.engine.CurrentPlayerID(), "the second press checked the flop")

	_, _ = m.Update(tuitest.Key("c"))
	assert.NotEqual(t, caller, tb.engine.CurrentPlayerID(), "once the flop is up the same key checks it")
}

func TestDoublePress_NoPokerPromptOpensOnAStreetNobodySaw(t *testing.T) {
	t.Parallel()
	for key, prompt := range map[string]string{"a": "All in for", "r": "BET"} {
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			_, m := facingARaise(t)

			_, _ = m.Update(tuitest.Key("c"))
			_, _ = m.Update(tuitest.Key(key))
			assert.NotContains(t, m.Screen(), prompt)
			_, _ = m.Update(m.Listen()())

			assert.NotContains(t, m.Screen(), prompt)
			_, _ = m.Update(tuitest.Key(key))
			assert.Contains(t, m.Screen(), prompt, "the same key opens it on the flop")
		})
	}
}

func TestDoublePress_APokerMoveIsNotLostWhenItsEventIs(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		tb, m := facingARaise(t)
		caller := tb.engine.CurrentPlayerID()
		armed, ok := m.Init()().(tea.BatchMsg)
		require.True(t, ok)
		clockTick := armed[len(armed)-1]

		_, _ = m.Update(tuitest.Key("c"))
		_, _ = m.Update(clockTick())
		_, _ = m.Update(tuitest.Key("c"))

		assert.NotEqual(t, caller, tb.engine.CurrentPlayerID(), "a second of the turn clock shows the flop, and the key checks it")
	})
}

func TestDoublePress_AfterAGinDrawDoesNotThrowACardFromAHandNobodySaw(t *testing.T) {
	t.Parallel()
	for name, burst := range map[string][]string{
		"draw and discard": {"s", "enter"},
		"draw and knock":   {"s", "k"},
		"draw twice":       {"s", "s"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tb := startTable(t, gameEntry(t, "gin_rummy"))
			drawer := tb.engine.CurrentPlayerID()
			m := tb.openOnTurn(t)

			pressBeforeTheTableAnswers(m, burst...)

			tb.engine.WithState(func(state *game.State) {
				assert.Len(t, state.Players[state.SeatIndex(drawer)].Cards, 11, "only the draw was played")
				assert.Equal(t, ginrummy.PhaseAwaitingDiscard, gametest.Extra[*ginrummy.State](t, state).Phase)
			})
			assert.Contains(t, m.Screen(), "enter discard")
			assert.NotContains(t, m.Screen(), "already", "the second key is dropped without a complaint")

			_, _ = m.Update(tuitest.Key("enter"))
			assert.NotEqual(t, drawer, tb.engine.CurrentPlayerID(), "with the drawn card on screen enter discards")
		})
	}
}
