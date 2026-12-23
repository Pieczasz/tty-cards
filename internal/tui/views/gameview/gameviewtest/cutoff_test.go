package gameviewtest_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/game/crazyeight"
	"github.com/Pieczasz/tty-cards/internal/game/gametest"
	"github.com/Pieczasz/tty-cards/internal/game/hearts"
	"github.com/Pieczasz/tty-cards/internal/game/poker"
	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/testutil"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func longName(seat int) string { return fmt.Sprintf("p%d_sixteen_chars", seat) }

const readableName = len("p0_six")

type refuser interface{ Refuse(err error) }

var errRefusal = errors.New("you cannot play that card on this one")

func crowdedTable(t *testing.T, slug string, seats int, arrange func(*game.State)) tea.Model {
	t.Helper()
	entry := gameEntry(t, slug)
	players := testutil.Players(seats)
	for i, p := range players {
		p.Name = longName(i)
	}
	engine := game.NewEngine(entry.Factory(), players)
	require.NoError(t, engine.Start())
	t.Cleanup(engine.Close)
	engine.WithState(arrange)

	global := router.GlobalContext{
		Player: players[0], LobbyManager: lobby.NewManager(t.Context(), nil, game.NewRegistry()),
		Theme: styles.NewTheme(true),
	}
	m := entry.View(global, game.Bind(engine, players[0].ID), slug)
	t.Cleanup(m.(router.Closer).Close)
	return m
}

func atNarrowSizes(m tea.Model, check func(frame, size string)) {
	for _, width := range []int{styles.MinWidth, 66, 68, 72, 76, 80, 90, 100, 120} {
		for _, height := range []int{styles.MinHeight, 24, 28, 40} {
			_, _ = m.Update(tea.WindowSizeMsg{Width: width, Height: height})
			check(tuitest.StripANSI(m.View().Content), fmt.Sprintf("%dx%d", width, height))
		}
	}
}

func TestCrowdedTable_EveryOpponentAndTheirCardCountIsOnTheFrame(t *testing.T) {
	t.Parallel()
	for _, slug := range []string{"uno", "crazy_eights"} {
		for seats := 5; seats <= gameEntry(t, slug).MaxPlayers; seats++ {
			for _, turn := range []int{0, 1, seats / 2, seats - 1} {
				t.Run(fmt.Sprintf("%s/%d/turn=%d", slug, seats, turn), func(t *testing.T) {
					t.Parallel()
					m := crowdedTable(t, slug, seats, func(s *game.State) { s.CurrentTurn = turn })
					m.(refuser).Refuse(errRefusal)

					atNarrowSizes(m, func(frame, size string) {
						for opponent := 1; opponent < seats; opponent++ {
							assert.Contains(t, frame, longName(opponent)[:readableName], "%s\n%s", size, frame)
						}
						assert.Equal(t, seats-1, strings.Count(frame, " cards]"), "%s\n%s", size, frame)
					})
				})
			}
		}
	}
}

func TestCrowdedTable_ThePokerBoardAndEverySeatAreOnTheFrame(t *testing.T) {
	t.Parallel()
	board := []deck.Card{
		{Rank: deck.Ten, Suit: deck.Hearts}, {Rank: deck.Ten, Suit: deck.Spades}, {Rank: deck.Ten, Suit: deck.Clubs},
		{Rank: deck.Ten, Suit: deck.Diamonds}, {Rank: deck.Nine, Suit: deck.Hearts},
	}
	for seats := 2; seats <= gameEntry(t, "poker").MaxPlayers; seats++ {
		for _, turn := range slices.Compact([]int{0, 1, seats / 2, seats - 1}) {
			t.Run(fmt.Sprintf("%d/turn=%d", seats, turn), func(t *testing.T) {
				t.Parallel()
				m := crowdedTable(t, "poker", seats, func(s *game.State) {
					s.CurrentTurn = turn
					extra := gametest.Extra[*poker.State](t, s)
					extra.Table = board
					for _, held := range extra.Seats {
						held.Bet = 5000
					}
				})

				atNarrowSizes(m, func(frame, size string) {
					if boardIsDrawnLarge := strings.Contains(frame, "╭"); !boardIsDrawnLarge {
						assert.Contains(t, frame, "[10♥][10♠][10♣][10♦][ 9♥]", "%s\n%s", size, frame)
					}
					for seat := range seats {
						assert.Contains(t, frame, longName(seat)[:readableName], "%s\n%s", size, frame)
					}
					assert.Equal(t, seats, strings.Count(frame, "bet 5000"), "%s\n%s", size, frame)
				})
			})
		}
	}
}

func namedTable(t *testing.T, slug string, nameLength int, arrange func(*game.State)) tea.Model {
	t.Helper()
	return crowdedTable(t, slug, 4, func(s *game.State) {
		for i, p := range s.Players {
			p.Name = strings.Repeat(string(rune('a'+i)), nameLength)
		}
		s.CurrentTurn = 0
		arrange(s)
	})
}

func TestTable_TheMiddleIsWholeBesideNamesOfEveryLength(t *testing.T) {
	t.Parallel()
	for slug, table := range map[string]struct {
		middle  []string
		arrange func(*testing.T, *game.State)
	}{
		"hearts": {[]string{"Hearts: not yet broken", "Pass: across", "0/3 chosen"}, func(t *testing.T, s *game.State) {
			t.Helper()
			gametest.Extra[*hearts.State](t, s).PassDirection = hearts.PassAcross
		}},
		"crazy_eights": {[]string{"Diamonds"}, func(t *testing.T, s *game.State) {
			t.Helper()
			gametest.Extra[*crazyeight.State](t, s).CurrentSuit = deck.Diamonds
		}},
	} {
		for nameLength := 3; nameLength <= 16; nameLength++ {
			t.Run(fmt.Sprintf("%s/%d", slug, nameLength), func(t *testing.T) {
				t.Parallel()
				m := namedTable(t, slug, nameLength, func(s *game.State) { table.arrange(t, s) })

				atNarrowSizes(m, func(frame, size string) {
					for _, words := range table.middle {
						assert.Contains(t, strings.ReplaceAll(frame, "\u2060", ""), words, "%s\n%s", size, frame)
					}
				})
			})
		}
	}
}
