package poker

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/tui/components"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/views/gameview"

	lg "charm.land/lipgloss/v2"
)

func (m *model) renderHandOver() string {
	h := gameview.HandOver{Hints: m.handOverHints()}
	h.ApplyMatchEnd(m.Base, m.matchComplete)
	if m.Base.EndReason == game.EndReasonWin && len(m.coWinners) > 1 {
		h.Title = m.tieTitle()
	}
	h.Header, h.Rows = m.resultTable().render(m.Global.Palette(), gameview.HandOverWidth(m.Global.Terminal))
	h = m.withHeadline(h)
	return gameview.RenderHandOver(m.Global.Terminal, h, m.boardsLargestFirst()...)
}

func (m *model) tieTitle() string {
	title := gameview.MatchOverTitle("") + " - "
	return firstFitting(gameview.HandOverWidth(m.Global.Terminal),
		title+listNames(m.coWinners)+" tie for first",
		title+listShortNames(m.coWinners)+" tie for first",
		title+"tie for first")
}

func (m *model) withHeadline(h gameview.HandOver) gameview.HandOver {
	if m.Base.EndReason == game.EndReasonRulesError {
		return h
	}
	handLabel := fmt.Sprintf("HAND %d/%d COMPLETE", m.handNumber, m.handsTotal)
	mostDetailedFirst := m.headlines()
	for _, line := range mostDetailedFirst {
		if titled := line.on(h, handLabel); gameview.HandOverFits(m.Global.Terminal, titled) {
			return titled
		}
	}
	return mostDetailedFirst[len(mostDetailedFirst)-1].on(h, handLabel)
}

type headline struct {
	result, leavers string
}

func (l headline) on(h gameview.HandOver, handLabel string) gameview.HandOver {
	switch {
	case h.Title != "":
		h.Subtitle = joinLines(l.result, l.leavers)
	case l.result == "":
		h.Title, h.Subtitle = handLabel, l.leavers
	default:
		h.Eyebrow, h.Title, h.Subtitle = handLabel, l.result, l.leavers
	}
	return h
}

func (m *model) headlines() []headline {
	results := m.handResults()
	if len(m.leftThisHand) == 0 {
		return headlinesFrom(results, "")
	}
	warning := m.Global.Palette().WarningText
	left := warning.Render(listNames(m.leftThisHand) + " left the table")
	counted := warning.Render(countNames(m.leftThisHand) + " left the table")
	return slices.Concat(headlinesFrom(results, left), headlinesFrom(results, counted))
}

func headlinesFrom(results []string, leavers string) []headline {
	out := make([]headline, len(results))
	for i, r := range results {
		out[i] = headline{result: r, leavers: leavers}
	}
	return out
}

func joinLines(lines ...string) string {
	shown := slices.DeleteFunc(slices.Clone(lines), func(line string) bool { return line == "" })
	return styles.JoinVertical(lg.Center, shown...)
}

func (m *model) boardsLargestFirst() []gameview.HandOverBody {
	faces := func() string { return m.renderBoard(false) }
	minis := func() string { return m.renderBoard(true) }
	switch {
	case len(m.board) == 0:
		return nil
	case gameview.IsCompact(m.Global.Width, m.Global.Height):
		return []gameview.HandOverBody{minis}
	}
	return []gameview.HandOverBody{faces, minis}
}

var (
	forfeitChipsHint = styles.Hint{Key: components.KeyEsc, Label: "forfeit chips and leave"}
	keepPlaceHint    = styles.Hint{Key: components.KeyEsc, Label: "leave and keep your place"}
)

func (m *model) handOverHints() []styles.Hint {
	if m.matchComplete {
		return gameview.LobbyHints
	}
	next, leave := styles.Hint{Label: "waiting for the next hand"}, forfeitChipsHint
	switch {
	case m.heroBusted():
		next.Label, leave = "out of chips, watching until the match ends", keepPlaceHint
	case m.canDeal():
		next = styles.Hint{Key: components.KeyEnter, Label: "deal hand " + strconv.Itoa(m.handNumber+1)}
	case m.Base.CurrentPlayerName != "":
		next.Label = "waiting for " + m.Base.CurrentPlayerName + " to deal hand " + strconv.Itoa(m.handNumber+1)
	}
	return []styles.Hint{next, leave}
}
