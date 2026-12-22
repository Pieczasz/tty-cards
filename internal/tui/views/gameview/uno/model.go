// Package uno is the Uno table view.
package uno

import (
	"image/color"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	logic "github.com/Pieczasz/tty-cards/internal/game/uno"
	"github.com/Pieczasz/tty-cards/internal/tui/components"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/views/gameview"
	"github.com/Pieczasz/tty-cards/internal/tui/views/gameview/finale"

	tea "charm.land/bubbletea/v2"
)

type model struct {
	gameview.ShedTable

	currentColor deck.Suit
	direction    int8
}

var colorPicker = gameview.ChoicePicker{
	Title: "Pick a color:",
	Choices: []gameview.Choice{
		{Label: "Red", Suit: logic.ColorRed, Tone: func(t *styles.Theme) color.Color { return t.UnoRed }},
		{Label: "Yellow", Suit: logic.ColorYellow, Tone: func(t *styles.Theme) color.Color { return t.UnoYellow }},
		{Label: "Green", Suit: logic.ColorGreen, Tone: func(t *styles.Theme) color.Color { return t.UnoGreen }},
		{Label: "Blue", Suit: logic.ColorBlue, Tone: func(t *styles.Theme) color.Color { return t.UnoBlue }},
	},
}

var moves = gameview.ShedMoves{
	Wild: logic.IsWild,
	Play: func(c deck.Card, chosen deck.Suit) game.Action {
		return logic.ActionPlayCard{Card: c, ChosenSuit: chosen}
	},
	Draw: logic.ActionDrawCard{},
}

var flavour = finale.Flavour{
	Unit: finale.Cards, Glyphs: []string{"■"}, Inks: unoInks,
	Trophy: deck.Card{Rank: deck.Wild, Suit: deck.NoSuit}, Pack: components.UnoPack,
}

func unoInks(t *styles.Theme) []color.Color {
	return []color.Color{t.UnoRed, t.UnoYellow, t.UnoGreen, t.UnoBlue}
}

func New(global router.GlobalContext, table *game.BoundEngine, slug string) tea.Model {
	m := &model{
		Session: gameview.NewSession(global, table, slug, flavour), Picker: colorPicker,
		Pack: components.UnoPack, direction: logic.Clockwise,
	}
	m.syncState()
	return m
}

func (m *model) syncState() {
	m.Sync(func(state *game.State) {
		if s, ok := state.Extra.(*logic.State); ok {
			m.currentColor = s.CurrentColor
			m.direction = s.Direction
		}
	})
}
