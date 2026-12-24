package hearts

import (
	"fmt"

	"github.com/Pieczasz/tty-cards/internal/game"
	logic "github.com/Pieczasz/tty-cards/internal/game/hearts"
	"github.com/Pieczasz/tty-cards/internal/tui/components"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/views/gameview"

	tea "charm.land/bubbletea/v2"
	lg "charm.land/lipgloss/v2"
)

var (
	keyHintsPlay = []styles.Hint{gameview.SelectHint, gameview.JumpHint, {Key: components.KeyEnter, Label: "play"}, gameview.LeaveHint}
	keyHintsPass = []styles.Hint{
		gameview.SelectHint, {Key: components.KeySpace, Label: "pick"}, {Key: components.KeyEnter, Label: "pass 3"}, gameview.LeaveHint,
	}
)

const (
	nameColumnWidth  = 16
	miniCardWidth    = 5
	trickTakerMark   = " took it"
	trickColumnWidth = miniCardWidth + len(trickTakerMark)
)

func (m *model) View() tea.View {
	if screen, ok := m.Overlay(); ok {
		return tea.NewView(screen)
	}
	if m.showsScoreboard() {
		return tea.NewView(m.renderScoreboard())
	}
	if m.Base.Phase != game.Playing {
		return tea.NewView(gameview.RenderWaitingScreen(m.Global.Terminal))
	}

	minimalSeats := gameview.IsCompact(m.Global.Width, m.Global.Height)
	top := gameview.RenderOpponentTop(m.Global.Palette(), m.Base, m.Global.Width, minimalSeats)

	return tea.NewView(gameview.RenderBands(m.Global.Terminal, top, m.renderPlayerSection(), m.keyHints(),
		func(height int) string { return m.renderMiddleLayer(height, minimalSeats) }))
}

func (m *model) showsScoreboard() bool {
	return m.handPhase == logic.PhaseHandOver || m.matchComplete || m.Base.Phase == game.Finished
}

func (m *model) keyHints() []styles.Hint {
	if !m.Base.MyTurn {
		return gameview.WaitingKeyHints
	}
	if m.handPhase == logic.PhasePassing {
		return keyHintsPass
	}
	return keyHintsPlay
}

func (m *model) renderMiddleLayer(height int, minimalSeats bool) string {
	centerStack := styles.JoinVertical(lg.Center,
		m.renderTrickArea(height),
		m.renderHeartsBrokenIndicator(),
		m.renderPassDirection(),
	)
	side := gameview.SideRoom(m.Global.Width, styles.Width(centerStack))
	leftOpponent, rightOpponent := gameview.FitOpponentSides(m.Global.Palette(), m.Base, side, height, minimalSeats)

	return gameview.RenderTableRow(m.Global.Width, height,
		leftOpponent, styles.MarginTop(1, centerStack), rightOpponent)
}

const heartsSeats = 4

const (
	seatLeft = iota
	seatTop
	seatRight
)

func (m *model) opponentAt(edge int) (game.PlayerSnapshot, bool) {
	opponents := m.Base.Opponents
	fullTableWithHero := len(m.Base.Seats) == heartsSeats && len(opponents) == heartsSeats-1
	if !fullTableWithHero || edge < 0 || edge >= len(opponents) {
		return game.PlayerSnapshot{}, false
	}
	return opponents[edge], true
}

func (m *model) opponentID(edge int) string {
	opponent, _ := m.opponentAt(edge)
	return opponent.ID
}

const (
	trickIndicatorRows = 2
	trickArtRows       = 3*(components.FaceHeight+3) + trickIndicatorRows
)

func (m *model) renderTrickArea(height int) string {
	mini := height > 0 && height < trickArtRows

	hero := m.renderTrickSlot(m.HeroID(), mini)
	left := m.renderTrickSlot(m.opponentID(seatLeft), mini)
	top := m.renderTrickSlot(m.opponentID(seatTop), mini)
	right := m.renderTrickSlot(m.opponentID(seatRight), mini)
	return styles.JoinVertical(lg.Center,
		top,
		styles.JoinHorizontal(lg.Center, left, "  ", right),
		hero,
	)
}

