package components

import (
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"

	lg "charm.land/lipgloss/v2"
)

const (
	overlapWidth    = faceWidth - 1
	minTuckWidth    = centreColumn + 1
	cardRows        = FaceHeight + 2
	FanRows         = cardRows
	closedCardWidth = faceWidth + 2
)

func FanTuck(n, maxWidth int) int {
	if n <= 0 || maxWidth <= 0 {
		return overlapWidth
	}
	for tuck := overlapWidth; tuck >= minTuckWidth; tuck-- {
		if fanWidth(n, tuck) <= maxWidth {
			return tuck
		}
	}
	return 0
}

func fanWidth(n, tuck int) int {
	width := (n-1)*(1+tuck) + closedCardWidth
	if aCardMayBePickedOutMidHand := n > 1; aCardMayBePickedOutMidHand {
		width += closedCardWidth - (1 + tuck)
	}
	return width
}

func Selection(indices ...int) map[int]struct{} {
	sel := make(map[int]struct{}, len(indices))
	for _, i := range indices {
		if i >= 0 {
			sel[i] = struct{}{}
		}
	}
	return sel
}

func CardSlotWidth(i, n, tuck int, selected map[int]struct{}) int {
	if _, picked := selected[i]; picked || i == n-1 {
		return closedCardWidth
	}
	return 1 + tuck
}

func RenderFan(t *styles.Theme, pack Pack, cards []deck.Card, selected map[int]struct{}, tuck int) string {
	if len(cards) == 0 {
		return ""
	}

	rows := make([]strings.Builder, cardRows)
	for i, card := range cards {
		_, isSel := selected[i]
		closed := i == len(cards)-1 || isSel

		width := tuck
		if closed {
			width = faceWidth
		}

		for r, line := range fanColumn(t, pack, card, isSel, width, closed) {
			rows[r].WriteString(line)
		}
	}

	lines := make([]string, cardRows)
	for i := range rows {
		lines[i] = rows[i].String()
	}
	return strings.Join(lines, "\n")
}

const (
	stripLabelWidth = 3
	stripCellWidth  = stripLabelWidth + 2
)

func RenderStrip(t *styles.Theme, pack Pack, cards []deck.Card, selected map[int]struct{}, cursor, maxWidth, maxRows int) string {
	if len(cards) == 0 {
		return ""
	}
	perRow := len(cards)
	if maxWidth > 0 {
		perRow = max(maxWidth/stripCellWidth, 1)
	}
	scrolls := maxRows > 0 && (len(cards)+perRow-1)/perRow > maxRows
	if scrolls && perRow > 1 {
		perRow--
	}

	rows := stripRows(t, pack, cards, selected, cursor, perRow)
	if !scrolls {
		return strings.Join(rows, "\n")
	}
	return scrollStrip(t, rows, len(cards), perRow, cursor, maxRows)
}

func stripRows(t *styles.Theme, pack Pack, cards []deck.Card, selected map[int]struct{}, cursor, perRow int) []string {
	rows := make([]string, 0, len(cards)/perRow+1)
	var row strings.Builder
	for i, card := range cards {
		if i > 0 && i%perRow == 0 {
			rows = append(rows, row.String())
			row.Reset()
		}
		row.WriteString(stripCell(t, pack, card, i == cursor, isStaged(selected, i)))
	}
	return append(rows, row.String())
}

func scrollStrip(t *styles.Theme, rows []string, cards, perRow, cursor, maxRows int) string {
	first := min(max(cursor/perRow-maxRows+1, 0), len(rows)-maxRows)
	rows = rows[first : first+maxRows]
	above, below := first*perRow, max(cards-(first+maxRows)*perRow, 0)
	for i, mark := range scrolledOffMarks(len(rows), above, below) {
		rows[i] += t.Dim.Render(fmt.Sprintf("%*s", stripCellWidth, mark))
	}
	return strings.Join(rows, "\n")
}

func scrolledOffMarks(rows, above, below int) []string {
	marks := make([]string, rows)
	last := rows - 1
	if last == 0 && above > 0 && below > 0 {
		marks[0] = "+" + strconv.Itoa(above+below)
		return marks
	}
	if above > 0 {
		marks[0] = "↑" + strconv.Itoa(above)
	}
	if below > 0 {
		marks[last] = "↓" + strconv.Itoa(below)
	}
	return marks
}

func isStaged(selected map[int]struct{}, i int) bool {
	_, ok := selected[i]
	return ok
}

func stripCell(t *styles.Theme, pack Pack, card deck.Card, atCursor, staged bool) string {
	label := stripLabel(t, pack, card, atCursor, staged)
	return padLeft(stripMark(t, atCursor, ">", " ")+label, stripLabelWidth+1) + stripMark(t, staged, "*", suitStop)
}

func stripMark(t *styles.Theme, on bool, mark, blank string) string {
	if !on {
		return blank
	}
	return t.PlayerItemSelected.Bold(true).Render(mark)
}

func stripLabel(t *styles.Theme, pack Pack, card deck.Card, atCursor, staged bool) string {
	if pack == UnoPack {
		return unoLabel(t, card)
	}
	suit, style := suitStyle(t, card.Suit)
	switch {
	case staged:
		style = t.PlayerItemSelected.Bold(true)
	case atCursor:
		style = t.PlayerItemSelected
	}
	return style.Render(rankLabel(card.Rank) + suit)
}

type columnKey struct {
	pack     Pack
	rank     deck.Rank
	suit     deck.Suit
	width    int
	selected bool
	closed   bool
	dark     bool
}

var columnCache sync.Map

// The returned slice is shared with the cache and must not be mutated.
func fanColumn(t *styles.Theme, pack Pack, card deck.Card, selected bool, width int, closed bool) []string {
	key := columnKey{
		pack: pack, rank: card.Rank, suit: card.Suit, width: width,
		selected: selected, closed: closed, dark: t.Dark,
	}
	if cached, ok := columnCache.Load(key); ok {
		lines, _ := cached.([]string)
		return lines
	}
	lines := renderFanColumn(t, pack, card, selected, width, closed)
	columnCache.Store(key, lines)
	return lines
}

func renderFanColumn(t *styles.Theme, pack Pack, card deck.Card, selected bool, width int, closed bool) []string {
	border := t.CardFace
	if selected {
		border = t.Selection
	}
	edge := lg.NewStyle().Foreground(border)

	closeTop, closeMid, closeBot := "", "", ""
	if closed {
		closeTop, closeMid, closeBot = edge.Render("╮"), edge.Render("│"), edge.Render("╯")
	}

	lines := make([]string, 0, cardRows)
	lines = append(lines, edge.Render("╭"+strings.Repeat("─", width))+closeTop)
	for _, row := range faceRows(t, pack, card, width, closed) {
		lines = append(lines, edge.Render("│")+row+closeMid)
	}
	lines = append(lines, edge.Render("╰"+strings.Repeat("─", width))+closeBot)
	return lines
}
