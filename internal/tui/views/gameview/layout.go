package gameview

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/tui/components"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/views"

	tea "charm.land/bubbletea/v2"
	lg "charm.land/lipgloss/v2"
)

const unlimitedRows = 0

func fanFits(maxRows int) bool {
	return maxRows <= unlimitedRows || maxRows > components.FanRows
}

func FansHand(handSize, maxWidth, maxRows int) bool {
	_, fitsWidth := components.FanTuck(handSize, cursorOnly, maxWidth)
	return handSize > 0 && fitsWidth && fanFits(maxRows)
}

const cursorOnly = 1

type Hand struct {
	Pack       components.Pack
	Cards      []deck.Card
	Cursor     int
	Staged     map[int]struct{}
	StageLimit int
}

func (h Hand) raised() int {
	return max(h.StageLimit, cursorOnly)
}

func RenderHand(t *styles.Theme, h Hand, maxWidth, maxRows int) string {
	if len(h.Cards) == 0 {
		return ""
	}
	tuck, fitsWidth := components.FanTuck(len(h.Cards), h.raised(), maxWidth)
	if !fitsWidth || !fanFits(maxRows) {
		return components.Strip{
			Pack: h.Pack, Cards: h.Cards, Staged: h.Staged, Cursor: h.Cursor, MaxWidth: maxWidth, MaxRows: maxRows,
		}.Render(t)
	}
	picked := h.picked()
	return styles.JoinVertical(lg.Left,
		components.RenderFan(t, h.Pack, h.Cards, picked, tuck),
		digitKeyRow(t, len(h.Cards), picked, h.Cursor, tuck),
	)
}

func (h Hand) picked() map[int]struct{} {
	if h.Staged == nil {
		return components.Selection(h.Cursor)
	}
	return h.Staged
}

const digitKeys = 10

func digitKeyRow(t *styles.Theme, cards int, picked map[int]struct{}, cursor, tuck int) string {
	var labels strings.Builder
	for i := range cards {
		labels.WriteString(styles.PadCenter(components.CardSlotWidth(i, cards, tuck, picked), digitKeyLabel(t, i, picked, cursor)))
	}
	return labels.String()
}

func digitKeyLabel(t *styles.Theme, i int, picked map[int]struct{}, cursor int) string {
	_, isPicked := picked[i]
	switch {
	case i == cursor && i < digitKeys:
		return t.PlayerItemSelected.Bold(true).Render(">" + strconv.Itoa(i) + "<")
	case i == cursor:
		return t.PlayerItemSelected.Bold(true).Render("^")
	case i >= digitKeys:
		return " "
	case isPicked:
		return t.PlayerItemSelected.Bold(true).Render(strconv.Itoa(i))
	}
	return t.Dim.Render(strconv.Itoa(i))
}

type Orientation int

const (
	OrientationTop Orientation = iota
	OrientationLeft
	OrientationRight
)

const (
	exposedBackRows    = 4
	exposedBackColumns = 7
	topCardsFrame      = exposedBackColumns + 1
	sideCardsFrame     = exposedBackRows + 1
)

func renderTopCards(t *styles.Theme, count, maxWidth int) string {
	if maxWidth > 0 {
		count = min(count, maxWidth-topCardsFrame)
	}
	if count <= 0 {
		return ""
	}

	face := lg.NewStyle().Foreground(t.CardFace)
	leftEdges := face.Render(strings.Repeat("│", count))
	back := lg.NewStyle().Foreground(t.CardBack).Render(strings.Repeat("░", exposedBackColumns))
	bottom := face.Render("╰" + strings.Repeat("┴", count-1) + strings.Repeat("─", exposedBackColumns) + "╯")

	return strings.Repeat(leftEdges+back+face.Render("│")+"\n", exposedBackRows) + bottom
}

type sideStackEdges struct{ top, middle, bottom string }

var (
	leftStackEdges  = sideStackEdges{top: "─────╮", middle: "─────┤", bottom: "─────╯"}
	rightStackEdges = sideStackEdges{top: "╭─────", middle: "├─────", bottom: "╰─────"}
)

