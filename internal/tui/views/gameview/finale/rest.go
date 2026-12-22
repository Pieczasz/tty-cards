package finale

import (
	"fmt"

	"github.com/Pieczasz/tty-cards/internal/tui/styles"
)

const (
	restGap     = 4
	fieldGap    = 2
	placeWidth  = 4
	maxNameW    = 16
	minNameW    = 4
	maxRestCols = 3
	youTag      = " (you)"
)

type restGrid struct {
	entries                []standing
	from                   int
	cols, rows, more       int
	maxCols                int
	nameW, valueW, ratingW int
	x, y                   int
}

func newRestGrid(tb table, width int) restGrid {
	from := min(podiumSlots, len(tb.ranked))
	g := restGrid{entries: tb.ranked[from:], from: from}
	for _, s := range g.entries {
		g.nameW = max(g.nameW, len(nameLabel(s)))
		g.valueW = max(g.valueW, len(tb.value(s, s.Result)))
		if s.Rated && !s.Left {
			g.ratingW = max(g.ratingW, len(signed(s.RatingDelta)))
		}
	}
	g.nameW = min(g.nameW, maxNameW)
	if over := g.rowWidth() - width; over > 0 {
		g.nameW = max(g.nameW-over, minNameW)
	}
	g.maxCols = min(max((width+restGap)/(g.rowWidth()+restGap), 1), maxRestCols)
	return g.withCols(1)
}

func nameLabel(s standing) string {
	if s.viewer {
		return s.Name + youTag
	}
	return s.Name
}

func fitName(s standing, width int) string {
	if !s.viewer {
		return styles.PadTruncate(s.Name, width)
	}
	if width <= len(youTag) {
		return styles.PadTruncate("you", width)
	}
	name := styles.PadTruncate(s.Name, min(len(s.Name), width-len(youTag)))
	return styles.PadTruncate(name+youTag, width)
}

func (g restGrid) rowWidth() int {
	w := placeWidth + fieldGap + g.nameW + fieldGap + g.valueW
	if g.ratingW > 0 {
		w += fieldGap + g.ratingW
	}
	return w
}

func (g restGrid) count() int {
	return len(g.entries)
}

func (g restGrid) preferredCols() int {
	if g.count() <= 3 {
		return 1
	}
	return min(2, g.maxCols)
}

func (g restGrid) withCols(cols int) restGrid {
	g.cols = min(max(cols, 1), g.maxCols)
	g.rows = (g.count() + g.cols - 1) / g.cols
	g.more = 0
	return g
}

func (g restGrid) withoutRows() restGrid {
	g.rows, g.more = 0, 0
	return g
}

func (g restGrid) fit(rows int) restGrid {
	if g.rows <= rows {
		return g
	}
	g.rows = max(rows-1, 0)
	g.more = g.count() - g.rows*g.cols
	return g
}

func (g restGrid) height() int {
	if g.more > 0 {
		return g.rows + 1
	}
	return g.rows
}

func (g restGrid) width() int {
	if g.count() == 0 {
		return 0
	}
	return g.cols*g.rowWidth() + (g.cols-1)*restGap
}

func (g restGrid) cellAt(i int) (x, y int) {
	col, row := i/max(g.rows, 1), i%max(g.rows, 1)
	return g.x + col*(g.rowWidth()+restGap), g.y + row
}

func (g restGrid) shown() int {
	return min(g.rows*g.cols, g.count())
}

func (g restGrid) row(tb table, s standing) string {
	line := fmt.Sprintf("%*s%*s%s%*s%*s",
		placeWidth, styles.Ordinal(s.Place), fieldGap, "", fitName(s, g.nameW), fieldGap, "", g.valueW, tb.value(s, s.Result))
	if g.ratingW > 0 && s.Rated && !s.Left {
		line += fmt.Sprintf("%*s%*s", fieldGap, "", g.ratingW, signed(s.RatingDelta))
	}
	return line
}

func drawRest(st *stage) {
	c, g, tb, tl, pn, t := st.c, st.s.rest, st.tb, st.tl, st.pn, st.t
	for i := range g.shown() {
		pen, ok := pn.textFade.at(tl.restRow(i).progress(t))
		if !ok {
			continue
		}
		s := g.entries[i]
		x, y := g.cellAt(i)
		c.text(x, y, g.row(tb, s), restPen(pn, s, pen))
		if g.ratingW > 0 && s.Rated && !s.Left && pen == pn.textFade[fadeSteps-1] {
			c.text(x+g.rowWidth()-g.ratingW, y, fmt.Sprintf("%*s", g.ratingW, signed(s.RatingDelta)), deltaPen(pn, s.RatingDelta))
		}
	}
	if g.more > 0 {
		drawMore(st)
	}
}

func drawMore(st *stage) {
	g := st.s.rest
	if pen, ok := st.pn.textFade.at(st.tl.restRow(g.shown()).progress(st.t)); ok {
		st.c.text(g.x, g.y+g.rows, fmt.Sprintf("%*s%*s+%d more", placeWidth, "", fieldGap, "", g.more), pen)
	}
}

func restPen(pn pens, s standing, faded string) string {
	switch {
	case faded != pn.textFade[fadeSteps-1]:
		return faded
	case s.Left:
		return pn.dim
	case s.viewer:
		return pn.you
	}
	return pn.text
}

func deltaPen(pn pens, delta int) string {
	switch {
	case delta > 0:
		return pn.success
	case delta < 0:
		return pn.failure
	}
	return pn.muted
}
