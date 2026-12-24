package finale

import (
	"cmp"
	"fmt"
	"hash/fnv"
	"slices"
	"strconv"
	"strings"

	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
)

type Player struct {
	Name   string
	Place  int
	Result int
	Left   bool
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

const youTag = " (you)"

func (s standing) label(width int) string {
	if !s.viewer {
		return styles.Truncate(s.Name, width)
	}
	return styles.Truncate(s.Name, width-len(youTag)) + youTag
}

type outcome struct {
	Flavour
	game   string
	ranked []standing
	seed   uint64
}

func newOutcome(m Match) outcome {
	ranked := make([]standing, len(m.Players))
	for i, p := range m.Players {
		p.Name = printable(p.Name)
		ranked[i] = standing{Player: p, viewer: i == m.Viewer}
	}
	slices.SortStableFunc(ranked, func(a, b standing) int { return cmp.Compare(a.Place, b.Place) })
	return outcome{Flavour: m.Flavour, game: printable(m.Game), ranked: ranked, seed: m.Seed}
}

func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if r < ' ' || r > '~' {
			return '?'
		}
		return r
	}, s)
}

func (o outcome) won(s standing) bool {
	return !s.Left && s.Place == o.ranked[0].Place
}

func (o outcome) filter(wanted func(standing) bool) []standing {
	return slices.DeleteFunc(slices.Clone(o.ranked), func(s standing) bool { return !wanted(s) })
}

func (o outcome) winners() []standing {
	return o.filter(o.won)
}

func isViewer(s standing) bool {
	return s.viewer
}

const maxBannerName = 16

func (o outcome) bannerText() string {
	winners := o.winners()
	switch {
	case len(winners) == 0:
		return "GAME OVER"
	case len(winners) > 1 && slices.ContainsFunc(winners, isViewer):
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

func (o outcome) leadLine() string {
	winners := o.winners()
	about := fmt.Sprintf("%s · %d players", o.game, len(o.ranked))
	switch {
	case len(winners) == 0:
		return about
	case len(winners) > 1:
		return listNames(winners) + " share first · " + o.game
	case winners[0].viewer:
		return "You won " + about
	}
	return winners[0].Name + " won " + about
}

func (o outcome) viewerLine() string {
	i := slices.IndexFunc(o.ranked, isViewer)
	switch {
	case i < 0 || o.won(o.ranked[i]):
		return ""
	case o.ranked[i].Left:
		return "You left the table"
	}
	return fmt.Sprintf("You finished %s of %d", styles.Ordinal(o.ranked[i].Place), len(o.ranked))
}

func (o outcome) leaverLine() string {
	leavers := o.filter(func(s standing) bool { return s.Left && !s.viewer })
	if len(leavers) == 0 {
		return ""
	}
	return listNames(leavers) + " left the table"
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
	last := len(names) - 1
	return strings.Join(names[:last], ", ") + " and " + names[last]
}

func (o outcome) result(s standing) string {
	return o.resultCountedTo(s, s.Result)
}

func (o outcome) resultCountedTo(s standing, n int) string {
	if s.Left {
		return "left"
	}
	return grouped(n) + " " + o.Unit.of(s.Result)
}

func grouped(n int) string {
	if n < 1000 {
		return strconv.Itoa(n)
	}
	return fmt.Sprintf("%s,%03d", grouped(n/1000), n%1000)
}