func renderSideCards(t *styles.Theme, count, maxRows int, side Orientation) string {
	count = capSideCards(count, maxRows)
	if count <= 0 {
		return ""
	}

	face := lg.NewStyle().Foreground(t.CardFace)
	back := lg.NewStyle().Foreground(t.CardBack).Render("░░░░░")
	edges, exposedBack := rightStackEdges, face.Render("│")+back
	if side == OrientationLeft {
		edges, exposedBack = leftStackEdges, back+face.Render("│")
	}
	return face.Render(edges.top) + "\n" +
		strings.Repeat(face.Render(edges.middle)+"\n", count-1) +
		strings.Repeat(exposedBack+"\n", exposedBackRows) +
		face.Render(edges.bottom)
}

func capSideCards(count, maxRows int) int {
	if maxRows > 0 {
		return min(count, maxRows-sideCardsFrame)
	}
	return count
}

func RenderMiniPiles(t *styles.Theme, stock int, discard string) string {
	back := components.MiniCardBack(t)
	if stock <= 0 {
		back = components.MiniCardSlot(t)
	}
	return back + t.Muted.Render(fmt.Sprintf(" stock %d   ", stock)) + discard
}

func RenderPiles(t *styles.Theme, stock int, discard string) string {
	back := components.FaceDownCard(t)
	if stock <= 0 {
		back = components.EmptyCardSlot(t)
	}
	pile := styles.JoinVertical(lg.Center, back, t.Muted.Render(fmt.Sprintf("stock %d", stock)))
	return styles.JoinHorizontal(lg.Top, pile, "   ", discard)
}

func renderOpponent(
	t *styles.Theme,
	o game.PlayerSnapshot,
	isCurrentTurn bool,
	orientation Orientation,
	remaining time.Duration,
	budget int,
) string {
	name, count := seatLabel(t, o, isCurrentTurn, wholeName)
	infoView := styles.JoinVertical(lg.Center, name, count)

	var block string
	switch orientation {
	case OrientationTop:
		block = styles.JoinVertical(lg.Center, renderTopCards(t, o.HandSize, budget), infoView)
	case OrientationLeft:
		block = styles.JoinVertical(lg.Left, infoView, renderSideCards(t, o.HandSize, budget, orientation))
	case OrientationRight:
		block = styles.JoinVertical(lg.Right, infoView, renderSideCards(t, o.HandSize, budget, orientation))
	}

	if !isCurrentTurn {
		return block
	}
	return AttachTurnClock(block, RenderTurnClock(t, remaining, false), orientation)
}

func renderOpponentMinimal(t *styles.Theme, o game.PlayerSnapshot, isCurrentTurn bool) string {
	name, count := seatLabel(t, o, isCurrentTurn, wholeName)
	return styles.JoinHorizontal(lg.Center, name, " ", count)
}

const wholeName = math.MaxInt

func seatLabel(t *styles.Theme, o game.PlayerSnapshot, isCurrentTurn bool, width int) (name, count string) {
	nameStyle := t.SectionHeading
	if isCurrentTurn {
		nameStyle = t.TurnName
	}
	shown := styles.Truncate(o.Name, width-nameStyle.GetHorizontalFrameSize())
	return nameStyle.Render(shown), t.Muted.Render("[" + CardCount(o.HandSize) + "]")
}

func CardCount(n int) string {
	if n == 1 {
		return "1 card"
	}
	return strconv.Itoa(n) + " cards"
}

func RenderHeroBand(t *styles.Theme, actionErr error, rows ...string) string {
	parts := make([]string, 0, len(rows)+1)
	for _, row := range rows {
		if row != "" {
			parts = append(parts, row)
		}
	}
	if actionErr != nil {
		parts = append(parts, t.ErrorText.Render(actionErr.Error()))
	}
	return styles.JoinVertical(lg.Center, parts...)
}

