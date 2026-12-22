package finale

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/Pieczasz/tty-cards/internal/tui/styles"
)

const (
	columnGap   = 2
	minColumnW  = 8
	maxColumnW  = 18
	floorMargin = 2
	eighths     = 8
	labelFadeIn = 150 * time.Millisecond
)

var lowerBlocks = [eighths]string{" ", "▁", "▂", "▃", "▄", "▅", "▆", "▇"}

var slotOrder = [][]int{nil, {0}, {1, 0}, {1, 0, 2}}

var heightShare = [podiumSlots]float64{1, 0.6, 0.35}

type column struct {
	rank   int
	x, w   int
	height int
}

type podium struct {
	columns []column
	trophy  bool
	floorY  int
	floorX  int
	floorW  int
	ratingY int
}

func (tb table) podiumRated() bool {
	for _, s := range tb.ranked[:min(podiumSlots, len(tb.ranked))] {
		if s.Rated && !s.Left {
			return true
		}
	}
	return false
}

func podiumHeight(tb table, trophy bool, full int) int {
	rows := labelRows + full + 1
	if trophy {
		rows += trophyRows
	}
	if tb.podiumRated() {
		rows++
	}
	return rows
}

func columnWidth(innerW int) int {
	return min(max((innerW-(podiumSlots-1)*columnGap)/podiumSlots, minColumnW), maxColumnW)
}

func newPodium(tb table, inner rect, trophy bool, full, top int) podium {
	order := slotOrder[min(podiumSlots, len(tb.ranked))]
	cw := columnWidth(inner.w)
	total := len(order)*cw + max(len(order)-1, 0)*columnGap
	x0 := inner.x + (inner.w-total)/2
	p := podium{trophy: trophy, ratingY: -1}
	p.floorY = top + labelRows + full
	if trophy {
		p.floorY += trophyRows
	}
	p.floorX = max(x0-floorMargin, inner.x)
	p.floorW = min(total+2*floorMargin, inner.w)
	for slot, rank := range order {
		p.columns = append(p.columns, column{rank: rank, x: x0 + slot*(cw+columnGap), w: cw, height: heightFor(tb, rank, full)})
	}
	if tb.podiumRated() {
		p.ratingY = p.floorY + 1
	}
	return p
}

func heightFor(tb table, rank, full int) int {
	rel := min(max(tb.ranked[rank].Place-tb.ranked[0].Place, 0), podiumSlots-1)
	return max(int(math.Round(float64(full)*heightShare[rel])), 1)
}

func (p podium) bottom() int {
	if p.ratingY >= 0 {
		return p.ratingY + 1
	}
	return p.floorY + 1
}

func (p podium) winner() (column, bool) {
	for _, c := range p.columns {
		if c.rank == 0 {
			return c, true
		}
	}
	return column{}, false
}

func (p podium) trophyAt() (x, y int) {
	c, _ := p.winner()
	return c.x + (c.w-trophyCols)/2, p.floorY - c.height - trophyRows
}

func (p podium) impactPoint() (x, y int) {
	c, ok := p.winner()
	if !ok {
		return 0, 0
	}
	if p.trophy {
		tx, ty := p.trophyAt()
		return tx + trophyCols/2, ty + trophyRows/2
	}
	return c.x + c.w/2, p.floorY - c.height - labelRows
}

type rise struct {
	full, partial int
}

func riseAt(c column, progress float64) rise {
	e := int(math.Round(easeOut(progress) * float64(c.height*eighths)))
	return rise{full: e / eighths, partial: e % eighths}
}

func (r rise) top(floorY int) int {
	top := floorY - r.full
	if r.partial > 0 {
		top--
	}
	return top
}

func drawPodium(st *stage) {
	p := st.s.podium
	st.c.text(p.floorX, p.floorY, strings.Repeat("─", p.floorW), floorPen(st))
	for _, col := range p.columns {
		b := st.tl.columns[col.rank]
		if st.t < b.start {
			continue
		}
		r := riseAt(col, b.progress(st.t))
		drawBody(st, col, r, p.floorY)
		labelsY := r.top(p.floorY) - labelRows
		if p.trophy && col.rank == 0 {
			drawTrophy(st, col.x+(col.w-trophyCols)/2, r.top(p.floorY)-trophyRows)
			labelsY -= trophyRows
		}
		drawLabels(st, col, labelsY, b)
	}
	drawRatings(st)
}

const floorFlash = 150 * time.Millisecond

func floorPen(st *stage) string {
	if (beat{st.tl.impact(), floorFlash}).running(st.t) {
		return st.pn.tip
	}
	return st.pn.floor
}

func columnPens(pn pens, s standing, rel int) (edge, fill string) {
	if s.Left {
		return pn.gone, pn.goneInk
	}
	return pn.podium[rel], pn.fill[rel]
}

func drawBody(st *stage, col column, r rise, floorY int) {
	c, tb := st.c, st.tb
	s := tb.ranked[col.rank]
	rel := min(max(s.Place-tb.ranked[0].Place, 0), podiumSlots-1)
	edge, fill := columnPens(st.pn, s, rel)
	for row := range r.full {
		c.text(col.x, floorY-1-row, strings.Repeat(" ", col.w), fill)
	}
	if r.partial > 0 {
		c.text(col.x, floorY-1-r.full, strings.Repeat(lowerBlocks[r.partial], col.w), edge)
	}
	if r.full > 0 {
		c.centred(col.x, col.w, floorY-r.full, styles.Ordinal(s.Place), fill)
	}
}

func drawLabels(st *stage, col column, y int, b beat) {
	c, tb, pn, t := st.c, st.tb, st.pn, st.t
	pen, ok := pn.textFade.at(beat{b.start, labelFadeIn}.progress(t))
	if !ok {
		return
	}
	s := tb.ranked[col.rank]
	namePen, valuePen := pen, pen
	if pen == pn.textFade[fadeSteps-1] {
		namePen, valuePen = labelPens(pn, s)
	}
	c.centred(col.x, col.w, y, strings.TrimRight(fitName(s, min(len(nameLabel(s)), col.w)), " "), namePen)
	c.centred(col.x, col.w, y+1, countedValue(tb, s, b.progress(t)), valuePen)
}

func labelPens(pn pens, s standing) (name, value string) {
	switch {
	case s.Left:
		return pn.dim, pn.dim
	case s.viewer:
		return pn.you, pn.text
	}
	return pn.bold, pn.text
}

func countedValue(tb table, s standing, progress float64) string {
	final := tb.value(s, s.Result)
	n := int(math.Round(easeOut(progress) * float64(s.Result)))
	return fmt.Sprintf("%*s", len(final), tb.value(s, n))
}

func drawRatings(st *stage) {
	c, p, tb, pn := st.c, st.s.podium, st.tb, st.pn
	if p.ratingY < 0 {
		return
	}
	faded, ok := pn.textFade.at(st.tl.ratings.progress(st.t))
	if !ok {
		return
	}
	for _, col := range p.columns {
		s := tb.ranked[col.rank]
		if !s.Rated || s.Left {
			continue
		}
		label := ratingLabel(s.RatingDelta, col.w)
		pen := faded
		if faded == pn.textFade[fadeSteps-1] {
			pen = deltaPen(pn, s.RatingDelta)
		}
		c.centred(col.x, col.w, p.ratingY, label, pen)
	}
}

func ratingLabel(delta, width int) string {
	if long := "rating " + signed(delta); len(long) <= width {
		return long
	}
	return signed(delta)
}
