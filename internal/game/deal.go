package game

import (
	"errors"

	"github.com/Pieczasz/tty-cards/internal/deck"
)

func (s *State) Deal(cards []deck.Card, n int) error {
	s.Deck = deck.New(cards)
	s.Deck.Shuffle()
	for _, p := range s.Players {
		hand, ok := s.Deck.DrawN(n)
		if !ok {
			return errors.New("not enough cards to deal")
		}
		p.Cards = hand
	}
	return nil
}
