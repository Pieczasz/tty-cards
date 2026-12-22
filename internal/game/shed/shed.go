// Package shed is the rules the shedding games, crazy eights and uno, share.
package shed

import (
	"errors"
	"slices"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
)

type State struct {
	Passes int
}

func ValidatePlay(state *game.State, card deck.Card, match func(top deck.Card) error) error {
	top, ok := state.Discard.Peek()
	if !ok {
		return errors.New("no cards in discard pile")
	}
	if !slices.Contains(state.Players[state.CurrentTurn].Cards, card) {
		return errors.New("you don't have that card")
	}
	return match(top)
}

func OpenDiscard(state *game.State, canOpen func(deck.Card) bool) (deck.Card, error) {
	var setAside []deck.Card
	for {
		card, ok := state.Deck.Draw()
		if !ok {
			state.Deck.Add(setAside...)
			return deck.Card{}, errors.New("not enough cards to start")
		}
		if canOpen(card) {
			state.Discard = deck.New([]deck.Card{card})
			shuffleIntoStock(state, setAside)
			return card, nil
		}
		setAside = append(setAside, card)
	}
}

func shuffleIntoStock(state *game.State, cards []deck.Card) {
	if len(cards) == 0 {
		return
	}
	state.Deck.Add(cards...)
	state.Deck.Shuffle()
}

func (s *State) PlayCard(state *game.State, card deck.Card) {
	player := state.Players[state.CurrentTurn]
	player.Cards = deck.RemoveOne(player.Cards, card)
	state.Discard.Add(card)
	s.Passes = 0
}

func (s *State) DrawCards(state *game.State, player *game.Player, count int) {
	s.recordDraw(drawInto(state, player, count))
}

func (s *State) recordDraw(drewAnyCard bool) {
	if drewAnyCard {
		s.Passes = 0
		return
	}
	s.Passes++
}

func drawInto(state *game.State, player *game.Player, count int) (drewAnyCard bool) {
	for range count {
		card, ok := drawOne(state)
		if !ok {
			break
		}
		player.Cards = append(player.Cards, card)
		drewAnyCard = true
	}
	return drewAnyCard
}

func drawOne(state *game.State) (deck.Card, bool) {
	refillEmptyStockFromDiscard(state)
	return state.Deck.Draw()
}

func refillEmptyStockFromDiscard(state *game.State) {
	if !state.Deck.IsEmpty() {
		return
	}
	cardInPlay, ok := state.Discard.Draw()
	if !ok {
		return
	}
	state.Deck.Add(state.Discard.Cards()...)
	state.Deck.Shuffle()
	state.Discard = deck.New([]deck.Card{cardInPlay})
}

func (s *State) HandEmptyOrAllPassed(state *game.State) bool {
	if slices.ContainsFunc(state.Players, func(p *game.Player) bool { return len(p.Cards) == 0 }) {
		return true
	}
	return len(state.Players) > 0 && s.Passes >= len(state.Players)
}

func (s *State) Leave(state *game.State, playerID string) {
	s.Passes = 0
	returnHandToStock(state, playerID)
}

func returnHandToStock(state *game.State, playerID string) {
	i := slices.IndexFunc(state.Players, func(p *game.Player) bool { return p.ID == playerID })
	if i < 0 {
		return
	}
	leaver := state.Players[i]
	state.Deck.Add(leaver.Cards...)
	leaver.Cards = nil
	state.Deck.Shuffle()
}

func Standings(state *game.State) []game.Standing {
	return game.RankByLowestScore(state, cardsHeld)
}

func cardsHeld(p *game.Player) int { return len(p.Cards) }