func (s *Session) RenderHero(hand Hand, rows int) string {
	t := s.Global.Palette()
	hand.Cards, hand.Cursor = s.Base.Hand, s.Selected
	return RenderHeroBand(t, s.ActionErr,
		RenderStatus(t, s.Base.CurrentPlayerName, s.Base.MyTurn, s.statusClock()),
		RenderHand(t, hand, HandWidth(s.Global.Width), rows))
}

func (s *Session) statusClock() time.Duration {
	if !s.Base.MyTurn && seatsShowTheClock(s.Base, IsCompact(s.Global.Width, s.Global.Height)) {
		return 0
	}
	return s.Base.TurnRemaining
}

func RenderStatus(t *styles.Theme, currentPlayer string, isMyTurn bool, remaining time.Duration) string {
	style, status, gap := t.Dim, "Current turn: "+currentPlayer, " "
	if isMyTurn {
		style, status, gap = style.Foreground(t.Success).Bold(true), "> YOUR TURN <", "  "
	}
	if clock := RenderTurnClock(t, remaining, isMyTurn); clock != "" {
		status += gap + clock
	}
	return style.MarginTop(1).MarginBottom(1).Render(status)
}

const preciseClockThreshold = 6 * time.Second

const tenthTickInterval = 100 * time.Millisecond

const (
	coarseClockStep  = 5 * time.Second
	coarseClockFloor = 10 * time.Second
)

func formatTurnClock(remaining time.Duration, precise bool) string {
	if remaining <= 0 {
		return ""
	}
	if !precise && remaining > coarseClockFloor {
		if stepped := remaining.Truncate(coarseClockStep); stepped < remaining {
			remaining = stepped + coarseClockStep
		}
	}
	if precise && remaining < preciseClockThreshold {
		tenths := int(math.Ceil(remaining.Seconds() * 10))
		return fmt.Sprintf("%d.%d", tenths/10, tenths%10)
	}
	secs := int((remaining + time.Second - 1) / time.Second)
	return fmt.Sprintf("%d:%02d", secs/60, secs%60)
}

func RenderTurnClock(t *styles.Theme, remaining time.Duration, precise bool) string {
	clock := formatTurnClock(remaining, precise)
	if clock == "" {
		return ""
	}
	if remaining < preciseClockThreshold {
		return t.ErrorText.Bold(true).Render(clock)
	}
	return t.Muted.Render(clock)
}

func AttachTurnClock(block, clock string, orientation Orientation) string {
	if clock == "" {
		return block
	}
	switch orientation {
	case OrientationLeft:
		return styles.JoinHorizontal(lg.Center, block, " ", clock)
	case OrientationRight:
		return styles.JoinHorizontal(lg.Center, clock, " ", block)
	case OrientationTop:
	}
	return styles.JoinVertical(lg.Center, block, clock)
}

type ClockTickMsg struct {
	Source <-chan game.Event
	Gen    uint64
}

func clockTickFrom(src <-chan game.Event, gen uint64, remaining time.Duration, onTurn bool) tea.Cmd {
	return tea.Tick(tickInterval(remaining, onTurn), func(time.Time) tea.Msg { return ClockTickMsg{Source: src, Gen: gen} })
}

func tickInterval(remaining time.Duration, onTurn bool) time.Duration {
	switch {
	case onTurn && remaining > 0 && remaining < preciseClockThreshold:
		return tenthTickInterval
	case !onTurn && remaining > coarseClockFloor:
		next := max((remaining - 1).Truncate(coarseClockStep), coarseClockFloor)
		return remaining - next
	default:
		return time.Second
	}
}

func RenderWaitingScreen(term router.Terminal) string {
	return renderGameNotice(term, waitingTitle, "Waiting for the game to start...", LeaveHint)
}

const (
	waitingTitle = "New Game"
	playingTitle = "Active Game"
)

func renderGameNotice(term router.Terminal, title, content string, hints ...styles.Hint) string {
	return views.RenderSeatedScreen(term, title, hints, func(int) string { return content })
}
