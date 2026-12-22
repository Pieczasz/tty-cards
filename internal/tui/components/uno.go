package components

import (
	"image/color"
	"strings"

	"github.com/Pieczasz/tty-cards/internal/deck"
	logic "github.com/Pieczasz/tty-cards/internal/game/uno"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"

	lg "charm.land/lipgloss/v2"
)

var unoCentres = map[deck.Rank]string{
	logic.Skip:         "SKIP",
	logic.Reverse:      "REV",
	logic.DrawTwo:      "+2",
	logic.Wild:         "WILD",
	logic.WildDrawFour: "W+4",
}

var unoOval = [pipRows]string{
	"  .---.  ",
	" /     \\ ",
	"|       |",
	" \\     / ",
	"  '---'  ",
}

const unoTextRow = 1 + pipRows/2

func unoCentre(rank deck.Rank) string {
	if centre, ok := unoCentres[rank]; ok {
		return centre
	}
	return rankLabel(rank)
}

func unoFaceCells(card deck.Card) [][]string {
	corner := rankLabel(card.Rank)
	rows := make([][]string, 0, FaceHeight)
	rows = append(rows, rankRow(corner, false))
	for _, line := range unoOval {
		rows = append(rows, strings.Split(line, ""))
	}
	text := centredText(unoCentre(card.Rank))
	for i, glyph := range text[1 : faceWidth-1] {
		if glyph != " " {
			rows[unoTextRow][i+1] = glyph
		}
	}
	return append(rows, rankRow(corner, true))
}

type unoInk uint8

const (
	inkBody unoInk = iota
	inkRed
	inkYellow
	inkGreen
	inkBlue
)

var wildTextInks = []unoInk{inkRed, inkYellow, inkGreen, inkBlue}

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

func inkTone(t *styles.Theme, ink unoInk) color.Color {
	switch ink {
	case inkRed:
		return t.UnoRed
	case inkYellow:
		return t.UnoYellow
	case inkGreen:
		return t.UnoGreen
	case inkBlue:
		return t.UnoBlue
	default:
		return t.CardFace
	}
}

func unoStyle(t *styles.Theme, card deck.Card, ink unoInk) lg.Style {
	if tone, painted := unoTone(t, card.Suit); painted {
		return lg.NewStyle().Bold(true).Foreground(t.UnoInk).Background(tone)
	}
	return lg.NewStyle().Bold(ink != inkBody).Foreground(inkTone(t, ink))
}

func wildInk(row, col int, text []string) unoInk {
	switch {
	case row == 0 || row == FaceHeight-1:
		return inkBody
	case row == unoTextRow && text[col] != " ":
		return wildTextInks[(col-firstGlyph(text))%len(wildTextInks)]
	}
	top, left := row <= unoTextRow, col < centreColumn
	switch {
	case top && left:
		return inkRed
	case top:
		return inkBlue
	case left:
		return inkYellow
	}
	return inkGreen
}

func firstGlyph(cells []string) int {
	for i, c := range cells {
		if c != " " {
			return i
		}
	}
	return 0
}

func unoFaceRows(t *styles.Theme, card deck.Card, width int, closed bool) []string {
	cells := unoFaceCells(card)
	if !closed {
		cells[len(cells)-1] = blankRow()
	}
	text := centredText(unoCentre(card.Rank))
	lines := make([]string, 0, len(cells))
	for r, row := range cells {
		inkAt := func(int) unoInk { return inkBody }
		if logic.IsWild(card) && !deck.IsSuit(card.Suit) {
			inkAt = func(c int) unoInk { return wildInk(r, c, text) }
		}
		lines = append(lines, inkRuns(t, card, row[:width], inkAt))
	}
	return lines
}

func inkRuns(t *styles.Theme, card deck.Card, cells []string, inkAt func(col int) unoInk) string {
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
	return inkRuns(t, card, text, func(c int) unoInk {
		if deck.IsSuit(card.Suit) {
			return inkBody
		}
		return wildTextInks[c%len(wildTextInks)]
	})
}
