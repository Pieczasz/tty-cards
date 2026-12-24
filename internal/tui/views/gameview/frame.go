package gameview

import (
	"strconv"

	"github.com/Pieczasz/tty-cards/internal/tui/components"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"

	lg "charm.land/lipgloss/v2"
)

const (
	compactHeight      = 40
	compactWidth       = 80
	superCompactHeight = 26
	superCompactWidth  = 72
)

func IsCompact(width, height int) bool {
	return height < compactHeight || width < compactWidth
}

func isSuperCompact(width, height int) bool {
	return height < superCompactHeight || width < superCompactWidth
}

func RenderBands(term router.Terminal, top, player string, hints []styles.Hint, mid func(height int) string) string {
	topBand := renderTopBand(term, top)
	botBand := renderBottomBand(term, player, hints)
	midHeight := max(term.Height-lg.Height(topBand)-lg.Height(botBand), 0)

	return styles.Clamp(term.Width, term.Height, styles.JoinVertical(lg.Left,
		styles.PadCenter(term.Width, topBand),
		styles.Clamp(term.Width, midHeight, mid(midHeight)),
		styles.PadCenter(term.Width, botBand),
	))
}

func renderTopBand(term router.Terminal, top string) string {
	if isSuperCompact(term.Width, term.Height) {
		return styles.Clamp(term.Width, styles.Unlimited, top)
	}
	return styles.Clamp(term.Width, styles.Unlimited, styles.MarginTop(1, top))
}

func renderBottomBand(term router.Terminal, player string, hints []styles.Hint) string {
	hintLine := styles.CentreWrapped(term.Width, term.Palette().KeyBar(term.Width, hints...))

	var band string
	if IsCompact(term.Width, term.Height) {
		band = styles.JoinVertical(lg.Center, player, hintLine)
	} else {
		band = styles.MarginBottom(1, styles.JoinVertical(lg.Center, player, styles.MarginTop(1, hintLine)))
	}
	return styles.Clamp(term.Width, styles.Unlimited, band)
}

func RenderTableRow(width, height int, left, center, right string) string {
	side := SideWidth(width, left, right)
	centerWidth := max(width-2*side, 0)

	return styles.JoinHorizontal(lg.Top,
		styles.Place(side, height, lg.Left, lg.Center, styles.Clamp(side, height, left)),
		styles.Place(centerWidth, height, lg.Center, lg.Center, styles.Clamp(centerWidth, height, center)),
		styles.Place(side, height, lg.Right, lg.Center, styles.Clamp(side, height, right)),
	)
}

func SideWidth(width int, left, right string) int {
	return min(max(styles.Width(left), styles.Width(right)), maxSideWidth(width))
}

func SideRoom(width, center int) int {
	return min((width-center)/2, maxSideWidth(width))
}

func maxSideWidth(width int) int {
	return width / 3
}

var (
	SelectHint = styles.Hint{Key: "←/→", Label: "select"}
	JumpHint   = styles.Hint{Key: "0-9", Label: "jump"}
	LeaveHint  = styles.Hint{Key: components.KeyEsc, Label: "leave"}

	handKeyHints    = []styles.Hint{SelectHint, JumpHint, {Key: components.KeyEnter, Label: "play"}, {Key: "d", Label: "draw"}, LeaveHint}
	WaitingKeyHints = []styles.Hint{SelectHint, JumpHint, LeaveHint}
	pickerKeyHints  = []styles.Hint{
		{Key: "←/→/↑/↓", Label: "select"}, {Key: components.KeyEnter, Label: "pick"}, {Key: components.KeyEsc, Label: "back"},
	}
)

func (s *Session) DealHints(nextHand int, leave styles.Hint) []styles.Hint {
	deal := "deal hand " + strconv.Itoa(nextHand)
	switch {
	case s.Base.MyTurn:
		return []styles.Hint{{Key: components.KeyEnter, Label: deal}, leave}
	case s.Base.CurrentPlayerName == "":
		return []styles.Hint{{Label: "waiting for the next hand"}, leave}
	}
	return []styles.Hint{{Label: "waiting for " + s.Base.CurrentPlayerName + " to " + deal}, leave}
}

func HandWidth(width int) int {
	return max(width-2, 0)
}

const (
	tableRows              = 12
	statusRows             = 3
	opponentRows           = 2
	opponentRowsUnmargined = 1
)

const (
	miniTableRows = 4
	stackedTopRow = 1
	refusalRow    = 1
)

func HandLayout(width, height, handSize, opponents int) (rows int, miniPiles bool) {
	fans := func(rows int) bool { return FansHand(handSize, HandWidth(width), rows) }
	underPiles := HandRows(width, height)
	underMiniPiles := handRowsBeside(width, height, max(miniTableRows, crowdRows(opponents)))
	if !fans(underPiles) && fans(underMiniPiles) {
		return underMiniPiles, true
	}
	return underPiles, false
}

func crowdRows(opponents int) int {
	sideSeats := len(SplitZones(make([]struct{}, opponents)).Left)
	return sideSeats*seatLabelRows + stackedTopRow + refusalRow
}

func HandRows(width, height int) int {
	return handRowsBeside(width, height, tableRows)
}

func handRowsBeside(width, height, table int) int {
	if !IsCompact(width, height) {
		return unlimitedRows
	}
	top := opponentRows
	if isSuperCompact(width, height) {
		top = opponentRowsUnmargined
	}
	rows := height - top - table - statusRows - styles.KeyBarRows(width, handKeyHints...)
	return max(rows, 1)
}
