package components

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
)

const (
	stripLabelWidth = 3
	stripCellWidth  = stripLabelWidth + 2
)

type Strip struct {
	Pack     Pack
	Cards    []deck.Card
	Staged   map[int]struct{}
	Cursor   int
	MaxWidth int
	MaxRows  int
}

func (s Strip) Render(t *styles.Theme) string {
	if len(s.Cards) == 0 {
		return ""
	}
	perRow := len(s.Cards)
	if s.MaxWidth > styles.Unlimited {
		perRow = max(s.MaxWidth/stripCellWidth, 1)
	}
	rowsNeeded := (len(s.Cards) + perRow - 1) / perRow
	if s.MaxRows <= styles.Unlimited || rowsNeeded <= s.MaxRows {
		return strings.Join(s.rows(t, perRow), "\n")
	}
	perRowBesideMarks := max(perRow-1, 1)
	return strings.Join(s.scrolledRows(t, perRowBesideMarks), "\n")
}

func (s Strip) rows(t *styles.Theme, perRow int) []string {
	rows := make([]string, 0, len(s.Cards)/perRow+1)
	var row strings.Builder
	for i := range s.Cards {
		if i > 0 && i%perRow == 0 {
			rows = append(rows, row.String())
			row.Reset()
		}
		row.WriteString(s.cell(t, i))
	}
	return append(rows, row.String())
}

func (s Strip) scrolledRows(t *styles.Theme, perRow int) []string {
	rows := s.rows(t, perRow)
	first := min(max(s.Cursor/perRow-s.MaxRows+1, 0), len(rows)-s.MaxRows)
	end := first + s.MaxRows
	above, below := first*perRow, max(len(s.Cards)-end*perRow, 0)
	rows = rows[first:end]
	for i, mark := range scrolledOffMarks(len(rows), above, below) {
		rows[i] += t.Dim.Render(fmt.Sprintf("%*s", stripCellWidth, mark))
	}
	return rows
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

func (s Strip) cell(t *styles.Theme, i int) string {
	cursorMark := stripMark(t, i == s.Cursor, ">", " ")
	stagedMark := stripMark(t, isSelected(s.Staged, i), "*", suitStop)
	return padLeft(cursorMark+s.label(t, i), stripLabelWidth+1) + stagedMark
}

func stripMark(t *styles.Theme, on bool, mark, blank string) string {
	if !on {
		return blank
	}
	return t.PlayerItemSelected.Bold(true).Render(mark)
}

func (s Strip) label(t *styles.Theme, i int) string {
	card := s.Cards[i]
	if s.Pack == UnoPack {
		return unoLabel(t, card)
	}
	suit, style := suitStyle(t, card.Suit)
	switch {
	case isSelected(s.Staged, i):
		style = t.PlayerItemSelected.Bold(true)
	case i == s.Cursor:
		style = t.PlayerItemSelected
	}
	return style.Render(rankLabel(card.Rank) + suit)
}
