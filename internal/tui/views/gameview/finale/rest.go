package finale

import (
	"fmt"

	"github.com/Pieczasz/tty-cards/internal/tui/styles"
)

const (
	restGap        = 4
	maxNameWidth   = 16
	maxRestColumns = 3
)

type restGrid struct {
	entries        []standing
	hidden         int
	nameW, resultW int
	columns, rows  int
	x, y           int
}

func newRestGrid(o outcome) restGrid {
	g := restGrid{entries: o.ranked[min(podiumSlots, len(o.ranked)):]}
	for _, s := range g.entries {
		g.nameW = max(g.nameW, len(s.label(maxNameWidth)))
		g.resultW = max(g.resultW, len(o.result(s)))
	}
	return g
}

func (g restGrid) preferredColumns(width int) int {
	if len(g.entries) <= 3 {
		return 1
	}
	return min(2, g.maxColumns(width))
}

func (g restGrid) maxColumns(width int) int {
	return min((width+restGap)/(g.columnWidth()+restGap), maxRestColumns)
}

func (g restGrid) inColumns(columns int) restGrid {
	g.columns = columns
	g.rows = (len(g.entries) + columns - 1) / columns
	return g
}

func (g restGrid) clipped(surplusRows int) restGrid {
	if surplusRows <= 0 {
		return g
	}
	g.rows -= surplusRows + 1
	shown := g.rows * g.columns
	g.entries, g.hidden = g.entries[:shown], len(g.entries)-shown
	return g
}

func (g restGrid) height() int {
	if g.hidden > 0 {
		return g.rows + 1
	}
	return g.rows
}

func (g restGrid) columnWidth() int {
	return len("10th  ") + g.nameW + len("  ") + g.resultW
}

func (g restGrid) width() int {
	return g.columns*(g.columnWidth()+restGap) - restGap
}

func (st *stage) drawRest() {
	g := st.scene.rest
	for i, s := range g.entries {
		if pen, visible := st.pens.fadeIn(st.pens.nameOf(s, st.pens.text), restRowBeat(i).progress(st.now)); visible {
			column, row := i/g.rows, i%g.rows
			text := fmt.Sprintf("%4s  %-*s  %*s", styles.Ordinal(s.Place), g.nameW, s.label(g.nameW), g.resultW, st.outcome.result(s))
			st.canvas.text(g.x+column*(g.columnWidth()+restGap), g.y+row, text, pen)
		}
	}
	if g.hidden == 0 {
		return
	}
	if pen, visible := st.pens.fadeIn(st.pens.text, restRowBeat(len(g.entries)).progress(st.now)); visible {
		st.canvas.text(g.x, g.y+g.rows, fmt.Sprintf("%4s  +%d more", "", g.hidden), pen)
	}
}
