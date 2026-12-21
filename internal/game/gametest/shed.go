// Package gametest holds the rules tests more than one game has to pass.
//
//nolint:thelper // the case functions are subtest bodies, not helpers: a failure belongs on their own line
package gametest

import (
	"fmt"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/game/shed"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type ShedRules interface {
	game.Rules
	game.PlayerLeaveHandler
}

type Shed struct {
	Rules     ShedRules
	Deck      func() []deck.Card
	NewExtra  func(top deck.Card) any
	ShedState func(extra any) *shed.State
	Opens     func(deck.Card) bool
	Play      func(card deck.Card, suit deck.Suit) game.Action
	Draw      game.Action
}

func (s Shed) Table(t testing.TB, hands ...int) *game.State {
	t.Helper()
	stock := deck.New(s.Deck())
	stock.Shuffle()

	state := game.NewState(s.Rules, dealHands(t, stock, hands), nil)
	state.Deck = stock
	top, err := shed.OpenDiscard(state, s.Opens)
	require.NoError(t, err, "fixture deck ran out before a card could open the discard")
	state.Extra = s.NewExtra(top)
	return state
}

func dealHands(t testing.TB, stock *deck.Pile, hands []int) []*game.Player {
	t.Helper()
	players := make([]*game.Player, 0, len(hands))
	for i, n := range hands {
		cards, ok := stock.DrawN(n)
		require.True(t, ok, "fixture deck must hold %d cards", n)
		players = append(players, &game.Player{ID: fmt.Sprintf("p%d", i+1), Cards: cards})
	}
	return players
}

func CardsInPlay(state *game.State) int {
	total := state.Deck.Size() + state.Discard.Size()
	for _, p := range state.Players {
		total += len(p.Cards)
	}
	return total
}

func Places(standings []game.Standing) []int {
	out := make([]int, len(standings))
	for i, s := range standings {
		out[i] = s.Place
	}
	return out
}

func RunShed(t *testing.T, s Shed) {
	t.Helper()
	cases := []struct {
		name string
		run  func(t *testing.T, s Shed)
	}{
		{"standings rank by fewest cards", standingsRankByFewestCards},
		{"standings ties are stable", standingsTiesAreStable},
		{"tied seats share a place", tiedSeatsShareAPlace},
		{"a leaver's cards go back to the stock", leaverCardsGoBack},
		{"an unknown leaver changes nothing", unknownLeaverChangesNothing},
		{"a leave clears stale passes", leaveClearsStalePasses},
		{"a deadlock needs every seat to pass", deadlockNeedsEverySeat},
		{"an emptied hand wins", emptyHandWins},
		{"an empty table is not a deadlock", emptyTableIsNotADeadlock},
		{"a draw needs no discard", drawNeedsNoDiscard},
		{"the timeout move draws", timeoutDraws},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			c.run(t, s)
		})
	}
}

func standingsRankByFewestCards(t *testing.T, s Shed) {
	standings := s.Rules.Standings(s.Table(t, 5, 1, 3))

	require.Len(t, standings, 3)
	assert.Equal(t, "p2", standings[0].Player.ID, "one card is the best position")
	assert.Equal(t, "p3", standings[1].Player.ID)
	assert.Equal(t, "p1", standings[2].Player.ID, "five cards is the worst")
	assert.Equal(t, []int{1, 2, 3}, Places(standings))
}

func standingsTiesAreStable(t *testing.T, s Shed) {
	state := s.Table(t, 2, 2, 2)

	first, second := s.Rules.Standings(state), s.Rules.Standings(state)

	require.Len(t, first, 3)
	for i := range first {
		assert.Equal(t, first[i].Player.ID, second[i].Player.ID, "position %d must not move between calls", i)
	}
}

func tiedSeatsShareAPlace(t *testing.T, s Shed) {
	players := []*game.Player{{ID: "p1"}, {ID: "p2"}, {ID: "p3"}}
	engine := game.NewEngine(s.Rules, players)
	require.NoError(t, engine.Start())
	t.Cleanup(engine.Close)

	engine.WithState(func(state *game.State) {
		state.Players[0].Cards = state.Players[0].Cards[:3]
		state.Players[1].Cards = state.Players[1].Cards[:3]
		state.Players[2].Cards = state.Players[2].Cards[:1]
	})

	standings := engine.Standings()
	require.Len(t, standings, 3)
	assert.Equal(t, "p3", standings[0].Player.ID, "one card is the best position")
	assert.Equal(t, []int{1, 2, 2}, Places(standings), "equal card counts are one place, not two")
}

func leaverCardsGoBack(t *testing.T, s Shed) {
	state := s.Table(t, 3, 6)
	before, stockBefore := CardsInPlay(state), state.Deck.Size()

	s.Rules.OnPlayerLeave(state, "p2")

	assert.Equal(t, before, CardsInPlay(state), "leaving must not create or destroy cards")
	assert.Equal(t, stockBefore+6, state.Deck.Size(), "the leaver's six cards go back")
	assert.Empty(t, state.Players[1].Cards, "the leaver keeps no cards")
	assert.Len(t, state.Players[0].Cards, 3, "everyone else keeps their hand")
}

func unknownLeaverChangesNothing(t *testing.T, s Shed) {
	state := s.Table(t, 3, 3)
	before, stockBefore := CardsInPlay(state), state.Deck.Size()

	s.Rules.OnPlayerLeave(state, "nobody")

	assert.Equal(t, before, CardsInPlay(state))
	assert.Equal(t, stockBefore, state.Deck.Size())
}

func leaveClearsStalePasses(t *testing.T, s Shed) {
	state := s.Table(t, 3, 3, 3)
	counter := s.ShedState(state.Extra)

	counter.Passes = 2
	s.Rules.OnPlayerLeave(state, "p3")
	state.Players = state.Players[:2]

	assert.Zero(t, counter.Passes, "the count measured a table that no longer exists")
	assert.False(t, s.Rules.CheckWinCondition(state), "nobody passed, so nothing is deadlocked")
}

func deadlockNeedsEverySeat(t *testing.T, s Shed) {
	state := s.Table(t, 3, 5, 1)
	counter := s.ShedState(state.Extra)

	for passes := range len(state.Players) {
		counter.Passes = passes
		assert.False(t, s.Rules.CheckWinCondition(state),
			"%d of %d seats passed is not a deadlock", passes, len(state.Players))
	}

	counter.Passes = len(state.Players)
	assert.True(t, s.Rules.CheckWinCondition(state), "every seat passing ends the hand")
}

func emptyHandWins(t *testing.T, s Shed) {
	assert.True(t, s.Rules.CheckWinCondition(s.Table(t, 0, 3, 3)))
}

func emptyTableIsNotADeadlock(t *testing.T, s Shed) {
	state := s.Table(t)
	s.ShedState(state.Extra).Passes = 3

	assert.False(t, s.Rules.CheckWinCondition(state), "no seats means no hand to deadlock")
}

func drawNeedsNoDiscard(t *testing.T, s Shed) {
	state := s.Table(t, 3, 3)
	state.Discard = deck.New(nil)

	require.NoError(t, s.Rules.ValidateAction(state, s.Draw))
	assert.Error(t, s.Rules.ValidateAction(state, s.Play(state.Players[0].Cards[0], deck.NoSuit)),
		"a card still needs something to match against")
}

func timeoutDraws(t *testing.T, s Shed) {
	state := s.Table(t, 3, 3)
	assert.Equal(t, s.Draw, s.Rules.TimeoutAction(state))
	assert.NoError(t, s.Rules.ValidateAction(state, s.Rules.TimeoutAction(state)))
}
