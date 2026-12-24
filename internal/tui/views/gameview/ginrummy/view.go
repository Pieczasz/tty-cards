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

var (
	keyHintsDraw    = []styles.Hint{{Key: "s", Label: "draw stock"}, {Key: "t", Label: "take discard"}, gameview.LeaveHint}
	keyHintsDiscard = []styles.Hint{
		gameview.SelectHint, gameview.JumpHint, {Key: components.KeyEnter, Label: "discard"}, {Key: "k", Label: "knock"}, gameview.LeaveHint,
	}
	keyHintsLeave = []styles.Hint{gameview.LeaveHint}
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

	minimalSeat := gameview.IsCompact(m.Global.Width, m.Global.Height)
	top := gameview.RenderOpponentTop(m.Global.Palette(), m.Base, m.Global.Width, minimalSeat)

	rows, _ := m.handLayout()
	hero := m.RenderHero(gameview.Hand{Pack: components.FrenchPack}, rows)

	return tea.NewView(gameview.RenderBands(m.Global.Terminal, top, hero, m.keyHints(), m.renderMiddleLayer))
}

func (m *model) showsScoreboard() bool {
	return m.handPhase == logic.PhaseHandOver || m.matchComplete || m.Base.Phase == game.Finished
}

func (m *model) keyHints() []styles.Hint {
	if !m.Base.MyTurn {
		return gameview.WaitingKeyHints
	}
	switch m.handPhase {
	case logic.PhaseAwaitingDraw:
		return keyHintsDraw
	case logic.PhaseAwaitingDiscard:
		return keyHintsDiscard
	default:
		return keyHintsLeave
	}
}

func (m *model) handLayout() (rows int, miniPiles bool) {
	return gameview.HandLayout(m.Global.Width, m.Global.Height, len(m.Base.Hand), len(m.Base.Opponents))
}

