package components

import (
	"image/color"
	"slices"

	"github.com/Pieczasz/tty-cards/internal/tui/styles"

	lg "charm.land/lipgloss/v2"
)

const (
	gridCols        = 2
	cellChromeWidth = 4
)

type GridPicker struct {
	Title  string
	Labels []string
	Colors []color.Color
	Cursor int
}

func GridStep(cursor, n, dx, dy int) int {
	if cursor < 0 || cursor >= n {
		return cursor
	}
	col := cursor%gridCols + dx
	row := cursor/gridCols + dy
	if col < 0 || col >= gridCols || row < 0 {
		return cursor
	}
	if next := row*gridCols + col; next < n {
		return next
	}
	return cursor
}

func (p GridPicker) Render(t *styles.Theme) string {
	if len(p.Labels) == 0 {
		return ""
	}

	width := widestLabel(p.Labels) + cellChromeWidth
	cells := make([]string, 0, len(p.Labels))
	for i, label := range p.Labels {
		cells = append(cells, p.cellStyle(t, i).Width(width).Align(lg.Center).Render(label))
	}

	rows := make([]string, 0, (len(cells)+gridCols-1)/gridCols)
	for row := range slices.Chunk(cells, gridCols) {
		rows = append(rows, styles.JoinHorizontal(lg.Center, row...))
	}

	return t.PickerBox.Render(styles.JoinVertical(lg.Center,
		lg.NewStyle().Bold(true).Foreground(t.Selection).Render(p.Title),
		"",
		styles.JoinVertical(lg.Center, rows...),
	))
}

func (p GridPicker) cellStyle(t *styles.Theme, i int) lg.Style {
	style := t.PickerCell.Foreground(t.TextMuted)
	if i < len(p.Colors) {
		style = style.Foreground(p.Colors[i])
	}
	if i != p.Cursor {
		return style.BorderForeground(t.BorderMuted)
	}
	style = style.BorderForeground(t.Selection).Bold(true)
	if len(p.Colors) == 0 {
		style = style.Foreground(t.Selection)
	}
	return style
}

func widestLabel(labels []string) int {
	widest := 0
	for _, l := range labels {
		widest = max(widest, styles.Width(l))
	}
	return widest
}
