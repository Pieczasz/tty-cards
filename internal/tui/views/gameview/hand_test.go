package gameview

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/game/crazyeight"
	"github.com/Pieczasz/tty-cards/internal/tui/components"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"

	lg "charm.land/lipgloss/v2"
	"github.com/Pieczasz/tty-cards/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func testHand(n int) []deck.Card {
	suits := []deck.Suit{deck.Spades, deck.Hearts, deck.Diamonds, deck.Clubs}
	hand := make([]deck.Card, 0, n)
	for i := range n {
		hand = append(hand, deck.Card{Rank: deck.Rank(i%13 + 1), Suit: suits[i%len(suits)]})
	}
	return hand
}

func TestRenderHand_StaysInsideItsBudget(t *testing.T) {
	t.Parallel()

	theme := styles.NewTheme(true)
	for _, size := range []int{1, 5, 13, 27, 40} {
		for _, width := range []int{20, HandWidth(styles.MinWidth), HandWidth(80), HandWidth(200)} {
			for _, rows := range []int{HandRows(styles.MinWidth, styles.MinHeight), HandRows(80, 24), HandRows(120, 50)} {
				name := fmt.Sprintf("hand=%d_width=%d_rows=%d", size, width, rows)
				t.Run(name, func(t *testing.T) {
					t.Parallel()
					hand := testHand(size)

					out := RenderHand(theme, Hand{Cards: hand, Cursor: 2}, width, rows)
					multi := RenderHand(theme, Hand{Cards: hand, Cursor: 1, Staged: map[int]struct{}{0: {}}}, width, rows)

					assert.LessOrEqual(t, lg.Width(out), width)
					assert.LessOrEqual(t, lg.Width(multi), width)

					if rows > 0 {
						assert.LessOrEqual(t, lg.Height(out), rows)
						assert.LessOrEqual(t, lg.Height(multi), rows)
					}
				})
			}
		}
	}
}

func TestRenderHand_AnEmptyHandDrawsNothing(t *testing.T) {
	t.Parallel()

	theme := styles.NewTheme(true)
	assert.Empty(t, RenderHand(theme, Hand{}, 80, 0))
	assert.Empty(t, RenderHand(theme, Hand{Staged: map[int]struct{}{}}, 80, 0))
}

func TestFansHand_AgreesWithWhatRenderHandDraws(t *testing.T) {
	t.Parallel()

	theme := styles.NewTheme(true)
	for _, size := range []int{0, 1, 7, 20, 40} {
		for _, width := range []int{12, 40, 78, 198} {
			for _, rows := range []int{0, components.FanRows, components.FanRows + 1, 3} {
				name := fmt.Sprintf("hand=%d_width=%d_rows=%d", size, width, rows)
				t.Run(name, func(t *testing.T) {
					t.Parallel()

					hand := testHand(size)
					drewTheStrip := RenderHand(theme, Hand{Cards: hand}, width, rows) ==
						components.RenderStrip(theme, components.FrenchPack, hand, nil, 0, width, rows)
					fanned := size > 0 && !drewTheStrip

					assert.Equal(t, fanned, FansHand(size, width, rows),
						"the predicate and the renderer must make the same choice")
				})
			}
		}
	}
}

func TestCompactBreakpoints_AnswerOnEitherDimension(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name                  string
		width, height         int
		compact, superCompact bool
		fans                  bool
	}{
		{name: "a roomy terminal", width: 120, height: 50, fans: true},
		{name: "short but wide", width: 200, height: 20, compact: true, superCompact: true},
		{name: "tall but narrow", width: 40, height: 60, compact: true, superCompact: true, fans: true},
		{name: "just inside the compact breakpoint", width: compactWidth, height: compactHeight, fans: true},
		{name: "one row under it", width: compactWidth, height: compactHeight - 1, compact: true, fans: true},
		{name: "26 rows", width: 100, height: 26, compact: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.compact, IsCompact(tc.width, tc.height))
			assert.Equal(t, tc.superCompact, isSuperCompact(tc.width, tc.height))
			assert.Equal(t, tc.fans, fanFits(HandRows(tc.width, tc.height)))
		})
	}
}

func TestHandWidth_LeavesAnEdgeAndNeverGoesNegative(t *testing.T) {
	t.Parallel()

	assert.Equal(t, 78, HandWidth(80))
	assert.Equal(t, 0, HandWidth(1))
	assert.Equal(t, 0, HandWidth(0))
}

