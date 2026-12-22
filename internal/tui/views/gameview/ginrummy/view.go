package ginrummy

import (
	"fmt"
	"strings"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	logic "github.com/Pieczasz/tty-cards/internal/game/ginrummy"
	"github.com/Pieczasz/tty-cards/internal/tui/components"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/views/gameview"

	tea "charm.land/bubbletea/v2"
	lg "charm.land/lipgloss/v2"
)

const (
	nameColumnWidth = 16
	nameInTextWidth = 12
)

var (
	keyHintsDraw    = []styles.Hint{{Key: "s", Label: "draw stock"}, {Key: "t", Label: "take discard"}, gameview.LeaveHint}
	keyHintsDiscard = []styles.Hint{
		gameview.PickHint, gameview.JumpHint, {Key: components.KeyEnter, Label: "discard"}, {Key: "k", Label: "knock"}, gameview.LeaveHint,
	}
	keyHintsNextHand  = []styles.Hint{{Key: components.KeyEnter, Label: "next hand"}, gameview.LeaveHint}
	keyHintsAwaitDeal = []styles.Hint{{Label: "waiting for the next hand"}, gameview.LeaveHint}
	keyHintsLeave     = []styles.Hint{gameview.LeaveHint}
)

func (m *model) View() tea.View {
	if screen, ok := m.Overlay(); ok {
		return tea.NewView(screen)
	}
	if m.showsScoreboard() {
		return tea.NewView(m.renderScoreboard())
	}
	if m.Base.Phase != game.Playing {
		return tea.NewView(gameview.RenderWaitingScreen(m.Global, m.Base.Phase, m.Base.WinnerName))
	}

	minimalSeat := gameview.IsCompact(m.Global.Width, m.Global.Height)
	top := gameview.RenderOpponentTop(m.Global.Palette(), m.Base, m.Global.Width, minimalSeat)

	return tea.NewView(gameview.RenderBands(m.Global,
		top, m.renderPlayerSection(), m.keyHints(), m.renderMiddleLayer))
}

func (m *model) showsScoreboard() bool {
	return m.phase == logic.PhaseHandOver || m.matchComplete || m.Base.Phase == game.Finished
}

func (m *model) keyHints() []styles.Hint {
	if !m.Base.MyTurn {
		return gameview.WaitingKeyHints
	}
	switch m.phase {
	case logic.PhaseAwaitingDraw:
		return keyHintsDraw
	case logic.PhaseAwaitingDiscard:
		return keyHintsDiscard
	default:
		return keyHintsLeave
	}
}

func (m *model) handLayout() (rows int, miniPiles bool) {
	return gameview.HandLayout(m.Global.Width, m.Global.Height, len(m.Base.Hand))
}

func (m *model) renderPiles() string {
	t := m.Global.Palette()
	if _, mini := m.handLayout(); mini {
		return gameview.RenderMiniPiles(t, m.Base.DeckSize, components.RenderMiniCard(t, m.Base.TopDiscard))
	}
	return gameview.RenderPiles(t, m.Base.DeckSize, components.RenderCard(t, m.Base.TopDiscard, false))
}

func (m *model) renderMiddleLayer(height int) string {
	center := styles.JoinVertical(lg.Center,
		m.renderPiles(),
		m.renderScoreLine(),
		m.renderDeadwood(),
	)
	return styles.Place(m.Global.Width, height, lg.Center, lg.Center, center)
}

func (m *model) renderScoreLine() string {
	totals := make([]string, 0, len(m.Base.Seats))
	for _, seat := range m.Base.Seats {
		totals = append(totals, fmt.Sprintf("%s %d", seat.Name, m.cumulativeScores[seat.ID]))
	}
	return m.Global.Palette().Dim.Render(fmt.Sprintf("hand %d · %s", m.handNumber, strings.Join(totals, "  ")))
}

func (m *model) renderDeadwood() string {
	hand, when := m.Base.Hand, ""
	if discard, choosing := m.discardCandidate(); choosing {
		hand, when = deck.RemoveOne(hand, discard), " after this discard"
	}
	return m.Global.Palette().Dim.Render(fmt.Sprintf("deadwood %d%s", logic.Deadwood(hand), when))
}

func (m *model) renderPlayerSection() string {
	statusView := gameview.RenderStatus(m.Global.Palette(), m.Base.CurrentPlayerName, m.Base.MyTurn, m.Base.TurnRemaining)
	rows, _ := m.handLayout()
	hand := gameview.Hand{Cards: m.Base.Hand, Cursor: m.Selected}
	handView := gameview.RenderHand(m.Global.Palette(), hand, gameview.HandWidth(m.Global.Width), rows)

	return gameview.RenderHeroBand(m.Global.Palette(), m.ActionErr, statusView, handView)
}

