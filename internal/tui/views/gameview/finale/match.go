package finale

import (
	"cmp"
	"fmt"
	"hash/fnv"
	"slices"
	"strconv"
	"strings"

	"github.com/Pieczasz/tty-cards/internal/game"
)

type Player struct {
	Name        string
	Place       int
	Result      int
	RatingDelta int
	Rated       bool
	Left        bool
}

type Match struct {
	Flavour Flavour
	Game    string
	Players []Player
	Viewer  int
	Seed    uint64
}

func Wanted(reason game.EndReason) bool {
	return reason == game.EndReasonWin || reason == game.EndReasonForfeit
}

func SeedFrom(parts ...string) uint64 {
	h := fnv.New64a()
	for _, p := range parts {
		_, _ = h.Write([]byte(p))
		_, _ = h.Write([]byte{0})
	}
	return h.Sum64()
}

type standing struct {
	Player
	viewer bool
}

type table struct {
	game   string
	ranked []standing
	viewer int
	seed   uint64
	Flavour
}

func newTable(m Match) table {
	ranked := make([]standing, len(m.Players))
	for i, p := range m.Players {
		p.Name = printable(p.Name)
		ranked[i] = standing{Player: p, viewer: i == m.Viewer}
	}
	slices.SortStableFunc(ranked, func(a, b standing) int { return cmp.Compare(a.Place, b.Place) })
	return table{
		game:    printable(m.Game),
		ranked:  ranked,
		viewer:  slices.IndexFunc(ranked, func(s standing) bool { return s.viewer }),
		seed:    m.Seed,
		Flavour: m.Flavour,
	}
}

func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if r < ' ' || r > '~' {
			return '?'
		}
		return r
	}, s)
}

func (tb table) winners() []standing {
	var out []standing
	for _, s := range tb.ranked {
		if s.Place == tb.ranked[0].Place && !s.Left {
			out = append(out, s)
		}
	}
	return out
}

func (tb table) viewerStanding() (standing, bool) {
	if tb.viewer < 0 {
		return standing{}, false
	}
	return tb.ranked[tb.viewer], true
}

func (tb table) viewerWon() bool {
	s, ok := tb.viewerStanding()
	return ok && !s.Left && s.Place == tb.ranked[0].Place
}

const maxBannerName = 16

func (tb table) bannerText() string {
	winners := tb.winners()
	switch {
	case len(winners) == 0:
		return "GAME OVER"
	case len(winners) > 1 && tb.viewerWon():
		return "YOU TIED"
	case len(winners) > 1:
		return "SHARED WIN"
	case winners[0].viewer:
		return "YOU WON"
	case len(winners[0].Name) <= maxBannerName && !strings.Contains(winners[0].Name, "?"):
		return winners[0].Name
	}
	return "WINNER"
}

func (tb table) leadLine() string {
	winners := tb.winners()
	about := tb.game + " · " + plural(len(tb.ranked), "player", "players")
	switch {
	case len(winners) == 0:
		return about
	case len(winners) > 1:
		return listNames(winners) + " share first · " + tb.game
	case winners[0].viewer:
		return "You won " + about
	}
	return winners[0].Name + " won " + about
}

func (tb table) viewerLine() string {
	s, ok := tb.viewerStanding()
	switch {
	case !ok || tb.viewerWon():
		return ""
	case s.Left:
		return "You left the table"
	}
	return fmt.Sprintf("You finished %s of %d", ordinal(s.Place), len(tb.ranked))
}

func (tb table) leaverLine() string {
	var names []standing
	for _, s := range tb.ranked {
		if s.Left && !s.viewer {
			names = append(names, s)
		}
	}
	if len(names) == 0 {
		return ""
	}
	return listNames(names) + " left the table"
}

func listNames(ss []standing) string {
	names := make([]string, len(ss))
	for i, s := range ss {
		names[i] = s.Name
		if s.viewer {
			names[i] = "you"
		}
	}
	if len(names) == 1 {
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

func ordinal(n int) string {
	suffix := "th"
	switch {
	case n%100 >= 11 && n%100 <= 13:
	case n%10 == 1:
		suffix = "st"
	case n%10 == 2:
		suffix = "nd"
	case n%10 == 3:
		suffix = "rd"
	}
	return fmt.Sprintf("%d%s", n, suffix)
}

func grouped(n int) string {
	sign := ""
	if n < 0 {
		sign, n = "-", -n
	}
	digits := strconv.Itoa(n)
	var sb strings.Builder
	for i, d := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			sb.WriteByte(',')
		}
		sb.WriteRune(d)
	}
	return sign + sb.String()
}

func (tb table) value(s standing, n int) string {
	if s.Left {
		return "left"
	}
	return grouped(n) + " " + tb.Unit.of(s.Result)
}

func signed(n int) string {
	if n > 0 {
		return "+" + grouped(n)
	}
	return grouped(n)
}
