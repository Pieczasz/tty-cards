package finale

import "github.com/Pieczasz/tty-cards/internal/tui/styles"

type rect struct {
	x, y, w, h int
}

const (
	boxChromeX = 3
	boxChromeY = 2
	footerRows = 2
)

type scene struct {
	box, inner rect
	banner     banner
	lines      []textLine
	linesY     int
	podium     podium
	rest       restGrid
}

func newScene(o outcome, width, height int) scene {
	boxW, boxH := styles.BoxSize(width, height)
	box := rect{x: (width - boxW) / 2, y: (height - boxH) / 2, w: boxW, h: boxH}
	inner := rect{x: box.x + boxChromeX, y: box.y + boxChromeY, w: boxW - 2*boxChromeX, h: boxH - 2*boxChromeY}
	room := inner.h - footerRows
	a := arrange(o, inner.w, room)

	s := scene{box: box, inner: inner, banner: a.banner, lines: a.lines, rest: a.rest}
	s.banner.x, s.banner.y = inner.x+(inner.w-a.banner.width())/2, inner.y+(room-a.height())/2
	s.linesY = s.banner.y + a.banner.height() + a.gap
	s.podium = newPodium(o, a, inner, s.linesY+len(a.lines)+a.gap)
	s.rest.x, s.rest.y = inner.x+(inner.w-a.rest.width())/2, s.podium.floorY+1+a.gap
	return s
}

type arrangement struct {
	banner    banner
	lines     []textLine
	trophy    bool
	extraRows int
	rest      restGrid
	gap       int
}

func (a arrangement) winnerRows() int {
	return minWinnerRows + a.extraRows
}

func (a arrangement) podiumRows() int {
	rows := labelRows + a.winnerRows() + 1
	if a.trophy {
		rows += trophyRows
	}
	return rows
}

func (a arrangement) height() int {
	rows := a.banner.height() + a.gap + len(a.lines) + a.gap + a.podiumRows()
	if a.rest.height() > 0 {
		rows += a.gap + a.rest.height()
	}
	return rows
}

func arrange(o outcome, width, room int) arrangement {
	a := withBestBanner(o, roomiest(o, width, room), width, room)
	a.extraRows = min(room-a.height(), maxWinnerRows-minWinnerRows)
	return a
}

func roomiest(o outcome, width, room int) arrangement {
	lead := textBanner(o.leadLine(), width)
	texts := append([]textLine{o.lead()}, o.notes()...)
	everyLine, oneLine := subtitle(texts, len(texts), width), subtitle(texts, 1, width)
	grid := newRestGrid(o)
	airy, dense := grid.inColumns(grid.preferredColumns(width)), grid.inColumns(grid.maxColumns(width))

	for _, a := range []arrangement{
		{banner: lead, gap: 1, lines: everyLine, rest: airy, trophy: true},
		{banner: lead, gap: 1, lines: everyLine, rest: airy},
		{banner: lead, gap: 1, lines: oneLine, rest: airy},
		{banner: lead, lines: oneLine, rest: airy},
	} {
		needed := a.height()
		if a.trophy {
			needed += trophyHeadroom
		}
		if needed <= room {
			return a
		}
	}
	last := arrangement{banner: lead, lines: oneLine, rest: dense}
	last.rest = dense.clipped(last.height() - room)
	return last
}

func withBestBanner(o outcome, a arrangement, width, room int) arrangement {
	tight := a
	tight.gap, tight.trophy = 0, false
	for _, candidate := range []arrangement{a, tight} {
		budget := room - candidate.height() + candidate.banner.height()
		if big, ok := bigBanner(o.bannerText(), width, budget); ok {
			candidate.banner = big
			return candidate
		}
	}
	a.lines = subtitle(o.notes(), len(a.lines), width)
	return a
}
