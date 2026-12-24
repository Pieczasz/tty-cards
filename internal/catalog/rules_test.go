package catalog

import (
	"testing"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/game/gametest"

	crazyeightrules "github.com/Pieczasz/tty-cards/internal/game/crazyeight"
	ginrummyrules "github.com/Pieczasz/tty-cards/internal/game/ginrummy"
	heartsrules "github.com/Pieczasz/tty-cards/internal/game/hearts"
	pokerrules "github.com/Pieczasz/tty-cards/internal/game/poker"
	unorules "github.com/Pieczasz/tty-cards/internal/game/uno"

	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"
)

type moveFunc = func(t *rapid.T, s *game.State) []game.Action

var contracts = map[string]gametest.Game{
	"crazy_eights": {Moves: shedMoves(
		func(c deck.Card, suit deck.Suit) game.Action {
			return crazyeightrules.ActionPlayCard{Card: c, ChosenSuit: suit}
		},
		crazyeightrules.ActionDrawCard{},
	)},
	"uno": {Moves: shedMoves(
		func(c deck.Card, suit deck.Suit) game.Action {
			return unorules.ActionPlayCard{Card: c, ChosenSuit: suit}
		},
		unorules.ActionDrawCard{},
	)},
	"poker":     {Moves: pokerMoves, CardsLeavePlay: true},
	"hearts":    {Moves: heartsMoves, CardsLeavePlay: true},
	"gin_rummy": {Moves: ginRummyMoves, CardsLeavePlay: true},
}

func catalogGames(t *testing.T) []gametest.Game {
	t.Helper()
	out := make([]gametest.Game, 0, len(Games))
	for _, e := range Games {
		g, ok := contracts[e.Slug]
		require.Truef(t, ok, "%q has no candidate moves for the Rules contract", e.Slug)
		g.Module = e.Module
		out = append(out, g)
	}
	return out
}

//nolint:paralleltest // seeds the process-wide crypto/rand
func TestGames_KeepTheRulesContract(t *testing.T) {
	for _, g := range catalogGames(t) {
		t.Run(g.Slug, func(t *testing.T) {
			gametest.RunRules(t, g)
		})
	}
}

//nolint:paralleltest // seeds the process-wide crypto/rand
func TestGames_TimeoutActionIsLegalAmongRandomMoves(t *testing.T) {
	for _, g := range catalogGames(t) {
		t.Run(g.Slug, func(t *testing.T) {
			gametest.SoakAmongRandomMoves(t, g)
		})
	}
}

func shedMoves(play func(deck.Card, deck.Suit) game.Action, draw game.Action) moveFunc {
	suits := []deck.Suit{deck.Spades, deck.Hearts, deck.Diamonds, deck.Clubs}
	return func(_ *rapid.T, s *game.State) []game.Action {
		out := []game.Action{draw}
		for _, c := range s.Players[s.CurrentTurn].Cards {
			if plain := play(c, deck.NoSuit); s.Rules.ValidateAction(s, plain) == nil {
				out = append(out, plain)
				continue
			}
			for _, suit := range suits {
				out = append(out, play(c, suit))
			}
		}
		return out
	}
}

func pokerMoves(_ *rapid.T, s *game.State) []game.Action {
	lo, hi, _ := pokerrules.RaiseBounds(s, s.Players[s.CurrentTurn].ID)
	return []game.Action{
		pokerrules.ActionCheck{},
		pokerrules.ActionCall{},
		pokerrules.ActionRaiseTo{Amount: lo},
		pokerrules.ActionRaiseTo{Amount: hi},
		pokerrules.ActionAllIn{},
		pokerrules.ActionFold{},
		pokerrules.ActionNextHand{},
	}
}

func heartsMoves(t *rapid.T, s *game.State) []game.Action {
	hand := s.Players[s.CurrentTurn].Cards
	out := []game.Action{heartsrules.ActionNextHand{}}
	if len(hand) >= 3 {
		pass := rapid.Permutation(hand).Draw(t, "pass")[:3]
		out = append(out, heartsrules.ActionPassCards{Cards: pass})
	}
	for _, c := range hand {
		out = append(out, heartsrules.ActionPlayCard{Card: c})
	}
	return out
}

func ginRummyMoves(t *rapid.T, s *game.State) []game.Action {
	hand := s.Players[s.CurrentTurn].Cards
	out := []game.Action{ginrummyrules.ActionDrawStock{}, ginrummyrules.ActionDrawDiscard{}}
	for _, c := range hand {
		out = append(out, ginrummyrules.ActionDiscard{Card: c})
	}
	if len(hand) > 0 {
		knock := rapid.SampledFrom(hand).Draw(t, "knock")
		out = append(out, ginrummyrules.ActionKnock{Discard: knock})
	}
	return out
}
