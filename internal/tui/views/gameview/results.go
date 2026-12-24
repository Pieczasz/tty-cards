package gameview

import (
	"math"
	"strconv"

	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/views"
	"github.com/Pieczasz/tty-cards/internal/tui/views/gameview/finale"

	lg "charm.land/lipgloss/v2"
)

const NameHeading = "player"

type Result struct {
	Place  int
	ID     string
	Name   string
	Won    bool
	IsHero bool
}

func (r Result) Label(width int) string {
	place := ""
	if r.Decided() {
		place = strconv.Itoa(r.Place) + ". "
	}
	return place + views.SeatName(r.Name, r.IsHero, width-len(place))
}

func (r Result) Decided() bool {
	return r.Place > 0
}

func (r Result) Style(t *styles.Theme) lg.Style {
	switch {
	case r.Won:
		return t.Accented
	case r.IsHero:
		return lg.NewStyle().Foreground(t.Text)
	}
	return t.Muted
}

func (s *Session) Results() []Result {
	if len(s.standings) == 0 || !finale.Wanted(s.Base.EndReason) {
		return s.undecided()
	}
	results := make([]Result, len(s.standings))
	for i, st := range s.standings {
		results[i] = Result{
			Place: st.Place, ID: st.Player.ID, Name: st.Player.Name,
			Won: st.Place == 1 && !st.Left, IsHero: st.Player.ID == s.HeroID(),
		}
	}
	return results
}

func (s *Session) undecided() []Result {
	results := make([]Result, len(s.Base.Seats))
	for i, seat := range s.Base.Seats {
		results[i] = Result{ID: seat.ID, Name: seat.Name, IsHero: seat.ID == s.HeroID()}
	}
	return results
}

func NameColumn(results []Result) int {
	width := styles.Width(NameHeading)
	for _, r := range results {
		width = max(width, styles.Width(r.Label(math.MaxInt)))
	}
	return width
}

func (s *Session) ApplyMatchEnd(h *HandOver, matchOver bool) {
	h.ApplyMatchEnd(s.Base, matchOver)
	var winners []string
	for _, r := range s.Results() {
		if r.Won {
			winners = append(winners, r.Name)
		}
	}
	if len(winners) > 1 {
		h.Title = TieTitle(s.Global.Terminal, winners)
	}
}

func TieTitle(term router.Terminal, winners []string) string {
	title := MatchOverTitle("") + " - "
	return FirstFitting(HandOverWidth(term),
		title+views.WordList(winners, "and")+" tie for first",
		title+views.WordList(ShortNames(winners), "and")+" tie for first",
		title+"tie for first")
}

const shortNameWidth = 12

func ShortNames(names []string) []string {
	short := make([]string, len(names))
	for i, name := range names {
		short[i] = styles.Truncate(name, shortNameWidth)
	}
	return short
}

func FirstFitting(width int, lines ...string) string {
	for _, line := range lines {
		if styles.Width(line) <= width {
			return line
		}
	}
	return lines[len(lines)-1]
}
