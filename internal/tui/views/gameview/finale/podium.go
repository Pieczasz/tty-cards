package finale

import (
	"fmt"
	"strings"

	"github.com/Pieczasz/tty-cards/internal/tui/styles"
)

const (
	podiumSlots    = 3
	columnGap      = 2
	maxColumnWidth = 18
	floorMargin    = 2
	labelRows      = 2
	minWinnerRows  = 3
	maxWinnerRows  = 10
)

var (
	slotByRank  = [podiumSlots]int{1, 0, 2}
	heightShare = [podiumSlots]float64{1, 0.6, 0.35}
	lowerBlocks = [...]string{" ", "▁", "▂", "▃", "▄", "▅", "▆", "▇"}
)

type column struct {
	standing
	step         int
	x, w, height int
	rising       beat
}

type podium struct {
	columns        []column
	trophy         bool
	floorX, floorY int
	floorW         int
}

func newPodium(o outcome, a arrangement, inner rect, top int) podium {
	onPodium := o.ranked[:min(podiumSlots, len(o.ranked))]
	columnW := min((inner.w-(podiumSlots-1)*columnGap)/podiumSlots, maxColumnWidth)
	width := len(onPodium)*(columnW+columnGap) - columnGap
	left := inner.x + (inner.w-width)/2

	p := podium{
		trophy: a.trophy,
		floorX: max(left-floorMargin, inner.x),
		floorY: top + a.podiumRows() - 1,
		floorW: min(width+2*floorMargin, inner.w),
	}
	for rank, s := range onPodium {
		step := min(s.Place-o.ranked[0].Place, podiumSlots-1)
		p.columns = append(p.columns, column{
			standing: s, step: step, rising: columnBeats[rank],
			x: left + slotByRank[rank]*(columnW+columnGap), w: columnW,
			height: round(float64(a.winnerRows()) * heightShare[step]),
		})
	}
	return p
}

func (p podium) impactPoint() (x, y int) {
	winner := p.columns[0]
	top := p.floorY - winner.height
	if p.trophy {
		return winner.trophyX() + trophyCols/2, top - trophyRows + trophyRows/2
	}
	return winner.x + winner.w/2, top - labelRows
}

func (c column) trophyX() int {
	return c.x + (c.w-trophyCols)/2
}

func (st *stage) drawPodium() {
	p := st.scene.podium
	floorPen := st.pens.floor
	if flashBeat.running(st.now) {
		floorPen = st.pens.accent
	}
	st.canvas.text(p.floorX, p.floorY, strings.Repeat("─", p.floorW), floorPen)

	for rank, c := range p.columns {
		if st.now < c.rising.start {
			continue
		}
		top := st.drawColumn(c, p.floorY)
		if p.trophy && rank == 0 {
			top -= trophyRows
			st.drawTrophy(c.trophyX(), top)
		}
		st.drawLabels(c, top-labelRows)
	}
}

func (st *stage) drawColumn(c column, floorY int) (top int) {
	colours := st.pens.podium[c.step]
	if c.Left {
		colours = st.pens.left
	}
	eighths := round(easeOutQuint(c.rising.progress(st.now)) * float64(c.height*len(lowerBlocks)))
	fullRows, partial := eighths/len(lowerBlocks), eighths%len(lowerBlocks)

	top = floorY - fullRows
	for y := top; y < floorY; y++ {
		st.canvas.text(c.x, y, strings.Repeat(" ", c.w), colours.fill)
	}
	if fullRows > 0 {
		st.canvas.centred(c.x, c.w, top, styles.Ordinal(c.Place), colours.fill)
	}
	if partial > 0 {
		top--
		st.canvas.text(c.x, top, strings.Repeat(lowerBlocks[partial], c.w), colours.edge)
	}
	return top
}

func (st *stage) drawLabels(c column, y int) {
	finalNamePen, finalResultPen := st.pens.nameOf(c.standing, st.pens.bold), st.pens.text
	if c.Left {
		finalResultPen = st.pens.dim
	}
	shown := beat{c.rising.start, 150 * ms}.progress(st.now)
	namePen, visible := st.pens.fadeIn(finalNamePen, shown)
	if !visible {
		return
	}
	resultPen, _ := st.pens.fadeIn(finalResultPen, shown)
	st.canvas.centred(c.x, c.w, y, c.label(c.w), namePen)
	st.canvas.centred(c.x, c.w, y+1, st.outcome.countedUp(c.standing, c.rising.progress(st.now)), resultPen)
}

func (o outcome) countedUp(s standing, progress float64) string {
	counted := round(easeOutQuint(progress) * float64(s.Result))
	return fmt.Sprintf("%*s", len(o.result(s)), o.resultCountedTo(s, counted))
}
