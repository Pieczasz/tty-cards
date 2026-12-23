package finale

import (
	"strings"

	"github.com/Pieczasz/tty-cards/internal/tui/styles"
)

type rect struct {
	x, y, w, h int
}

const (
	boxBorder    = 1
	boxPadX      = 2
	boxPadY      = 1
	maxBoxHeight = 40
	footerRows   = 2
	maxBanner    = 6
	minColumn    = 3
	maxColumn    = 10
	trophyRows   = 9
	trophyCols   = 11
	labelRows    = 2
)

type scene struct {
	screen  rect
	box     rect
	inner   rect
	banner  banner
	lines   []textLine
	podium  podium
	rest    restGrid
	footerY int
}

type textLine struct {
	y    int
	text string
	pen  func(pens) string
}

type plan struct {
	gaps, trophy bool
	lines        int
	restCols     int
}

func frameBox(w, h int) rect {
	bw := styles.InnerWidth(w) + 2*(boxBorder+boxPadX)
	bh := max(min(h-2, maxBoxHeight), 0)
	return rect{x: max(w-bw, 0) / 2, y: max(h-bh, 0) / 2, w: bw, h: bh}
}

func innerOf(box rect) rect {
	return rect{
		x: box.x + boxBorder + boxPadX, y: box.y + boxBorder + boxPadY,
		w: max(box.w-2*(boxBorder+boxPadX), 0), h: max(box.h-2*(boxBorder+boxPadY), 0),
	}
}

func layout(tb table, w, h int) scene {
	s := scene{screen: rect{w: w, h: h}, box: frameBox(w, h)}
	s.inner = innerOf(s.box)
	s.footerY = s.inner.y + s.inner.h - 1
	room := s.inner.h - footerRows

	grid := newRestGrid(tb, s.inner.w)
	base := choosePlan(tb, grid, s.inner.w, room)
	arranged := s.arrange(tb, base, grid, room)
	if tight := base.tight(); !arranged.banner.figure && tight != base {
		if retry := s.arrange(tb, tight, grid, room); retry.banner.figure {
			return retry
		}
	}
	return arranged
}

func (p plan) tight() plan {
	return plan{lines: p.lines, restCols: p.restCols}
}

func (s scene) arrange(tb table, p plan, grid restGrid, room int) scene {
	guess := p.lineGuess(tb)
	aroundTheGrid := parts{banner: 1, lines: guess, column: minColumn, grid: grid.withoutRows()}
	grid = grid.withCols(p.restCols).fit(room - p.height(aroundTheGrid))

	aroundTheBanner := parts{lines: guess, column: minColumn, grid: grid}
	s.banner = chooseBanner(tb, s.inner.w, room-p.height(aroundTheBanner))
	lines := subtitleLines(tb, s.banner.figure, p.lines, s.inner.w)
	drawn := parts{banner: s.banner.height(), lines: len(lines), grid: grid}
	drawn.column = min(max(room-p.height(drawn), minColumn), maxColumn)

	return s.stack(tb, p, lines, drawn.column, grid, s.inner.y+max(room-p.height(drawn), 0)/2)
}

func (s scene) stack(tb table, p plan, lines []textLine, column int, grid restGrid, y int) scene {
	gap := p.gap()
	s.banner.x, s.banner.y = s.inner.x+(s.inner.w-s.banner.width())/2, y
	y += s.banner.height() + gap
	for i := range lines {
		lines[i].y = y + i
	}
	s.lines = lines
	y += len(lines) + gap
	s.podium = newPodium(tb, s.inner, p.trophy, column, y)
	y = s.podium.bottom() + gap
	grid.x, grid.y = s.inner.x+(s.inner.w-grid.width())/2, y
	s.rest = grid
	return s
}

func (p plan) gap() int {
	if p.gaps {
		return 1
	}
	return 0
}

func (p plan) lineGuess(tb table) int {
	return min(p.lines, len(tb.allLines()))
}

type parts struct {
	banner, lines, column int
	grid                  restGrid
}

func (p plan) height(of parts) int {
	gap := p.gap()
	rows := of.banner + gap + of.lines + gap + podiumHeight(p.trophy, of.column)
	if of.grid.count() > 0 {
		rows += gap + of.grid.height()
	}
	return rows
}

func plans(grid restGrid) []plan {
	preferred := grid.preferredCols()
	return []plan{
		{gaps: true, trophy: true, lines: 3, restCols: preferred},
		{gaps: true, lines: 3, restCols: preferred},
		{gaps: true, lines: 1, restCols: preferred},
		{lines: 1, restCols: preferred},
		{lines: 1, restCols: grid.maxCols},
	}
}

func choosePlan(tb table, grid restGrid, width, room int) plan {
	all := plans(grid)
	for _, p := range all {
		if p.trophy && width < podiumSlots*trophyCols {
			continue
		}
		column := minColumn
		if p.trophy {
			column = minColumn + 1
		}
		smallest := parts{banner: 1, lines: p.lineGuess(tb), column: column, grid: grid.withCols(p.restCols)}
		if p.height(smallest) <= room {
			return p
		}
	}
	return all[len(all)-1]
}

func (tb table) allLines() []string {
	return nonEmpty(tb.leadLine(), tb.viewerLine(), tb.leaverLine())
}

func nonEmpty(lines ...string) []string {
	out := lines[:0:0]
	for _, l := range lines {
		if l != "" {
			out = append(out, l)
		}
	}
	return out
}

func subtitleLines(tb table, figure bool, limit, width int) []textLine {
	lines := make([]textLine, 0, 3)
	if figure {
		lines = append(lines, textLine{text: tb.leadLine(), pen: func(p pens) string { return p.bold }})
	}
	if v := tb.viewerLine(); v != "" {
		lines = append(lines, textLine{text: v, pen: func(p pens) string { return p.muted }})
	}
	if l := tb.leaverLine(); l != "" {
		lines = append(lines, textLine{text: l, pen: func(p pens) string { return p.alarm }})
	}
	if len(lines) > limit {
		lines = squeeze(lines, limit, width)
	}
	return clipLines(lines, width)
}

func squeeze(lines []textLine, limit, width int) []textLine {
	joined := lines[0]
	for _, l := range lines[1:] {
		if len(joined.text)+len(" · ")+len(l.text) <= width {
			joined.text += " · " + l.text
		}
	}
	return []textLine{joined}[:min(limit, 1)]
}

func clipLines(lines []textLine, width int) []textLine {
	for i := range lines {
		lines[i].text = styles.PadTruncate(lines[i].text, width)
		lines[i].text = strings.TrimRight(lines[i].text, " ")
	}
	return lines
}
