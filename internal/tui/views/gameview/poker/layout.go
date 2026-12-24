package poker

import (
	"github.com/Pieczasz/tty-cards/internal/tui/components"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/views/gameview"

	lg "charm.land/lipgloss/v2"
)

type layout struct {
	artOpponents bool
	artTable     bool
}

var (
	allArt          = layout{artOpponents: true, artTable: true}
	artBoardAndHero = layout{artTable: true}
	allCompact      = layout{}
)

const seatTextRows = 3

type tableParts struct {
	top, left, center, right, hero string
}

func (m *model) renderTable() string {
	p := m.fittingParts()
	midH := max(m.Global.Height-lg.Height(p.top)-lg.Height(p.hero), 0)
	mid := gameview.RenderTableRow(m.Global.Width, midH, p.left, p.center, p.right)

	return styles.Clamp(m.Global.Width, m.Global.Height, styles.JoinVertical(lg.Left,
		styles.PadCenter(m.Global.Width, p.top),
		styles.Clamp(m.Global.Width, midH, mid),
		styles.PadCenter(m.Global.Width, p.hero),
	))
}

func (m *model) fittingParts() tableParts {
	zones := m.seatZones()
	if parts, ok := m.partsWithArt(zones); ok {
		return parts
	}
	return m.withOpponents(m.renderBoardAndHero(allCompact), zones, allCompact)
}

func (m *model) partsWithArt(zones gameview.TableZones[seat]) (tableParts, bool) {
	if gameview.IsCompact(m.Global.Width, m.Global.Height) {
		return tableParts{}, false
	}
	boardAndHero := m.renderBoardAndHero(artBoardAndHero)
	if m.hasRowsForArtSeats(zones, boardAndHero) {
		if parts := m.withOpponents(boardAndHero, zones, allArt); m.fits(parts) {
			return parts, true
		}
	}
	parts := m.withOpponents(boardAndHero, zones, artBoardAndHero)
	return parts, m.fits(parts)
}

func (m *model) renderBoardAndHero(l layout) tableParts {
	return tableParts{center: m.renderCenter(!l.artTable), hero: m.renderHero(!l.artTable)}
}

func (m *model) withOpponents(p tableParts, zones gameview.TableZones[seat], l layout) tableParts {
	look := seatLook{compact: !l.artOpponents, width: m.Global.Width}
	top, side := look, look
	if l == allCompact {
		top.width = m.Global.Width / max(len(zones.Top), 1)
		side.width = gameview.SideRoom(m.Global.Width, styles.Width(p.center))
	}
	p.top = m.renderTopRow(zones.Top, top, l.artTable)
	p.left = m.renderSideStack(zones.Left, side, gameview.OrientationLeft)
	p.right = m.renderSideStack(zones.Right, side, gameview.OrientationRight)
	return p
}

// Drawing card art only to find it does not fit is most of the cost of a frame.
func (m *model) hasRowsForArtSeats(zones gameview.TableZones[seat], boardAndHero tableParts) bool {
	artSeatRows := lg.Height(components.FaceDownCard(m.Global.Palette())) + seatTextRows
	sides := max(len(zones.Left), len(zones.Right)) * artSeatRows
	rows := max(lg.Height(boardAndHero.center), sides) + lg.Height(boardAndHero.hero)
	if len(zones.Top) > 0 {
		rows += artSeatRows + 1
	}
	return rows <= m.Global.Height
}

func (m *model) fits(p tableParts) bool {
	mid := max(lg.Height(p.left), lg.Height(p.center), lg.Height(p.right))
	middleWidth := 2*max(styles.Width(p.left), styles.Width(p.right)) + styles.Width(p.center)
	return lg.Height(p.top)+mid+lg.Height(p.hero) <= m.Global.Height &&
		max(styles.Width(p.top), middleWidth, styles.Width(p.hero)) <= m.Global.Width
}
