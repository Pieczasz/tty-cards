package poker

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Pieczasz/tty-cards/internal/game"
	logic "github.com/Pieczasz/tty-cards/internal/game/poker"
	"github.com/Pieczasz/tty-cards/internal/tui/components"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/views/gameview"

	tea "charm.land/bubbletea/v2"
	lg "charm.land/lipgloss/v2"
)

func (m *model) View() tea.View {
	if screen, ok := m.Overlay(); ok {
		return tea.NewView(screen)
	}
	if m.handComplete || m.matchComplete {
		return tea.NewView(m.renderHandOver())
	}
	if m.Base.Phase != game.Playing {
		return tea.NewView(gameview.RenderWaitingScreen(m.Global.Terminal))
	}

	return tea.NewView(m.renderTable())
}

func (m *model) seatZones() gameview.TableZones[seat] {
	hero := slices.IndexFunc(m.seats, func(s seat) bool { return s.IsHero })
	if hero < 0 {
		return gameview.SplitZones(m.seats)
	}
	return gameview.SplitZones(slices.Concat(m.seats[hero+1:], m.seats[:hero]))
}

func (m *model) renderTopRow(seats []seat, look seatLook, margin bool) string {
	if len(seats) == 0 {
		return ""
	}
	row := styles.JoinHorizontal(lg.Bottom, m.renderSeats(seats, look, gameview.OrientationTop)...)
	if margin {
		return styles.MarginTop(1, row)
	}
	return row
}

func (m *model) renderSideStack(seats []seat, look seatLook, orientation gameview.Orientation) string {
	if len(seats) == 0 {
		return ""
	}
	return styles.JoinVertical(lg.Center, m.renderSeats(seats, look, orientation)...)
}

func (m *model) renderSeats(seats []seat, look seatLook, orientation gameview.Orientation) []string {
	rendered := make([]string, 0, len(seats))
	for _, s := range seats {
		rendered = append(rendered, m.renderSeat(s, look, orientation))
	}
	return rendered
}

func (m *model) renderCenter(compact bool) string {
	t := m.Global.Palette()
	board := m.renderBoard(compact)
	potLine := t.Accented.Render(fmt.Sprintf("POT %d", m.pot))
	street := t.Accented.Render(fmt.Sprintf("%s · hand %d/%d", m.street, m.handNumber, m.handsTotal))
	betLine := t.Muted.Render(fmt.Sprintf("bet %d · to call %d", m.currentBet, m.toCall))

	return styles.JoinVertical(lg.Center, board, "", potLine, m.renderPotDetail(styles.Width(board)), street, betLine)
}

func (m *model) renderPotDetail(width int) string {
	t := m.Global.Palette()
	if len(m.pots) < 2 {
		return renderChipStack(t, m.pot)
	}
	named := make([]string, 0, len(m.pots))
	named = append(named, fmt.Sprintf("main %d", m.pots[0]))
	for _, pot := range m.pots[1:] {
		named = append(named, fmt.Sprintf("side %d", pot))
	}
	sides := len(m.pots) - 1
	return t.Muted.Render(gameview.FirstFitting(width, strings.Join(named, factSeparator),
		fmt.Sprintf("main %d + %d side", m.pots[0], sides), fmt.Sprintf("%d pots", len(m.pots))))
}

func (m *model) renderBoard(compact bool) string {
	t := m.Global.Palette()
	slots := make([]string, logic.BoardSize)
	for i := range slots {
		switch {
		case i < len(m.board) && compact:
			slots[i] = components.RenderMiniCard(t, m.board[i])
		case i < len(m.board):
			slots[i] = components.RenderCard(t, m.board[i])
		case compact:
			slots[i] = components.MiniCardSlot(t)
		default:
			slots[i] = components.EmptyCardSlot(t)
		}
	}
	return styles.JoinHorizontal(lg.Bottom, slots...)
}

type seatLook struct {
	compact bool
	width   int
}

func (m *model) renderSeat(s seat, look seatLook, orientation gameview.Orientation) string {
	const padding = 1
	inner := look.width - 2*padding
	cards, clock := m.renderSeatCards(s, look.compact), m.seatClock(s)
	if besideShortCards := look.compact && orientation != gameview.OrientationTop; besideShortCards {
		cards, clock = gameview.AttachTurnClock(cards, clock, orientation), ""
	}

	rows := []string{cards, m.renderSeatName(s, inner), m.renderSeatStack(s, inner)}
	if !look.compact {
		rows = append(rows, renderChipStack(m.Global.Palette(), s.Chips))
	}
	block := styles.PadSides(padding, styles.JoinVertical(lg.Center, rows...))
	return gameview.AttachTurnClock(block, clock, orientation)
}

func (m *model) seatClock(s seat) string {
	heroClockIsOnTheStatusLine := s.IsHero
	if !s.IsTurn || heroClockIsOnTheStatusLine {
		return ""
	}
	return gameview.RenderTurnClock(m.Global.Palette(), m.Base.TurnRemaining, false)
}

func (m *model) heroClock() time.Duration {
	if !m.Base.MyTurn {
		return 0
	}
	return m.Base.TurnRemaining
}

func (m *model) renderSeatName(s seat, width int) string {
	t := m.Global.Palette()
	style, badges := seatNameStyle(t, s), seatBadges(s)
	if badges != "" {
		badges = " " + t.SuccessText.Render(badges)
	}
	name := styles.Truncate(s.Name, width-styles.Width(badges)-style.GetHorizontalFrameSize())
	return style.Render(name) + badges
}

func seatNameStyle(t *styles.Theme, s seat) lg.Style {
	switch {
	case s.IsTurn:
		return t.TurnName
	case s.Folded:
		return t.Dim
	}
	return lg.NewStyle().Bold(true).Foreground(t.Accent)
}

