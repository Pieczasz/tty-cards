package crazyeight

import (
	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game/shed"
)

type State struct {
	shed.State

	CurrentSuit deck.Suit
}

func IsWild(c deck.Card) bool {
	return c.Rank == deck.Eight
}
