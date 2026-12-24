// Package crazyeight is the Crazy Eights table view.
package crazyeight

import (
	"image/color"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	logic "github.com/Pieczasz/tty-cards/internal/game/crazyeight"
	"github.com/Pieczasz/tty-cards/internal/tui/components"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/views/gameview"
	"github.com/Pieczasz/tty-cards/internal/tui/views/gameview/finale"

	tea "charm.land/bubbletea/v2"
)

type model struct {
	gameview.ShedTable

	currentSuit deck.Suit
}

var suitPicker = gameview.ChoicePicker{
	Title: "Pick a suit:",
	Choices: []gameview.Choice{
		{Label: components.HoldSuits("♠ Spades"), Suit: deck.Spades, Tone: black},
		{Label: components.HoldSuits("♥ Hearts"), Suit: deck.Hearts, Tone: red},
		{Label: components.HoldSuits("♦ Diamonds"), Suit: deck.Diamonds, Tone: red},
		{Label: components.HoldSuits("♣ Clubs"), Suit: deck.Clubs, Tone: black},
	},
}

func red(t *styles.Theme) color.Color   { return t.SuitRed }
func black(t *styles.Theme) color.Color { return t.SuitDark }

var moves = gameview.ShedMoves{
	Wild: logic.IsWild,
	Play: func(c deck.Card, suit deck.Suit) game.Action { return logic.ActionPlayCard{Card: c, ChosenSuit: suit} },
	Draw: logic.ActionDrawCard{},
}

var flavour = finale.Suits(finale.Cards, deck.Card{Rank: deck.Eight, Suit: deck.Clubs})

func New(global router.GlobalContext, table *game.BoundEngine, slug string) tea.Model {
	m := &model{Session: gameview.NewSession(global, table, slug, flavour), Picker: suitPicker}
	m.syncState()
	return m
}

func (m *model) syncState() {
	m.Sync(func(state *game.State) {
		if s, ok := state.Extra.(*logic.State); ok {
			m.currentSuit = s.CurrentSuit
		}
	})
}
