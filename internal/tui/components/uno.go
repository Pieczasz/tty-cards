package components

import (
	"image/color"
	"strings"

	"github.com/Pieczasz/tty-cards/internal/deck"
	logic "github.com/Pieczasz/tty-cards/internal/game/uno"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"

	lg "charm.land/lipgloss/v2"
)

// Each is an odd number of columns, as the face is: an even one sits half a column off centre.
var unoCentres = map[deck.Rank]string{
	logic.Skip:         "S K I P",
	logic.Reverse:      "REV",
	logic.DrawTwo:      "+ 2",
	logic.Wild:         "W I L D",
	logic.WildDrawFour: "W+4",
}

var unoOval = [pipRows]string{
	"  .---.  ",
	" /     \\ ",
	"|       |",
	" \\     / ",
	"  '---'  ",
}

const (
	unoTextRow     = 1 + pipRows/2
	unoOvalOpening = faceWidth - 2
)

func unoCentre(rank deck.Rank) string {
	if centre, ok := unoCentres[rank]; ok {
		return centre
	}
	return rankLabel(rank)
}

func unoFaceCells(card deck.Card) [][]string {
	art := make([][]string, 0, pipRows)
	for _, line := range unoOval {
		art = append(art, strings.Split(line, ""))
	}
	rows := framedByCorners(UnoText(card), art)
	centre := unoCentre(card.Rank)
	if touchesTheOval := len(centre) >= unoOvalOpening; touchesTheOval {
		rows[unoTextRow] = blankRow()
	}
	for i, glyph := range centredText(centre) {
		if glyph != " " {
			rows[unoTextRow][i] = glyph
		}
	}
	return rows
}

const bodyInk = deck.NoSuit

var wildTextInks = []deck.Suit{logic.ColorRed, logic.ColorYellow, logic.ColorGreen, logic.ColorBlue}

func unoTone(t *styles.Theme, suit deck.Suit) (color.Color, bool) {
	switch suit {
	case logic.ColorRed:
		return t.UnoRed, true
	case logic.ColorYellow:
		return t.UnoYellow, true
	case logic.ColorGreen:
		return t.UnoGreen, true
	case logic.ColorBlue:
		return t.UnoBlue, true
	default:
		return nil, false
	}
}

func unoStyle(t *styles.Theme, card deck.Card, ink deck.Suit) lg.Style {
	if tone, painted := unoTone(t, card.Suit); painted {
		return lg.NewStyle().Bold(true).Foreground(t.UnoInk).Background(tone)
	}
	if tone, coloured := unoTone(t, ink); coloured {
		return lg.NewStyle().Bold(true).Foreground(tone)
	}
	return lg.NewStyle().Foreground(t.CardFace)
}

func wildInk(row, col int, text []string) deck.Suit {
	switch {
	case row == 0 || row == FaceHeight-1:
		return bodyInk
	case row == unoTextRow && text[col] != " ":
		return wildTextInks[glyphsBefore(text, col)%len(wildTextInks)]
	}
	top, left := row <= unoTextRow, col < centreColumn
	switch {
	case top && left:
		return logic.ColorRed
	case top:
		return logic.ColorBlue
	case left:
		return logic.ColorYellow
	}
	return logic.ColorGreen
}

func glyphsBefore(cells []string, col int) int {
	n := 0
	for _, c := range cells[:col] {
		if c != " " {
			n++
		}
	}
	return n
}

func unoFaceRows(t *styles.Theme, card deck.Card, width int, closed bool) []string {
	cells := unoFaceCells(card)
	if !closed {
		cells[len(cells)-1] = blankRow()
	}
	text := centredText(unoCentre(card.Rank))
	lines := make([]string, 0, len(cells))
	for r, row := range cells {
		inkAt := func(int) deck.Suit { return bodyInk }
		if logic.IsWild(card) && !deck.IsSuit(card.Suit) {
			inkAt = func(c int) deck.Suit { return wildInk(r, c, text) }
		}
		lines = append(lines, inkRuns(t, card, row[:width], inkAt))
	}
	return lines
}

func inkRuns(t *styles.Theme, card deck.Card, cells []string, inkAt func(col int) deck.Suit) string {
	var out strings.Builder
	start := 0
	for c := 1; c <= len(cells); c++ {
		if c < len(cells) && inkAt(c) == inkAt(start) {
			continue
		}
		out.WriteString(unoStyle(t, card, inkAt(start)).Render(strings.Join(cells[start:c], "")))
		start = c
	}
	return out.String()
}

var unoColourLetters = map[deck.Suit]string{
	logic.ColorRed:    "R",
	logic.ColorYellow: "Y",
	logic.ColorGreen:  "G",
	logic.ColorBlue:   "B",
}

func UnoText(card deck.Card) string {
	letter, painted := unoColourLetters[card.Suit]
	if !painted {
		letter = "W"
	}
	if card.Rank == logic.Wild && !painted {
		return letter
	}
	return letter + rankLabel(card.Rank)
}

func unoLabel(t *styles.Theme, card deck.Card) string {
	text := strings.Split(UnoText(card), "")
	return inkRuns(t, card, text, func(c int) deck.Suit {
		if deck.IsSuit(card.Suit) {
			return bodyInk
		}
		return wildTextInks[c%len(wildTextInks)]
	})
}
