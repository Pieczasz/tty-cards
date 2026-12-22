package gameview

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"

	lg "charm.land/lipgloss/v2"
)

const (
	standingsColumnGap = "  "
	maxSeatNameWidth   = 16
	standingLineChrome = len("10. " + " 12 cards")
)

type shedStanding struct {
	place     int
	id        string
	name      string
	cardsLeft int
	left      bool
}

func shedStandings(ranked []game.Standing, seats []game.PlayerSnapshot) []shedStanding {
	cardsByID := make(map[string]int, len(seats))
	for _, seat := range seats {
		cardsByID[seat.ID] = seat.HandSize
	}
	standings := make([]shedStanding, len(ranked))
	for i, s := range ranked {
		standings[i] = shedStanding{
			place: s.Place, id: s.Player.ID, name: s.Player.Name, cardsLeft: cardsByID[s.Player.ID], left: s.Left,
		}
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
			leavers = append(leavers, s.name)
		}
	}
	named := strings.Join(leavers, ", ") + " left the table."
	if len(leavers) == 0 || styles.Width(named) > width {
		return "The other players left the table."
	}
	return named
}

func shedHeadline(base BaseState) string {
	return MatchOverTitle(base.WinnerName)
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

func standingLine(t *styles.Theme, s shedStanding, nameWidth int, isHero bool) string {
	line := fmt.Sprintf("%2d. %s %s", s.place, styles.PadTruncate(s.name, nameWidth), cardsLeft(s))
	if isHero {
		return t.PlayerItemSelected.Render(line)
	}
	return line
}

func seatNameWidth(standings []shedStanding, columns, innerWidth int) int {
	longest := 0
	for _, s := range standings {
		longest = max(longest, len([]rune(s.name)))
	}
	columnWidth := (innerWidth - (columns-1)*len(standingsColumnGap)) / columns
	return max(min(longest, maxSeatNameWidth, columnWidth-standingLineChrome), 1)
}

func ceilDiv(n, by int) int {
	return (n + by - 1) / by
}

func renderStandings(t *styles.Theme, standings []shedStanding, heroID string, innerWidth, maxRows int) string {
	columns := max(ceilDiv(len(standings), max(maxRows, 1)), 1)
	nameWidth := seatNameWidth(standings, columns, innerWidth)

	blocks := make([]string, 0, 2*columns)
	for column := range slices.Chunk(standings, max(ceilDiv(len(standings), columns), 1)) {
		lines := make([]string, len(column))
		for i, s := range column {
			lines[i] = standingLine(t, s, nameWidth, s.id == heroID)
		}
		if len(blocks) > 0 {
			blocks = append(blocks, standingsColumnGap)
		}
		blocks = append(blocks, styles.JoinVertical(lg.Left, lines...))
	}
	return styles.JoinHorizontal(lg.Top, blocks...)
}

func renderShedResult(g router.GlobalContext, base BaseState, ranked []game.Standing, heroID string) string {
	t := g.Palette()
	standings := shedStandings(ranked, base.Seats)
	h := HandOver{Title: shedHeadline(base), Subtitle: shedEndReason(base, standings, HandOverWidth(g)), Hints: LobbyHints}
	table := renderStandings(t, standings, heroID, HandOverWidth(g), layHandOver(g, h).room())
	h.Rows = strings.Split(table, "\n")
	return RenderHandOver(g, h)
}