func TestRenderHeroBand_DropsEmptyRowsAndAppendsTheError(t *testing.T) {
	t.Parallel()

	theme := styles.NewTheme(true)

	withGaps := RenderHeroBand(theme, nil, "status", "", "hand", "")
	assert.Equal(t, lg.JoinVertical(lg.Center, "status", "hand"), withGaps)

	withErr := RenderHeroBand(theme, errors.New("not your turn"), "status", "hand")
	assert.Contains(t, withErr, "not your turn")
	assert.Equal(t, lg.Height(withGaps)+1, lg.Height(withErr), "the error costs exactly one row")

	assert.Empty(t, RenderHeroBand(theme, nil, "", ""))
}

func TestRenderWaitingScreen_FitsTheTerminal(t *testing.T) {
	t.Parallel()

	for _, size := range tuitest.FitSizes {
		for _, tc := range []struct {
			name  string
			phase game.Phase
			want  string
		}{
			{name: "waiting", phase: game.Waiting, want: "Waiting for the game to start"},
			{name: "finished", phase: game.Finished, want: "MATCH COMPLETE - alice wins"},
		} {
			t.Run(fmt.Sprintf("%dx%d_%s", size.Width, size.Height, tc.name), func(t *testing.T) {
				t.Parallel()
				out := RenderWaitingScreen(testContext(size.Width, size.Height), tc.phase, "alice")

				assert.Contains(t, out, tc.want)
				assert.LessOrEqual(t, lg.Width(out), size.Width)
				assert.LessOrEqual(t, lg.Height(out), size.Height)
			})
		}
	}
}

func TestRenderWaitingScreen_NamesNoWinnerItDoesNotHave(t *testing.T) {
	t.Parallel()

	out := tuitest.StripANSI(RenderWaitingScreen(testContext(80, 24), game.Finished, ""))
	assert.Contains(t, out, "MATCH COMPLETE")
	assert.NotContains(t, out, "wins")

	out = tuitest.StripANSI(RenderWaitingScreen(testContext(80, 24), game.Finished, "alice"))
	assert.Contains(t, out, "alice wins")
}

func TestRenderWaitingScreen_OffersOnlyTheWayOut(t *testing.T) {
	t.Parallel()

	for phase, way := range map[game.Phase]string{game.Waiting: "esc leave", game.Finished: "enter back to lobby"} {
		out := tuitest.StripANSI(RenderWaitingScreen(testContext(120, 40), phase, "alice"))

		assert.Contains(t, out, way)
		for _, global := range []string{"new game", "join game", "profile", "leaderboard"} {
			assert.NotContains(t, out, global, "phase %v", phase)
		}
	}
}

func TestClockTick_StartsBeforeADeadlineIsKnown(t *testing.T) {
	t.Parallel()
	s := &Session{}
	assert.NotNil(t, s.clockTick())
}

func TestSeatNames_CannotCarryATerminalEscape(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name     string
		username string
	}{
		{name: "an OSC title change", username: "\x1b]0;pwned\x07"},
		{name: "a CSI colour", username: "\x1b[31mred"},
		{name: "a bare escape", username: "bob\x1b"},
		{name: "a bell", username: "bob\x07"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Error(t, db.ValidateUsername(tc.username),
				"a name that reaches a seat has to be rejected before it is stored")
		})
	}

	base := BaseState{Seats: []game.PlayerSnapshot{{ID: "17"}}}
	assert.Equal(t, map[string]string{"17": ""}, base.SeatNames())
}

func TestSession_SubmitCountsARejection(t *testing.T) {
	t.Parallel()

	engine := game.NewEngine(&crazyeight.Rules{}, testutil.NamedPlayers("alice", "bob"))
	require.NoError(t, engine.Start())
	t.Cleanup(engine.Close)

	offTurn := testutil.SeatID(1)
	if engine.CurrentPlayerID() == offTurn {
		offTurn = testutil.SeatID(2)
	}
	s := Session{Bound: game.Bind(engine, offTurn), slug: "crazy_eights"}
	require.Error(t, s.Submit(crazyeight.ActionDrawCard{}))

	var unseated Session
	assert.ErrorIs(t, unseated.Submit(crazyeight.ActionDrawCard{}), errNotSeated)
}

func TestRenderBands_KeepsTheKeyLineAtEverySize(t *testing.T) {
	t.Parallel()

	for _, size := range []struct{ w, h int }{
		{styles.MinWidth, styles.MinHeight},
		{70, 22},
		{80, 24},
		{120, 50},
	} {
		t.Run(fmt.Sprintf("%dx%d", size.w, size.h), func(t *testing.T) {
			t.Parallel()

			g := testContext(size.w, size.h)
			out := RenderBands(g, "TOP", "MYHAND", handKeyHints, func(int) string { return "MID" })

			assert.Contains(t, out, "MYHAND")
			assert.Contains(t, out, "esc", "the last key of the line is not cut off")
			assert.LessOrEqual(t, lg.Width(out), size.w)
			assert.LessOrEqual(t, lg.Height(out), size.h)
		})
	}
}

