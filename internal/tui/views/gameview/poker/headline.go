package poker

import (
	"fmt"
	"slices"
	"strings"

	logic "github.com/Pieczasz/tty-cards/internal/game/poker"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/views/gameview"

	"github.com/charmbracelet/x/ansi"
)

const (
	shortNameWidth = 12
	potSeparator   = " · "
)

type wording struct {
	names        func([]string) string
	hand, amount bool
}

var wordings = []wording{
	{names: listNames, hand: true, amount: true},
	{names: listNames, amount: true},
	{names: listNames},
	{names: listShortNames, hand: true, amount: true},
	{names: listShortNames, amount: true},
	{names: listShortNames},
	{names: countNames, hand: true, amount: true},
	{names: countNames},
}

// Most detailed first; the last one always fits on one line.
func (m *model) handResults() []string {
	if len(m.handWinners) == 0 && len(m.potResults) == 0 {
		return []string{""}
	}
	var results []string
	for _, w := range wordings {
		clauses := m.potClauses(w)
		results = append(results, strings.Join(clauses, potSeparator))
		if len(clauses) > 1 {
			results = append(results, joinLines(clauses...))
		}
	}
	tersest := strings.Join(m.potClauses(wording{names: listShortNames}), potSeparator)
	return append(results, truncate(tersest, gameview.HandOverWidth(m.Global.Terminal)))
}

func (m *model) potClauses(w wording) []string {
	if !m.potsWonByDifferentPlayers() {
		return []string{w.clause(m.wholePot(), "the hand", "the pot")}
	}
	clauses := make([]string, len(m.potResults))
	for i, p := range m.potResults {
		name := potName(i, len(m.potResults)-1)
		clauses[i] = w.clause(p, name, name)
	}
	return clauses
}

func (w wording) clause(p logic.PotResult, won, split string) string {
	line := w.names(p.Winners) + " wins " + won
	if len(p.Winners) > 1 {
		line = w.names(p.Winners) + " split " + split
	}
	if w.amount && p.Amount > 0 {
		line += fmt.Sprintf(" (%d)", p.Amount)
	}
	if w.hand && p.Hand != "" {
		line += " with " + withArticle(p.Hand)
	}
	return line
}

func (m *model) wholePot() logic.PotResult {
	whole := logic.PotResult{Winners: m.handWinners, Hand: m.winningHand}
	for _, p := range m.potResults {
		whole.Winners = p.Winners
		whole.Amount += p.Amount
	}
	return whole
}

func (m *model) potsWonByDifferentPlayers() bool {
	return slices.ContainsFunc(m.potResults, func(p logic.PotResult) bool {
		return !slices.Equal(p.Winners, m.potResults[0].Winners)
	})
}

func (m *model) wonThisHand(name string) bool {
	return slices.Contains(m.handWinners, name) ||
		slices.ContainsFunc(m.potResults, func(p logic.PotResult) bool { return slices.Contains(p.Winners, name) })
}

func potName(i, sidePots int) string {
	switch {
	case i == 0:
		return "the main pot"
	case sidePots == 1:
		return "the side pot"
	}
	return fmt.Sprintf("side pot %d", i)
}

func withArticle(hand string) string {
	switch hand {
	case "pair", "straight", "flush", "full house", "straight flush":
		return "a " + hand
	}
	return hand
}

func listNames(names []string) string {
	last := len(names) - 1
	if last <= 0 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:last], ", ") + " and " + names[last]
}

func listShortNames(names []string) string {
	short := make([]string, len(names))
	for i, n := range names {
		short[i] = truncate(n, shortNameWidth)
	}
	return listNames(short)
}

func countNames(names []string) string {
	if len(names) < 2 {
		return listShortNames(names)
	}
	return fmt.Sprintf("%d players", len(names))
}

func truncate(s string, width int) string {
	return ansi.Truncate(s, width, "…")
}

func firstFitting(width int, lines ...string) string {
	for _, line := range lines {
		if styles.Width(line) <= width {
			return line
		}
	}
	return lines[len(lines)-1]
}
