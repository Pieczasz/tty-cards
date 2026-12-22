package gameviewtest_test

import (
	"testing"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/game/gametest"
	"github.com/Pieczasz/tty-cards/internal/game/hearts"
	"github.com/Pieczasz/tty-cards/internal/game/poker"
	"github.com/Pieczasz/tty-cards/internal/game/uno"
	"github.com/Pieczasz/tty-cards/internal/testutil"

	"github.com/stretchr/testify/require"
)

// Hearts has no forfeit: a leaver interrupts the match, which earns no finale.
func (tb table) end(t *testing.T) {
	t.Helper()
	if tb.entry.Slug == "hearts" {
		aliceShootsTheMoonPastAHundred(t, tb)
		return
	}
	everyoneElseLeaves(t, tb)
}

func aliceShootsTheMoonPastAHundred(t *testing.T, tb table) {
	t.Helper()
	engine := tb.engine
	lastCards := []deck.Card{
		{Rank: deck.Ace, Suit: deck.Hearts}, {Rank: deck.Two, Suit: deck.Diamonds},
		{Rank: deck.Three, Suit: deck.Diamonds}, {Rank: deck.Four, Suit: deck.Diamonds},
	}
	engine.WithState(func(state *game.State) {
		s := gametest.Extra[*hearts.State](t, state)
		s.Phase, s.PendingPasses, s.TricksPlayed, s.HeartsBroken = hearts.PhaseTrickPlay, nil, 12, true
		s.HandPoints = map[string]int{testutil.SeatID(1): 25}
		s.CumulativeScores[testutil.SeatID(2)] = 90
		for i, p := range state.Players {
			p.Cards = []deck.Card{lastCards[i]}
		}
		state.CurrentTurn = 0
	})
	for i, c := range lastCards {
		require.NoError(t, engine.SubmitAction(testutil.SeatID(i+1), hearts.ActionPlayCard{Card: c}))
	}
}

func aliceShedsHerLastUnoCard(t *testing.T, tb table) {
	t.Helper()
	engine := tb.engine
	last := deck.Card{Rank: deck.Five, Suit: uno.ColorRed}
	engine.WithState(func(state *game.State) {
		state.CurrentTurn = 0
		state.Discard.Add(last)
		gametest.Extra[*uno.State](t, state).CurrentColor = last.Suit
		state.Players[0].Cards = []deck.Card{last}
		for i, p := range state.Players[1:] {
			p.Cards = p.Cards[:2+i]
		}
	})
	require.NoError(t, engine.SubmitAction(testutil.SeatID(1), uno.ActionPlayCard{Card: last}))
}

func theLastPokerHandIsCalledDown(t *testing.T, tb table) {
	t.Helper()
	engine := tb.engine
	engine.WithState(func(state *game.State) {
		extra := gametest.Extra[*poker.State](t, state)
		extra.HandNumber = extra.HandsTotal
		for i, change := range []int{500, 250, 50, -150, -250, -400} {
			held := extra.Seats[state.Players[i].ID]
			held.Chips = uint(int(held.Chips) + change)
		}
	})
	for !engine.IsFinished() {
		id := engine.CurrentPlayerID()
		if engine.SubmitAction(id, poker.ActionCheck{}) != nil {
			require.NoError(t, engine.SubmitAction(id, poker.ActionCall{}))
		}
	}
}

func everyoneElseLeaves(t *testing.T, tb table) {
	t.Helper()
	for _, p := range tb.engine.Snapshot().Players {
		if p.Name != names[0] {
			tb.engine.RemovePlayer(p.ID)
		}
	}
}