func (m *model) renderScoreboard() string {
	h := gameview.HandOver{
		Title:    fmt.Sprintf("HAND %d COMPLETE", m.handNumber),
		Subtitle: m.renderOutcome(),
		Header:   fmt.Sprintf("%-*s  %9s", nameColumnWidth, "player", "total"),
		Rows:     m.scoreRows(),
		Hints:    m.nextHandHint(),
	}
	h.ApplyMatchEnd(m.Base.EndReason, m.matchComplete, m.Base.Phase, m.Base.WinnerName, m.leaverNames())
	if m.Base.EndReason == game.EndReasonForfeit {
		h.Subtitle = m.Global.Palette().WarningText.Render(strings.Join(m.leaverNames(), ", ") + " left the table")
		return gameview.RenderHandOver(m.Global, h)
	}
	return m.renderWithHandCards(h)
}

func (m *model) nextHandHint() []styles.Hint {
	if m.Base.MyTurn {
		return keyHintsNextHand
	}
	return keyHintsAwaitDeal
}

func (m *model) scoreRows() []string {
	rows := make([]string, 0, len(m.Base.Seats)+len(m.leavers))
	for _, seat := range m.Base.Seats {
		rows = append(rows, m.scoreRow(seat.ID, seat.Name))
	}
	for _, l := range m.leavers {
		rows = append(rows, m.scoreRow(l.id, l.name))
	}
	return rows
}

func (m *model) scoreRow(id, name string) string {
	return m.Global.Palette().Muted.Render(fmt.Sprintf("%s  %9d",
		styles.PadTruncate(name, nameColumnWidth), m.cumulativeScores[id]))
}

func (m *model) renderWithHandCards(h gameview.HandOver) string {
	withoutCards := gameview.RenderHandOver(m.Global, h)
	for _, body := range m.handCardBodiesLargestFirst() {
		h.Body = body()
		withCards := gameview.RenderHandOver(m.Global, h)
		if cardsFit := withCards != withoutCards; cardsFit {
			return withCards
		}
	}
	return withoutCards
}

type cardArt func(cards []deck.Card, highlight bool) string

func (m *model) handCardBodiesLargestFirst() []func() string {
	boxed := func(art cardArt) func() string { return func() string { return m.renderHandCards(art) } }
	inline := func() string { return m.renderHandCardsInline() }
	if gameview.IsCompact(m.Global.Width, m.Global.Height) {
		return []func() string{boxed(m.miniCards), inline}
	}
	return []func() string{boxed(m.faceCards), boxed(m.miniCards), inline}
}

func (m *model) faceCards(cards []deck.Card, highlight bool) string {
	var picked map[int]struct{}
	if highlight {
		picked = map[int]struct{}{}
		for i := range cards {
			picked[i] = struct{}{}
		}
	}
	return components.RenderFan(m.Global.Palette(), components.FrenchPack, cards, picked, components.FanTuck(len(cards), 0))
}

func (m *model) miniCards(cards []deck.Card, _ bool) string {
	drawn := make([]string, 0, len(cards))
	for _, card := range cards {
		drawn = append(drawn, components.RenderMiniCard(m.Global.Palette(), card))
	}
	return styles.JoinHorizontal(lg.Top, drawn...)
}

func (m *model) renderOutcome() string {
	result := m.lastHandResult
	if result == nil {
		return ""
	}
	lines := []string{m.outcomeHeadline(result)}
	if result.Outcome != logic.OutcomeWall {
		lines = append(lines, m.knockLine(result))
	}
	if m.endedOnHandLimit {
		lines = append(lines, fmt.Sprintf("hand limit reached after %d hands", m.handNumber))
	}
	return styles.JoinVertical(lg.Center, lines...)
}

func (m *model) outcomeHeadline(result *logic.HandResult) string {
	t := m.Global.Palette()
	if result.Outcome == logic.OutcomeWall {
		return t.WarningText.Render("WALL - " + result.WallCause + ", no score")
	}
	winner := m.Base.SeatNames()[result.Winner]
	return m.outcomeBanner(result.Outcome) + "  " +
		t.SuccessText.Render(fmt.Sprintf("+%d -> %s", result.ScoreDelta, winner))
}

func (m *model) outcomeBanner(outcome logic.Outcome) string {
	t := m.Global.Palette()
	switch outcome {
	case logic.OutcomeGin:
		return t.SuccessText.Render("GIN!")
	case logic.OutcomeUndercut:
		return t.WarningText.Render("UNDERCUT")
	default:
		return t.Accented.Render("KNOCK")
	}
}

func (m *model) knockLine(result *logic.HandResult) string {
	names := m.Base.SeatNames()
	knocker, defender := shortName(names[result.Knocker]), shortName(names[result.Defender])
	knocked := fmt.Sprintf("%s knocked on %d", knocker, result.KnockerDeadwoodPoints)
	if result.Outcome == logic.OutcomeGin {
		knocked = knocker + " went gin"
	}
	return m.Global.Palette().Dim.Render(
		fmt.Sprintf("%s · %s left with %d", knocked, defender, result.DefenderDeadwoodPoints))
}

func shortName(name string) string {
	return strings.TrimSpace(styles.PadTruncate(name, nameInTextWidth))
}