func BenchmarkRenderBands(b *testing.B) {
	g := testContext(120, 50)
	theme := g.Palette()
	hand := RenderHand(theme, Hand{Cards: testHand(13), Cursor: 4}, HandWidth(120), 0)
	top := strings.Repeat("seat  ", 4)
	mid := strings.Repeat("table\n", 10)

	b.ReportAllocs()
	for b.Loop() {
		_ = RenderBands(g, top, hand, handKeyHints, func(int) string { return mid })
	}
}

func TestRenderPiles_ShowsTheStockBesideTheDiscard(t *testing.T) {
	t.Parallel()
	th := styles.NewTheme(true)
	discard := components.RenderCard(th, deck.Card{Rank: deck.Four, Suit: deck.Diamonds}, false)

	full := RenderPiles(th, 31, discard)
	assert.Contains(t, tuitest.StripANSI(full), "stock 31")
	assert.Contains(t, tuitest.StripANSI(full), "░", "a stock with cards is drawn face down")

	spent := RenderPiles(th, 0, discard)
	assert.Contains(t, tuitest.StripANSI(spent), "stock 0")
	assert.NotContains(t, tuitest.StripANSI(spent), "░", "an empty stock is an empty slot, not a back")
	assert.Equal(t, lg.Width(full), lg.Width(spent), "the discard moved when the stock ran out")
}

func TestInterruptedTitle_NamesWhoLeft(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "MATCH ENDED EARLY", interruptedTitle(nil))
	assert.Equal(t, "MATCH ENDED EARLY - dave left the table", interruptedTitle([]string{"dave"}))
	assert.Equal(t, "MATCH ENDED EARLY - carol, dave left the table", interruptedTitle([]string{"carol", "dave"}))
}

func TestRenderHand_TheCursorIsMarkedApartFromTheStagedCards(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)
	hand := testHand(13)
	staged := components.Selection(2, 5, 7)

	digits := func(cursor int) string {
		out := tuitest.StripANSI(RenderHand(theme, Hand{Cards: hand, Cursor: cursor, Staged: staged}, 198, 0))
		lines := strings.Split(out, "\n")
		return lines[len(lines)-1]
	}

	assert.Contains(t, digits(5), ">5<", "the cursor on a staged card is lost")
	assert.Contains(t, digits(4), ">4<")
	assert.Equal(t, 1, strings.Count(digits(4), ">"))
	assert.Contains(t, digits(11), "^", "a card no digit reaches still shows the cursor")
	assert.NotContains(t, digits(11), "10", "only the cards a digit key selects are numbered")
	assert.NotContains(t, digits(11), "11")
}

func titleBanner(title string, width, height int) string {
	art := styles.RenderFigureASCII(title, styles.InnerWidth(width), styles.TitleHeightBudget(height))
	longest := ""
	for line := range strings.SplitSeq(art, "\n") {
		if line = strings.TrimSpace(line); len(line) > len(longest) {
			longest = line
		}
	}
	return longest
}

func TestGameNotices_AreTitledForWhatTheyShow(t *testing.T) {
	t.Parallel()

	finished := finishedShedTable(100, 40, game.EndReasonWin, "bob", seat("alice", 3), seat("bob", 0))
	for _, size := range tuitest.FitSizes {
		g := testContext(size.Width, size.Height)
		for _, tc := range []struct {
			name, out, want string
		}{
			{"game over", tuitest.StripANSI(RenderWaitingScreen(g, game.Finished, "alice")), MatchOverTitle("alice")},
			{"a draw", tuitest.StripANSI(RenderWaitingScreen(g, game.Finished, "")), MatchOverTitle("")},
			{"waiting", tuitest.StripANSI(RenderWaitingScreen(g, game.Waiting, "")), titleBanner(waitingTitle, size.Width, size.Height)},
		} {
			assert.Contains(t, tc.out, tc.want, "%s at %dx%d", tc.name, size.Width, size.Height)
			assert.NotContains(t, tc.out, titleBanner(playingTitle, size.Width, size.Height),
				"%s at %dx%d is titled Active Game", tc.name, size.Width, size.Height)
		}
	}
	assert.Contains(t, finished, MatchOverTitle("bob"), "the standings screen")
	assert.NotContains(t, finished, titleBanner(playingTitle, 100, 40))
}