func (m *model) renderPiles() string {
	t := m.Global.Palette()
	if _, mini := m.handLayout(); mini {
		return gameview.RenderMiniPiles(t, m.Base.DeckSize, components.RenderMiniCard(t, m.Base.TopDiscard))
	}
	return gameview.RenderPiles(t, m.Base.DeckSize, components.RenderCard(t, m.Base.TopDiscard))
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

func (m *model) renderScoreboard() string {
	h := gameview.HandOver{
		Title:    fmt.Sprintf("HAND %d COMPLETE", m.handNumber),
		Subtitle: m.renderOutcome(),
		Hints:    m.DealHints(m.handNumber+1, gameview.LeaveHint),
	}
	h.Header, h.Rows = m.scores()
	m.ApplyMatchEnd(&h, m.matchComplete)
	if m.Base.EndReason == game.EndReasonForfeit {
		h.Subtitle = m.Global.Palette().WarningText.Render(m.Base.LeaverNames() + " left the table")
		return gameview.RenderHandOver(m.Global.Terminal, h)
	}
	return gameview.RenderHandOver(m.Global.Terminal, h, m.handCardsLargestFirst()...)
}

func (m *model) scores() (header string, rows []string) {
	results := m.Results()
	nameWidth := gameview.NameColumn(results)
	for _, r := range results {
		r.Won = r.Won || !r.Decided() && m.wonTheHand(r.ID)
		name := styles.PadTruncate(r.Label(nameWidth), nameWidth)
		rows = append(rows, r.Style(m.Global.Palette()).Render(fmt.Sprintf("%s  %9d", name, m.cumulativeScores[r.ID])))
	}
	return fmt.Sprintf("%-*s  %9s", nameWidth, gameview.NameHeading, "total"), rows
}

func (m *model) wonTheHand(playerID string) bool {
	return m.lastHandResult != nil && m.lastHandResult.Winner == playerID
}

type cardArt func(cards []deck.Card, highlight bool) string

func (m *model) handCardsLargestFirst() []gameview.HandOverBody {
	faces := func() string { return m.renderHandCards(m.faceCards) }
	minis := func() string { return m.renderHandCards(m.miniCards) }
	if gameview.IsCompact(m.Global.Width, m.Global.Height) {
		return []gameview.HandOverBody{minis, m.renderHandCardsInline}
	}
	return []gameview.HandOverBody{faces, minis, m.renderHandCardsInline}
}

func (m *model) faceCards(cards []deck.Card, highlight bool) string {
	var picked map[int]struct{}
	if highlight {
		picked = map[int]struct{}{}
		for i := range cards {
			picked[i] = struct{}{}
		}
	}
	return components.RenderFan(m.Global.Palette(), components.FrenchPack, cards, picked, components.WidestTuck)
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
		t.SuccessText.Render(fmt.Sprintf("%s +%d", winner, result.ScoreDelta))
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
	names := m.sidesOf(result)
	return m.Global.Palette().Dim.Render(gameview.FirstFitting(gameview.HandOverWidth(m.Global.Terminal),
		knockSentence(names, result), knockSentence(names.short(), result)))
}

func knockSentence(names sides, result *logic.HandResult) string {
	knocked := fmt.Sprintf("%s knocked on %d", names.knocker, result.KnockerDeadwoodPoints)
	if result.Outcome == logic.OutcomeGin {
		knocked = names.knocker + " went gin"
	}
	return fmt.Sprintf("%s · %s held %d", knocked, names.defender, result.DefenderDeadwoodPoints)
}

type sides struct{ knocker, defender string }

func (m *model) sidesOf(result *logic.HandResult) sides {
	names := m.Base.SeatNames()
	return sides{knocker: names[result.Knocker], defender: names[result.Defender]}
}

func (s sides) short() sides {
	names := gameview.ShortNames([]string{s.knocker, s.defender})
	return sides{knocker: names[0], defender: names[1]}
}

type handLabels struct {
	knockerMelds, knockerDeadwood, defenderDeadwood, laidOff string
}

func labelsFor(names sides, result *logic.HandResult) handLabels {
	labels := handLabels{
		knockerMelds:     names.knocker + "'s melds",
		knockerDeadwood:  names.knocker + "'s deadwood",
		defenderDeadwood: names.defender + "'s deadwood after layoffs",
		laidOff:          "laid off by " + names.defender,
	}
	if result.Outcome == logic.OutcomeGin {
		labels.defenderDeadwood = names.defender + "'s deadwood"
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
	labels := labelsFor(m.sidesOf(result), result)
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
	names := m.sidesOf(result)
	whole, short := labelsFor(names, result), labelsFor(names.short(), result)
	melds := make([]string, 0, len(result.KnockerMelds))
	for _, meld := range result.KnockerMelds {
		melds = append(melds, m.miniCards(meld, false))
	}
	lines := []string{m.inlineRow(strings.Join(melds, " "), whole.knockerMelds, short.knockerMelds)}
	if len(result.KnockerDeadwood) > 0 {
		lines = append(lines, m.inlineRow(m.miniCards(result.KnockerDeadwood, false), whole.knockerDeadwood, short.knockerDeadwood))
	}
	lines = append(lines, m.inlineRow(m.miniCards(result.DefenderDeadwood, false), whole.defenderDeadwood, short.defenderDeadwood))
	if len(result.LaidOffCards) > 0 {
		lines = append(lines, m.inlineRow(m.miniCards(result.LaidOffCards, false), whole.laidOff, short.laidOff))
	}
	return styles.JoinVertical(lg.Left, lines...)
}

func (m *model) inlineRow(cards, whole, short string) string {
	if cards == "" {
		cards = "-"
	}
	muted, width := m.Global.Palette().Muted, gameview.HandOverWidth(m.Global.Terminal)
	for _, label := range []string{whole, short} {
		if row := muted.Render(label+": ") + cards; styles.Width(row) <= width {
			return row
		}
	}
	return muted.Render(whole+":") + "\n" + cards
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
