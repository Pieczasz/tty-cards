package uno

import (
	"testing"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/game/gametest"
	"github.com/Pieczasz/tty-cards/internal/game/shed"
)

var suite = gametest.Shed{
	Rules:     &Rules{},
	Deck:      initialDeck,
	NewExtra:  func(top deck.Card) any { return &State{CurrentColor: top.Suit, Direction: 1} },
	ShedState: func(e any) *shed.State { return &e.(*State).State },
	Opens:     func(c deck.Card) bool { return !IsWild(c) },
	Play:      func(c deck.Card, suit deck.Suit) game.Action { return ActionPlayCard{Card: c, ChosenSuit: suit} },
	Draw:      ActionDrawCard{},
}

//nolint:paralleltest // seeds the process-wide crypto/rand
func TestShedContract(t *testing.T) {
	gametest.RunShed(t, suite)
}
