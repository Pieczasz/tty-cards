package components

import (
	"strings"

	"github.com/Pieczasz/tty-cards/internal/tui/styles"

	lg "charm.land/lipgloss/v2"
)

type Column struct {
	Title string
	Width int
	Right bool
}

func (c Column) Fit(value string) string {
	if !c.Right {
		return styles.PadTruncate(value, c.Width)
	}
	if gap := c.Width - lg.Width(value); gap >= 0 {
		return strings.Repeat(" ", gap) + value
	}
	return styles.PadTruncate(value, c.Width)
}

const colSep = " | "

type Table struct {
	Cols  []Column
	Lead  string
	PadTo int
}

func (tb Table) Width() int {
	width := lg.Width(tb.Lead)
	for i, c := range tb.Cols {
		if i > 0 {
			width += len(colSep)
		}
		width += c.Width
	}
	return width
}

func (tb Table) Cells(values ...string) string {
	cells := make([]string, 0, len(tb.Cols))
	for i, c := range tb.Cols {
		value := ""
		if i < len(values) {
			value = values[i]
		}
		cells = append(cells, c.Fit(value))
	}
	return tb.Lead + tb.Row(cells...)
}

func (tb Table) Row(cells ...string) string {
	return strings.Join(cells, colSep)
}

func (tb Table) Header(t *styles.Theme) string {
	titles := make([]string, 0, len(tb.Cols))
	for _, c := range tb.Cols {
		titles = append(titles, c.Fit(c.Title))
	}
	head := t.SectionHeading.Render(tb.Lead + strings.Join(titles, colSep))
	return head + "\n" + t.Dim.Render(tb.Lead+strings.Repeat("-", tb.Width()-lg.Width(tb.Lead)))
}

func (tb Table) Render(t *styles.Theme, rows []string) string {
	out := make([]string, 0, len(rows)+tb.PadTo+2)
	out = append(out, tb.Header(t))
	out = append(out, rows...)
	blank := strings.Repeat(" ", tb.Width())
	for range tb.PadTo - len(rows) {
		out = append(out, blank)
	}
	return strings.Join(out, "\n")
}
