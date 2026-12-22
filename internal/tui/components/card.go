// Package components draws the pieces screens are built from: cards, fans, tables and the grid picker.
package components

import (
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"

	lg "charm.land/lipgloss/v2"
)

const (
	faceWidth  = 9
	FaceHeight = 7
	pipRows    = 5
)

var pipLayout = map[deck.Rank][pipRows]string{
	deck.Ace:   {"", "", "C", "", ""},
	deck.Two:   {"C", "", "", "", "C"},
	deck.Three: {"C", "", "C", "", "C"},
	deck.Four:  {"LR", "", "", "", "LR"},
	deck.Five:  {"LR", "", "C", "", "LR"},
	deck.Six:   {"LR", "", "LR", "", "LR"},
	deck.Seven: {"LR", "", "LR", "C", "LR"},
	deck.Eight: {"LR", "C", "LR", "C", "LR"},
	deck.Nine:  {"LR", "LR", "C", "LR", "LR"},
	deck.Ten:   {"LCR", "C", "LR", "C", "LCR"},
	deck.Zero:  {"", "", "C", "", ""},
	deck.One:   {"", "", "C", "", ""},
}

var actionArt = map[deck.Rank]string{
	deck.Skip:         "SKIP",
	deck.Reverse:      "REV",
	deck.DrawTwo:      "+2",
	deck.Wild:         "WILD",
	deck.WildDrawFour: "+4",
}

const suitMark = '@'

var courtArt = map[deck.Rank][pipRows]string{
	deck.King: {
		"      WW ",
		"      {) ",
		"    @ %% ",
		"     %%% ",
		"   _%%%> ",
	},
	deck.Queen: {
		"      ww ",
		"      {( ",
		"    @ %% ",
		"     %%% ",
		"   _%%%O ",
	},
	deck.Jack: {
		"      ww ",
		"      {) ",
		"    @  % ",
		"       % ",
		"   __%%[ ",
	},
	deck.Joker: {
		"     \\o/ ",
		"      |  ",
		"    @/^\\ ",
		"     %%% ",
		"   _%%%* ",
	},
}

type Pack uint8

const (
	FrenchPack Pack = iota
	UnoPack
)

type cardKey struct {
	pack     Pack
	rank     deck.Rank
	suit     deck.Suit
	selected bool
	dark     bool
}

var cardCache sync.Map

func RenderCard(t *styles.Theme, card deck.Card, selected bool) string {
	return RenderPackCard(t, FrenchPack, card, selected)
}

func RenderUnoCard(t *styles.Theme, card deck.Card, selected bool) string {
	return RenderPackCard(t, UnoPack, card, selected)
}

func RenderPackCard(t *styles.Theme, pack Pack, card deck.Card, selected bool) string {
	key := cardKey{pack: pack, rank: card.Rank, suit: card.Suit, selected: selected, dark: t.Dark}
	if cached, ok := cardCache.Load(key); ok {
		rendered, _ := cached.(string)
		return rendered
	}
	rendered := renderCard(t, pack, card, selected)
	cardCache.Store(key, rendered)
	return rendered
}

func renderCard(t *styles.Theme, pack Pack, card deck.Card, selected bool) string {
	style := t.CardFrame
	if selected {
		style = style.BorderForeground(t.Selection).MarginBottom(1)
	} else {
		style = style.MarginTop(1)
	}
	return style.Render(strings.Join(faceRows(t, pack, card, faceWidth, true), "\n"))
}

func faceRows(t *styles.Theme, pack Pack, card deck.Card, width int, closed bool) []string {
	if pack == UnoPack {
		return unoFaceRows(t, card, width, closed)
	}
	return frenchFaceRows(t, card, width, closed)
}

func frenchFaceRows(t *styles.Theme, card deck.Card, width int, closed bool) []string {
	suit, suitStyle := suitStyle(t, card.Suit)
	cells := faceCells(card, suit)
	if !closed {
		cells[len(cells)-1] = blankRow()
	}
	lines := make([]string, 0, len(cells))
	for _, row := range cells {
		lines = append(lines, suitStyle.Render(HoldSuits(strings.Join(row[:width], ""))))
	}
	return lines
}

// Ghostty draws a suit two cells wide when a plain space follows it, which slides it off its column.
const suitStop = "\u00a0"

var suitHolder = strings.NewReplacer("♥ ", "♥"+suitStop, "♦ ", "♦"+suitStop, "♣ ", "♣"+suitStop, "♠ ", "♠"+suitStop)

func HoldSuits(s string) string {
	return suitHolder.Replace(s)
}

func BlankAfter(glyph string) string {
	switch glyph {
	case "♥", "♦", "♣", "♠":
		return suitStop
	default:
		return " "
	}
}

func faceCells(card deck.Card, suit string) [][]string {
	rank := rankLabel(card.Rank)
	rows := make([][]string, 0, FaceHeight)
	rows = append(rows, rankRow(rank, false))
	rows = append(rows, artRows(card.Rank, suit)...)
	rows = append(rows, rankRow(rank, true))
	return rows
}

func rankRow(rank string, mirrored bool) []string {
	cells := blankRow()
	glyphs := strings.Split(rank, "")
	for i, g := range glyphs {
		if mirrored {
			cells[faceWidth-len(glyphs)+i] = g
			continue
		}
		cells[i] = g
	}
	return cells
}

