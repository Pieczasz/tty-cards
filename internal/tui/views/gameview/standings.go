package gameview

import (
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/views"

	lg "charm.land/lipgloss/v2"
)

const (
	standingsColumnGap = "  "
	standingLineChrome = len("10. " + " 12 cards")
)

type shedStanding struct {
	Result

	cardsLeft int
	left      bool
}

func (t *ShedTable) shedStandings() []shedStanding {
	cardsLeft, results := t.cardsLeft(), t.Results()
	standings := make([]shedStanding, len(t.standings))
	for i, s := range t.standings {
		standings[i] = shedStanding{Result: results[i], cardsLeft: cardsLeft[s.Player.ID], left: s.Left}
	}
	return standings
}

func nobodyShedTheirHand(seats []game.PlayerSnapshot) bool {
	return len(seats) > 0 && !slices.ContainsFunc(seats, func(seat game.PlayerSnapshot) bool { return seat.HandSize == 0 })
}

func shedEndReason(base BaseState, standings []shedStanding, width int) string {
	if base.EndReason == game.EndReasonForfeit {
		return forfeitReason(standings, width)
	}
	blocked, drawn := nobodyShedTheirHand(base.Seats), base.WinnerName == ""
	switch {
	case blocked && drawn:
		return "No cards left to draw: the fewest cards are tied."
	case blocked:
		return "No cards left to draw: the fewest cards win."
	case drawn:
		return "First place is shared."
	}
	return ""
}

func forfeitReason(standings []shedStanding, width int) string {
	var leavers []string
	for _, s := range standings {
		if s.left {
			leavers = append(leavers, s.Name)
		}
	}
	named := views.WordList(leavers, "and") + " left the table."
	if len(leavers) == 0 || styles.Width(named) > width {
		return "The other players left the table."
	}
	return named
}

func cardsLeft(s shedStanding) string {
	switch {
	case s.left:
		return "    left"
	case s.cardsLeft == 1:
		return " 1 card "
	}
	return fmt.Sprintf("%2d cards", s.cardsLeft)
}

func standingLine(t *styles.Theme, s shedStanding, nameWidth int) string {
	name := styles.PadTruncate(views.SeatName(s.Name, s.IsHero, nameWidth), nameWidth)
	return s.Style(t).Render(fmt.Sprintf("%2d. %s %s", s.Place, name, cardsLeft(s)))
}

func seatNameWidth(standings []shedStanding, columns, innerWidth int) int {
	longest := 0
	for _, s := range standings {
		longest = max(longest, styles.Width(views.SeatName(s.Name, s.IsHero, math.MaxInt)))
	}
	columnWidth := (innerWidth - (columns-1)*len(standingsColumnGap)) / columns
	return max(min(longest, columnWidth-standingLineChrome), 1)
}

func ceilDiv(n, by int) int {
	return (n + by - 1) / by
}

func renderStandings(t *styles.Theme, standings []shedStanding, innerWidth, maxRows int) string {
	columns := max(ceilDiv(len(standings), max(maxRows, 1)), 1)
	nameWidth := seatNameWidth(standings, columns, innerWidth)

	blocks := make([]string, 0, 2*columns)
	for column := range slices.Chunk(standings, max(ceilDiv(len(standings), columns), 1)) {
		lines := make([]string, len(column))
		for i, s := range column {
			lines[i] = standingLine(t, s, nameWidth)
		}
		if len(blocks) > 0 {
			blocks = append(blocks, standingsColumnGap)
		}
		blocks = append(blocks, styles.JoinVertical(lg.Left, lines...))
	}
	return styles.JoinHorizontal(lg.Top, blocks...)
}

func (t *ShedTable) renderResult() string {
	term, standings := t.Global.Terminal, t.shedStandings()
	h := HandOver{Title: MatchOverTitle(t.Base.WinnerName), Subtitle: shedEndReason(t.Base, standings, HandOverWidth(term)), Hints: LobbyHints}
	table := renderStandings(term.Palette(), standings, HandOverWidth(term), layHandOver(term, h).room())
	h.Rows = strings.Split(table, "\n")
	return RenderHandOver(term, h)
}
