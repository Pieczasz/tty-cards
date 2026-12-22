package finale

import (
	"image/color"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/tui/components"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
)

type Unit struct{ One, Many string }

var (
	Points = Unit{One: "pt", Many: "pts"}
	Cards  = Unit{One: "card", Many: "cards"}
	Chips  = Unit{One: "chip", Many: "chips"}
)

func (u Unit) of(n int) string {
	if n == 1 || n == -1 {
		return u.One
	}
	return u.Many
}

type Flavour struct {
	Unit   Unit
	Glyphs []string
	Inks   func(*styles.Theme) []color.Color
	Trophy deck.Card
	Pack   components.Pack
}

func Suits(unit Unit, trophy deck.Card) Flavour {
	return Flavour{Unit: unit, Glyphs: []string{"♠", "♥", "♦", "♣"}, Inks: suitInks, Trophy: trophy}
}

func suitInks(t *styles.Theme) []color.Color {
	return []color.Color{t.SuitDark, t.SuitRed, t.SuitRed, t.SuitDark}
}
