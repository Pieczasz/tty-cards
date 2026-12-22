package finale

import (
	"time"

	"github.com/Pieczasz/tty-cards/internal/tui/components"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
)

var (
	skipHints     = []styles.Hint{{Key: "any key", Label: "skip"}}
	continueHints = []styles.Hint{{Key: components.KeyEnter, Label: "continue"}}
)

type stage struct {
	c      *canvas
	s      scene
	tb     table
	tl     timeline
	pn     pens
	theme  *styles.Theme
	sparks []spark
	flakes []flake
	t      time.Duration
	frame  int
	last   bool
}

func (st *stage) render() string {
	drawBanner(st)
	drawLines(st)
	drawPodium(st)
	drawRest(st)
	drawFrame(st)
	drawFooter(st)
	drawRing(st)
	drawSparks(st)
	drawConfetti(st)
	return st.c.String()
}

func drawLines(st *stage) {
	pen, ok := st.pn.textFade.at(st.tl.subtitle.progress(st.t))
	if !ok {
		return
	}
	final := pen == st.pn.textFade[fadeSteps-1]
	for _, l := range st.s.lines {
		p := pen
		if final {
			p = l.pen(st.pn)
		}
		st.c.centred(st.s.inner.x, st.s.inner.w, l.y, l.text, p)
	}
}

func drawFooter(st *stage) {
	hints := skipHints
	switch {
	case st.last:
		hints = continueHints
	case st.t < carryOverGuard:
		return
	}
	rows := parseStyled(st.theme.KeyBar(st.s.inner.w, hints...))
	if len(rows) == 0 {
		return
	}
	st.c.blit(st.s.inner.x+max(st.s.inner.w-len(rows[0]), 0)/2, st.s.footerY, rows[:1])
}

type point struct {
	x, y  int
	glyph string
}

func perimeter(box rect) (clockwise, counter []point) {
	if box.w < 2 || box.h < 2 {
		return nil, nil
	}
	right, bottom, mid := box.x+box.w-1, box.y+box.h-1, box.x+box.w/2
	for x := mid; x < right; x++ {
		clockwise = append(clockwise, point{x, box.y, "─"})
	}
	clockwise = append(clockwise, point{right, box.y, "╮"})
	for y := box.y + 1; y < bottom; y++ {
		clockwise = append(clockwise, point{right, y, "│"})
	}
	clockwise = append(clockwise, point{right, bottom, "╯"})
	for x := right - 1; x >= mid; x-- {
		clockwise = append(clockwise, point{x, bottom, "─"})
	}
	return clockwise, mirror(clockwise, box)
}

func mirror(path []point, box rect) []point {
	out := make([]point, 0, len(path))
	flip := map[string]string{"╮": "╭", "╯": "╰"}
	for _, p := range path {
		x := 2*box.x + box.w - 1 - p.x
		if x == p.x {
			continue
		}
		g := p.glyph
		if f, ok := flip[g]; ok {
			g = f
		}
		out = append(out, point{x, p.y, g})
	}
	return out
}

func drawFrame(st *stage) {
	p := st.tl.trace.progress(st.t)
	if p <= 0 {
		return
	}
	cw, ccw := perimeter(st.s.box)
	drawTrace(st, cw, p)
	drawTrace(st, ccw, p)
}

func drawTrace(st *stage, path []point, p float64) {
	n := int(easeInOut(p) * float64(len(path)))
	for i, pt := range path[:min(n, len(path))] {
		pen := st.pn.border
		if i == n-1 && p < 1 {
			pen = st.pn.tip
		}
		st.c.set(pt.x, pt.y, pt.glyph, pen)
	}
}