func (m *model) renderSeatStack(s seat, width int) string {
	t := m.Global.Palette()
	switch {
	case s.Folded && s.Chips == 0:
		return t.Dim.Render("out")
	case s.Folded:
		return t.Dim.Render("folded")
	}
	chips, allIn := strconv.FormatUint(uint64(s.Chips), 10), ""
	if s.AllIn {
		allIn = " " + t.Accented.Render("ALL-IN")
	}
	if s.Bet == 0 {
		return t.Muted.Render(chips) + allIn
	}
	short := t.Muted.Render(fmt.Sprintf("%s bet %d", chips, s.Bet))
	if s.AllIn {
		short = t.Muted.Render(strconv.FormatUint(uint64(s.Bet), 10)) + allIn
	}
	return gameview.FirstFitting(width, t.Muted.Render(fmt.Sprintf("%s · bet %d", chips, s.Bet))+allIn, short)
}

func seatBadges(s seat) string {
	var b []string
	if s.IsDealer {
		b = append(b, "D")
	}
	if s.IsSB {
		b = append(b, "SB")
	}
	if s.IsBB {
		b = append(b, "BB")
	}
	return strings.Join(b, "/")
}

func (m *model) renderSeatCards(s seat, compact bool) string {
	t := m.Global.Palette()
	if len(s.Hole) != logic.HoleCards {
		return renderCardBacks(t, s.HandSize, compact)
	}
	if compact {
		return styles.JoinHorizontal(lg.Center,
			components.RenderMiniCard(t, s.Hole[0]),
			components.RenderMiniCard(t, s.Hole[1]))
	}
	return styles.JoinHorizontal(lg.Bottom,
		components.RenderCard(t, s.Hole[0]),
		components.RenderCard(t, s.Hole[1]),
	)
}

func renderCardBacks(t *styles.Theme, count int, compact bool) string {
	if compact {
		return strings.Repeat(components.MiniCardBack(t), count)
	}
	return styles.JoinHorizontal(lg.Bottom, slices.Repeat([]string{components.FaceDownCard(t)}, count)...)
}

func (m *model) renderHero(compact bool) string {
	t := m.Global.Palette()
	var seatBlock string
	if hero := m.heroSeat(); hero != nil {
		seatBlock = m.renderSeat(*hero, seatLook{compact: compact, width: m.Global.Width}, gameview.OrientationTop)
	}
	status := gameview.RenderStatus(t, m.Base.CurrentPlayerName, m.Base.MyTurn, m.heroClock())

	block := gameview.RenderHeroBand(t, m.ActionErr, seatBlock, status, m.renderActionBar())
	if !compact {
		return styles.MarginBottom(1, block)
	}
	return block
}

func (m *model) renderActionBar() string {
	t := m.Global.Palette()
	switch {
	case m.raising:
		return m.renderRaisePrompt()
	case m.pendingAllIn != nil:
		return m.renderAllInPrompt()
	}
	if !m.Base.MyTurn {
		return t.KeyBar(m.Global.Width, waitingHint, gameview.LeaveHint)
	}
	return t.KeyBar(m.Global.Width, append(m.actionOptions(), gameview.LeaveHint)...)
}

var waitingHint = styles.Hint{Label: "waiting for your turn"}

func (m *model) actionOptions() []styles.Hint {
	var options []styles.Hint
	if m.canFold() {
		options = append(options, styles.Hint{Key: "f", Label: "fold"})
	}
	if m.canCheck() {
		options = append(options, styles.Hint{Key: "c", Label: "check"})
	}
	if m.canCall() {
		options = append(options, m.callOption())
	}
	if m.canRaise() {
		options = append(options, styles.Hint{Key: "r", Label: m.betOrRaise()})
	}
	if m.canAllIn() {
		options = append(options, styles.Hint{Key: "a", Label: "all-in"})
	}
	return options
}

func (m *model) betOrRaise() string {
	if m.currentBet == 0 {
		return "bet"
	}
	return "raise"
}

func (m *model) callOption() styles.Hint {
	call := styles.Hint{Key: "c", Label: fmt.Sprintf("call %d", m.toCall)}
	if hero := m.heroSeat(); hero != nil && m.toCall >= hero.Chips {
		call.Label += " (all-in)"
	}
	return call
}

var (
	allInHints = []styles.Hint{{Key: "y", Label: "yes"}, {Label: "any other key cancels"}}
	raiseHints = []styles.Hint{
		{Key: "←/→", Label: "adjust"}, {Key: components.KeyEnter, Label: "confirm"}, {Key: components.KeyEsc, Label: "cancel"},
	}
)

func (m *model) renderAllInPrompt() string {
	t := m.Global.Palette()
	question := t.Accented.Render(fmt.Sprintf("All in for %d?", m.heroSeat().Chips))
	return styles.JoinVertical(lg.Center, question, t.KeyBar(m.Global.Width, allInHints...))
}

func (m *model) renderRaisePrompt() string {
	t := m.Global.Palette()
	label := "RAISE TO"
	if m.betOrRaise() == "bet" {
		label = "BET"
	}
	total := t.Accented.Render(fmt.Sprintf("%s %d", label, m.raiseAmount))
	bounds := t.Muted.Render(fmt.Sprintf("(min %d, max %d)", m.raiseMin, m.raiseMax))
	keys := t.KeyBar(m.Global.Width, raiseHints...)
	return styles.JoinVertical(lg.Center,
		styles.JoinHorizontal(lg.Center, total, "  ", bounds),
		renderChipRack(t),
		keys,
	)
}
