package components

import (
	"strings"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/tui/memo"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"

	lg "charm.land/lipgloss/v2"
)

const (
	WidestTuck      = faceWidth - 1
	minTuckWidth    = centreColumn + 1
	FanRows         = FaceHeight + 2
	closedCardWidth = faceWidth + 2
)

func FanTuck(n, raised, maxWidth int) (tuck int, fits bool) {
	if n <= 0 || maxWidth <= styles.Unlimited {
		return WidestTuck, true
	}
	for tuck := WidestTuck; tuck >= minTuckWidth; tuck-- {
		if fanWidth(n, raised, tuck) <= maxWidth {
			return tuck, true
		}
	}
	return 0, false
}

func fanWidth(n, raised, tuck int) int {
	raisedMidHand := min(raised, n-1)
	return (n-1)*(1+tuck) + closedCardWidth + raisedMidHand*(closedCardWidth-(1+tuck))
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

func isSelected(selected map[int]struct{}, i int) bool {
	_, ok := selected[i]
	return ok
}

func CardSlotWidth(i, n, tuck int, selected map[int]struct{}) int {
	if isSelected(selected, i) || i == n-1 {
		return closedCardWidth
	}
	return 1 + tuck
}

func RenderFan(t *styles.Theme, pack Pack, cards []deck.Card, selected map[int]struct{}, tuck int) string {
	if len(cards) == 0 {
		return ""
	}

	rows := make([]strings.Builder, FanRows)
	for i, card := range cards {
		column := fanColumn{pack: pack, card: card, width: tuck, selected: isSelected(selected, i), dark: t.Dark}
		if column.selected || i == len(cards)-1 {
			column.closed, column.width = true, faceWidth
		}
		for r, line := range fanColumns.Get(column, func() []string { return column.render(t) }) {
			rows[r].WriteString(line)
		}
	}

	lines := make([]string, FanRows)
	for i := range rows {
		lines[i] = rows[i].String()
	}
	return strings.Join(lines, "\n")
}

type fanColumn struct {
	pack     Pack
	card     deck.Card
	width    int
	selected bool
	closed   bool
	dark     bool
}

var fanColumns memo.Memo[fanColumn, []string]

func (c fanColumn) render(t *styles.Theme) []string {
	border := t.CardFace
	if c.selected {
		border = t.Selection
	}
	edge := lg.NewStyle().Foreground(border)

	closeTop, closeMid, closeBot := "", "", ""
	if c.closed {
		closeTop, closeMid, closeBot = edge.Render("╮"), edge.Render("│"), edge.Render("╯")
	}

	lines := make([]string, 0, FanRows)
	lines = append(lines, edge.Render("╭"+strings.Repeat("─", c.width))+closeTop)
	for _, row := range faceRows(t, c.pack, c.card, c.width, c.closed) {
		lines = append(lines, edge.Render("│")+row+closeMid)
	}
	return append(lines, edge.Render("╰"+strings.Repeat("─", c.width))+closeBot)
}