func (m *model) renderTrickSlot(playerID string, mini bool) string {
	card, played := m.trickCards[playerID]
	switch {
	case played && mini:
		return components.RenderMiniCard(m.Global.Palette(), card)
	case played:
		return components.RenderCard(m.Global.Palette(), card)
	case mini:
		return components.MiniCardSlot(m.Global.Palette())
	default:
		return components.EmptyCardSlot(m.Global.Palette())
	}
}

func (m *model) renderHeartsBrokenIndicator() string {
	if m.heartsBroken {
		return m.Global.Palette().WarningText.Render(components.HoldSuits("♥ Hearts: broken"))
	}
	return m.Global.Palette().Muted.Render(components.HoldSuits("♥ Hearts: not yet broken"))
}

func (m *model) renderPassDirection() string {
	if m.handPhase != logic.PhasePassing {
		return ""
	}
	t := m.Global.Palette()
	direction := t.Dim.Render("Pass: " + m.passDirection.String())
	switch {
	case !m.Base.MyTurn:
		return direction
	case len(m.passSelected) < logic.CardsToPass:
		return direction + t.Dim.Render(fmt.Sprintf(" · %d/%d picked", len(m.passSelected), logic.CardsToPass))
	}
	return direction + t.Accented.Render(" · enter: pass these 3")
}

func (m *model) renderPlayerSection() string {
	hand := gameview.Hand{Pack: components.FrenchPack}
	if m.handPhase == logic.PhasePassing {
		hand.Staged, hand.StageLimit = m.passSelectedIndexes(), logic.CardsToPass
	}
	return m.RenderHero(hand, gameview.HandRows(m.Global.Width, m.Global.Height))
}

func (m *model) renderScoreboard() string {
	h := gameview.HandOver{
		Title:    fmt.Sprintf("HAND %d COMPLETE", m.handNumber),
		Subtitle: m.moonShotLine(),
		Header:   scoreboardHeader(),
		Rows:     m.scoreboardRows(),
		Hints:    m.DealHints(m.handNumber+1, gameview.LeaveHint),
	}
	h.ApplyMatchEnd(m.Base, m.matchComplete)
	return gameview.RenderHandOver(m.Global.Terminal, h)
}

func (m *model) moonShotLine() string {
	if m.moonShooter == "" {
		return ""
	}
	shooter := m.Base.SeatNames()[m.moonShooter]
	return fmt.Sprintf("%s shot the moon: +%d to everyone else", shooter, logic.PointsPerHand)
}

func scoreboardHeader() string {
	return fmt.Sprintf("%-*s  %-*s  %4s  %5s", nameColumnWidth, "player", trickColumnWidth, "last trick", "hand", "total")
}

func (m *model) scoreboardRows() []string {
	rows := make([]string, 0, len(m.Base.Seats))
	for _, seat := range m.Base.Seats {
		rows = append(rows, m.scoreboardRow(seat))
	}
	return rows
}

func (m *model) scoreboardRow(seat game.PlayerSnapshot) string {
	muted := m.Global.Palette().Muted
	name := muted.Render(styles.PadTruncate(seat.Name, nameColumnWidth))
	points := muted.Render(fmt.Sprintf("%4d  %5d", m.chargedPoints[seat.ID], m.cumulativeScores[seat.ID]))
	return name + "  " + m.lastTrickCell(seat.ID) + "  " + points
}

func (m *model) lastTrickCell(playerID string) string {
	card, played := m.trickCards[playerID]
	if !played {
		return styles.PadTruncate("", trickColumnWidth)
	}
	cell := components.RenderMiniCard(m.Global.Palette(), card)
	if playerID == m.trickTaker {
		cell += m.Global.Palette().Muted.Render(trickTakerMark)
	}
	return cell + styles.PadTruncate("", trickColumnWidth-styles.Width(cell))
}
