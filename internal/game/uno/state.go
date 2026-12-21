package uno

import (
	"slices"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game/shed"
)

const (
	Clockwise        int8 = 1
	Counterclockwise int8 = -1
)

type State struct {
	shed.State

	CurrentColor deck.Suit
	Direction    int8

	leaverWasOnTurn bool
}

func IsWild(c deck.Card) bool {
	return c.Rank == Wild || c.Rank == WildDrawFour
}

func hasColor(hand []deck.Card, color deck.Suit) bool {
	return slices.ContainsFunc(hand, func(c deck.Card) bool { return !IsWild(c) && c.Suit == color })
}
