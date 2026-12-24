package poker

import (
	"math"
	"slices"
	"strconv"
	"strings"

	logic "github.com/Pieczasz/tty-cards/internal/game/poker"
	"github.com/Pieczasz/tty-cards/internal/tui/components"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/views/gameview"

	lg "charm.land/lipgloss/v2"
)

const (
	playerColumn = iota
	cardsColumn
	handColumn
	resultColumn
	chipsColumn
	columnCount
)

const (
	narrowestGap  = 2
	narrowestName = 8
)

type (
	resultCells   [columnCount]string
	resultColumns [columnCount]components.Column
)

type resultRow struct {
	gameview.Result

	cells resultCells
}

type resultTable struct {
	resultTitle string
	rows        []resultRow
}

func (m *model) resultTable() resultTable {
	if m.matchComplete && len(m.standings) > 0 {
		return resultTable{resultTitle: "match", rows: m.standingRows()}
	}
	rows := make([]resultRow, len(m.seats))
	for i, s := range m.seats {
		seat := gameview.Result{Name: s.Name, Won: m.wonThisHand(s.Name), IsHero: s.IsHero}
		rows[i] = m.rowFor(s, seat, resultText(chipChange(s), m.seatStatus(s)))
	}
	return resultTable{resultTitle: "result", rows: rows}
}

func (m *model) standingRows() []resultRow {
	placings := make(map[string]logic.Placing, len(m.standings))
	for _, p := range m.standings {
		placings[p.PlayerID] = p
	}
	results := m.Results()
	rows := make([]resultRow, len(results))
	for i, r := range results {
		p := placings[r.ID]
		rows[i] = m.rowFor(p.SeatView, r, resultText(matchChange(p.Chips), placingStatus(p)))
	}
	return rows
}

func (m *model) rowFor(s seat, who gameview.Result, result string) resultRow {
	return resultRow{
		Result: who,
		cells: resultCells{
			playerColumn: who.Label(math.MaxInt),
			cardsColumn:  renderShownHand(m.Global.Palette(), s),
			handColumn:   s.Hand,
			resultColumn: result,
			chipsColumn:  strconv.FormatUint(uint64(s.Chips), 10),
		},
	}
}

func renderShownHand(t *styles.Theme, s seat) string {
	if len(s.Hole) != logic.HoleCards {
		return ""
	}
	return components.RenderMiniCard(t, s.Hole[0]) + components.RenderMiniCard(t, s.Hole[1])
}

func (m *model) seatStatus(s seat) string {
	switch {
	case slices.Contains(m.leftThisHand, s.Name):
		return "left"
	case s.Chips == 0:
		return "out"
	case s.Folded:
		return "folded"
	}
	return ""
}

func placingStatus(p logic.Placing) string {
	switch {
	case p.Left:
		return "left"
	case p.Chips == 0:
		return "out"
	}
	return ""
}

func resultText(change, status string) string {
	switch {
	case status == "":
		return change
	case change == "0":
		return status
	}
	return status + " " + change
}

func matchChange(chips uint) string {
	return signedChange(chips, logic.DefaultStack)
}

func chipChange(s seat) string {
	return signedChange(s.Chips, s.ChipsAtDeal)
}

func signedChange(now, before uint) string {
	switch {
	case now > before:
		return "+" + strconv.FormatUint(uint64(now-before), 10)
	case now < before:
		return "-" + strconv.FormatUint(uint64(before-now), 10)
	default:
		return "0"
	}
}

func (tb resultTable) render(t *styles.Theme, width int) (header string, rows []string) {
	cols, gap := tb.fit(width)
	var titles resultCells
	for i, c := range cols {
		titles[i] = c.Title
	}
	rows = make([]string, len(tb.rows))
	for i, r := range tb.rows {
		r.cells[playerColumn] = r.Label(cols[playerColumn].Width)
		rows[i] = cols.join(r.cells, gap, r.Style(t))
	}
	return cols.join(titles, gap, t.SectionHeading), rows
}

func (tb resultTable) fit(width int) (cols resultColumns, gap int) {
	cols = tb.columns()
	if gap, ok := cols.widestGap(width); ok {
		return cols, gap
	}
	cols[handColumn].Width = 0
	if gap, ok := cols.widestGap(width); ok {
		return cols, gap
	}
	excess := cols.width(narrowestGap) - width
	cols[playerColumn].Width = max(cols[playerColumn].Width-excess, narrowestName)
	return cols, narrowestGap
}

func (cols resultColumns) widestGap(width int) (gap int, ok bool) {
	for gap = styles.ColumnGap; gap >= narrowestGap; gap-- {
		if cols.width(gap) <= width {
			return gap, true
		}
	}
	return 0, false
}

func (tb resultTable) columns() resultColumns {
	cols := resultColumns{
		playerColumn: {Title: gameview.NameHeading},
		cardsColumn:  {Title: "cards"},
		handColumn:   {Title: "hand"},
		resultColumn: {Title: tb.resultTitle, Right: true},
		chipsColumn:  {Title: "chips", Right: true},
	}
	for i := range cols {
		for _, r := range tb.rows {
			cols[i].Width = max(cols[i].Width, styles.Width(r.cells[i]))
		}
		if cols[i].Width > 0 {
			cols[i].Width = max(cols[i].Width, styles.Width(cols[i].Title))
		}
	}
	return cols
}

func (cols resultColumns) width(gap int) int {
	width := -gap
	for _, c := range cols {
		if c.Width > 0 {
			width += c.Width + gap
		}
	}
	return width
}

func (cols resultColumns) join(cells resultCells, gap int, style lg.Style) string {
	shown := make([]string, 0, columnCount)
	for i, c := range cols {
		if c.Width > 0 {
			shown = append(shown, alignCell(c, cells[i], style))
		}
	}
	return strings.Join(shown, strings.Repeat(" ", gap))
}

func alignCell(c components.Column, text string, style lg.Style) string {
	text = styles.Truncate(text, c.Width)
	pad := strings.Repeat(" ", max(c.Width-styles.Width(text), 0))
	if text != "" {
		text = style.Render(text)
	}
	if c.Right {
		return pad + text
	}
	return text + pad
}