func artRows(rank deck.Rank, suit string) [][]string {
	if art, ok := courtArt[rank]; ok {
		rows := make([][]string, 0, pipRows)
		for _, line := range art {
			rows = append(rows, artRow(line, suit))
		}
		return rows
	}

	if text, ok := actionArt[rank]; ok {
		return [][]string{blankRow(), pipRow("C", suit), centredText(text), pipRow("C", suit), blankRow()}
	}

	rows := make([][]string, 0, pipRows)
	for _, cols := range pipLayout[rank] {
		rows = append(rows, pipRow(cols, suit))
	}
	return rows
}

func artRow(line, suit string) []string {
	cells := blankRow()
	for i, r := range []rune(line) {
		if r == suitMark {
			cells[i] = suit
			continue
		}
		cells[i] = string(r)
	}
	return cells
}

const (
	leftColumn   = 2
	centreColumn = 4
	rightColumn  = 6
)

func pipRow(cols, suit string) []string {
	cells := blankRow()
	for _, c := range cols {
		switch c {
		case 'L':
			cells[leftColumn] = suit
		case 'C':
			cells[centreColumn] = suit
		case 'R':
			cells[rightColumn] = suit
		}
	}
	return cells
}

func centredText(text string) []string {
	cells := blankRow()
	glyphs := strings.Split(text, "")
	start := (faceWidth - len(glyphs)) / 2
	for i, g := range glyphs {
		cells[start+i] = g
	}
	return cells
}

func blankRow() []string {
	return slices.Repeat([]string{" "}, faceWidth)
}

var suitGlyphs = map[deck.Suit]string{
	deck.Hearts:   "♥",
	deck.Diamonds: "♦",
	deck.Clubs:    "♣",
	deck.Spades:   "♠",
}

func suitInk(t *styles.Theme, suit deck.Suit) lg.Style {
	switch suit {
	case deck.Hearts, deck.Diamonds:
		return lg.NewStyle().Foreground(t.SuitRed)
	case deck.Clubs, deck.Spades:
		return lg.NewStyle().Foreground(t.SuitDark)
	default:
		return lg.NewStyle()
	}
}

func suitStyle(t *styles.Theme, suit deck.Suit) (string, lg.Style) {
	glyph, ok := suitGlyphs[suit]
	if !ok {
		return " ", lg.NewStyle()
	}
	return glyph, suitInk(t, suit)
}

var rankLabels = map[deck.Rank]string{
	deck.Ace: "A", deck.Two: "2", deck.Three: "3", deck.Four: "4",
	deck.Five: "5", deck.Six: "6", deck.Seven: "7", deck.Eight: "8",
	deck.Nine: "9", deck.Ten: "10", deck.Jack: "J", deck.Queen: "Q",
	deck.King: "K", deck.Joker: "Jk",
	deck.Zero: "0", deck.One: "1", deck.Skip: "SK", deck.Reverse: "RV",
	deck.DrawTwo: "+2", deck.Wild: "W", deck.WildDrawFour: "+4",
}

func rankLabel(rank deck.Rank) string {
	return rankLabels[rank]
}

const miniRankWidth = 2

func padLeft(s string, width int) string {
	return strings.Repeat(" ", max(width-styles.Width(s), 0)) + s
}

func EmptyCardSlot(t *styles.Theme) string {
	return cachedChrome(chromeKey{slot: true, dark: t.Dark}, func() string {
		blank := strings.Repeat(" ", faceWidth)
		inner := blank + strings.Repeat("\n"+blank, FaceHeight-1)
		return t.CardFrame.BorderForeground(t.BorderMuted).MarginTop(1).Render(inner)
	})
}

type chromeKey struct {
	slot bool
	dark bool
}

var chromeCache sync.Map

func cachedChrome(key chromeKey, render func() string) string {
	if cached, ok := chromeCache.Load(key); ok {
		s, _ := cached.(string)
		return s
	}
	s := render()
	chromeCache.Store(key, s)
	return s
}

func FaceDownCard(t *styles.Theme) string {
	return cachedChrome(chromeKey{dark: t.Dark}, func() string {
		lines := make([]string, FaceHeight)
		fill := lg.NewStyle().Foreground(t.CardBack).Render(strings.Repeat("░", faceWidth))
		for i := range lines {
			lines[i] = fill
		}
		return t.CardFrame.MarginTop(1).Render(strings.Join(lines, "\n"))
	})
}

func RenderMiniCard(t *styles.Theme, c deck.Card) string {
	suit, style := miniSuit(t, c.Suit)
	return style.Render(fmt.Sprintf("[%*s%s]", miniRankWidth, rankLabel(c.Rank), suit))
}

func RenderPackMiniCard(t *styles.Theme, pack Pack, c deck.Card) string {
	if pack != UnoPack {
		return RenderMiniCard(t, c)
	}
	return t.Dim.Render("[") + padLeft(unoLabel(t, c), miniRankWidth+1) + t.Dim.Render("]")
}

func MiniCardBack(t *styles.Theme) string {
	return t.Dim.Render("[" + strings.Repeat("?", miniRankWidth+1) + "]")
}

func MiniCardSlot(t *styles.Theme) string {
	return t.Dim.Render("[" + strings.Repeat(" ", miniRankWidth+1) + "]")
}

func miniSuit(t *styles.Theme, suit deck.Suit) (string, lg.Style) {
	glyph, ok := suitGlyphs[suit]
	if !ok {
		return "?", t.Dim
	}
	return glyph, suitInk(t, suit)
}