type handLabels struct {
	knockerMelds, knockerDeadwood, defenderDeadwood, laidOff string
}

func (m *model) handLabels(result *logic.HandResult) handLabels {
	names := m.Base.SeatNames()
	knocker, defender := shortName(names[result.Knocker]), shortName(names[result.Defender])
	labels := handLabels{
		knockerMelds:     knocker + "'s melds",
		knockerDeadwood:  knocker + "'s deadwood",
		defenderDeadwood: defender + "'s deadwood after layoffs",
		laidOff:          "laid off by " + defender,
	}
	if result.Outcome == logic.OutcomeGin {
		labels.defenderDeadwood = defender + "'s deadwood"
	}
	return labels
}

func (m *model) shownResult() (*logic.HandResult, bool) {
	result := m.lastHandResult
	return result, result != nil && result.Outcome != logic.OutcomeWall
}

func (m *model) renderHandCards(art cardArt) string {
	result, ok := m.shownResult()
	if !ok {
		return ""
	}
	labels := m.handLabels(result)
	rows := []string{
		m.renderKnockerGroups(labels, result, art),
		m.renderCardRow(labels.defenderDeadwood, result.DefenderDeadwood, false, art),
	}
	if len(result.LaidOffCards) > 0 {
		rows = append(rows, m.renderCardRow(labels.laidOff, result.LaidOffCards, true, art))
	}
	return styles.JoinVertical(lg.Center, rows...)
}

func (m *model) renderKnockerGroups(labels handLabels, result *logic.HandResult, art cardArt) string {
	if len(result.KnockerDeadwood) == 0 {
		return m.renderMeldGroups(labels.knockerMelds, result.KnockerMelds, art)
	}
	deadwood := m.renderBox("deadwood", result.KnockerDeadwood, art)
	if len(result.KnockerMelds) == 0 {
		return styles.JoinVertical(lg.Left, m.Global.Palette().Muted.Render(labels.knockerDeadwood), deadwood)
	}
	groups := append(m.meldBoxes(result.KnockerMelds, art), deadwood)
	return styles.JoinVertical(lg.Left,
		m.Global.Palette().Muted.Render(labels.knockerMelds+" and deadwood"),
		styles.JoinHorizontal(lg.Top, groups...),
	)
}

func (m *model) renderHandCardsInline() string {
	result, ok := m.shownResult()
	if !ok {
		return ""
	}
	labels := m.handLabels(result)
	melds := make([]string, 0, len(result.KnockerMelds))
	for _, meld := range result.KnockerMelds {
		melds = append(melds, m.miniCards(meld, false))
	}
	lines := []string{m.inlineRow(labels.knockerMelds, strings.Join(melds, " "))}
	if len(result.KnockerDeadwood) > 0 {
		lines = append(lines, m.inlineRow(labels.knockerDeadwood, m.miniCards(result.KnockerDeadwood, false)))
	}
	lines = append(lines, m.inlineRow(labels.defenderDeadwood, m.miniCards(result.DefenderDeadwood, false)))
	if len(result.LaidOffCards) > 0 {
		lines = append(lines, m.inlineRow(labels.laidOff, m.miniCards(result.LaidOffCards, false)))
	}
	return styles.JoinVertical(lg.Left, lines...)
}

func (m *model) inlineRow(label, cards string) string {
	if cards == "" {
		cards = "-"
	}
	labelled := m.Global.Palette().Muted.Render(label+": ") + cards
	if styles.Width(labelled) <= gameview.HandOverWidth(m.Global) {
		return labelled
	}
	return m.Global.Palette().Muted.Render(label+":") + "\n" + cards
}

func (m *model) renderMeldGroups(label string, melds [][]deck.Card, art cardArt) string {
	if len(melds) == 0 {
		return m.Global.Palette().Dim.Render(label + ": -")
	}
	return styles.JoinVertical(lg.Left,
		m.Global.Palette().Muted.Render(label),
		styles.JoinHorizontal(lg.Top, m.meldBoxes(melds, art)...),
	)
}

func (m *model) meldBoxes(melds [][]deck.Card, art cardArt) []string {
	boxes := make([]string, 0, len(melds)+1)
	for _, meld := range melds {
		boxes = append(boxes, m.renderBox(meldKind(meld), meld, art))
	}
	return boxes
}

func (m *model) renderBox(title string, cards []deck.Card, art cardArt) string {
	return m.Global.Palette().MeldBox.Render(styles.JoinVertical(lg.Left,
		m.Global.Palette().Dim.Render(title),
		art(cards, false)))
}

func meldKind(meld []deck.Card) string {
	if len(meld) >= 2 && meld[0].Rank != meld[1].Rank {
		return "RUN"
	}
	return "SET"
}

func (m *model) renderCardRow(label string, cards []deck.Card, highlight bool, art cardArt) string {
	if len(cards) == 0 {
		return m.Global.Palette().Dim.Render(label + ": -")
	}
	return styles.JoinVertical(lg.Left,
		m.Global.Palette().Muted.Render(label),
		art(cards, highlight),
	)
}
