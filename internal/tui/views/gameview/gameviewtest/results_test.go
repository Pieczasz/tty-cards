package gameviewtest_test

import (
	"fmt"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/Pieczasz/tty-cards/internal/catalog"
	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/game/gametest"
	"github.com/Pieczasz/tty-cards/internal/game/ginrummy"
	"github.com/Pieczasz/tty-cards/internal/game/hearts"
	"github.com/Pieczasz/tty-cards/internal/game/poker"
	"github.com/Pieczasz/tty-cards/internal/testutil"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"
	"github.com/Pieczasz/tty-cards/internal/tui/views/gameview/gameviewtest"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func (tb table) rename(name func(seat int) string) {
	tb.engine.WithState(func(state *game.State) {
		for i, p := range state.Players {
			p.Name = name(i)
		}
	})
}

func atEveryFitSize(t *testing.T, m *gameviewtest.Seat, check func(frame, size string)) {
	t.Helper()
	for _, size := range tuitest.FitSizes {
		_, _ = m.Update(tea.WindowSizeMsg{Width: size.Width, Height: size.Height})
		frame, name := tuitest.StripANSI(m.View().Content), fmt.Sprintf("%dx%d", size.Width, size.Height)
		assert.LessOrEqual(t, styles.Width(frame), size.Width, name)
		assert.LessOrEqual(t, strings.Count(frame, "\n")+1, size.Height, name)
		check(frame, name)
	}
}

func TestResult_EveryGameTellsYouWhichRowIsYoursAndWhoCameFirst(t *testing.T) {
	t.Parallel()
	for _, entry := range catalog.Games {
		t.Run(entry.Slug, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				tb := startTable(t, entry)
				tb.rename(longName)
				m := tb.open(t)
				m.Watch(func() { tb.end(t) })
				m.Skip(t)
				m.Continue(t)

				atEveryFitSize(t, m, func(frame, size string) {
					assert.Contains(t, frame, "1. "+longName(0)+" (you)", "%s\n%s", size, frame)
					assert.Contains(t, frame, ". "+longName(1)+" ", "%s\n%s", size, frame)
					assert.Equal(t, 1, strings.Count(frame, "(you)"), "%s\n%s", size, frame)
				})
			})
		})
	}
}

func heartsEndsLevel(t *testing.T) (table, *gameviewtest.Seat, string) {
	t.Helper()
	tb, m, key := aliceHoldsTheLastHeartsCard(t)
	tb.engine.WithState(func(state *game.State) {
		scores := gametest.Extra[*hearts.State](t, state).CumulativeScores
		for i, total := range []int{100, 40, 60, 40} {
			scores[state.Players[i].ID] = total
		}
	})
	return tb, m, key
}

func ginEndsLevelAtTheHandLimit(t *testing.T) (table, *gameviewtest.Seat, string) {
	t.Helper()
	const pastTheLastHand = 1000
	tb, m, key := aliceDiscardsAtTheGinWall(t)
	tb.engine.WithState(func(state *game.State) {
		extra := gametest.Extra[*ginrummy.State](t, state)
		extra.HandNumber = pastTheLastHand
		for _, p := range state.Players {
			extra.CumulativeScores[p.ID] = 40
		}
	})
	return tb, m, key
}

func pokerEndsLevelOnTheLastCall(t *testing.T) (table, *gameviewtest.Seat, string) {
	t.Helper()
	tb := startTable(t, gameEntry(t, "poker"))
	tb.engine.WithState(func(state *game.State) {
		extra := gametest.Extra[*poker.State](t, state)
		extra.HandNumber = extra.HandsTotal
		for _, p := range state.Players {
			p.Cards = cardsOf(deck.Ace, deck.Spades, deck.Hearts)
		}
	})
	bob := testutil.SeatID(2)
	for tb.street(t) != poker.PhaseRiver || tb.engine.CurrentPlayerID() != bob {
		id := tb.engine.CurrentPlayerID()
		if tb.engine.SubmitAction(id, poker.ActionCheck{}) != nil {
			require.NoError(t, tb.engine.SubmitAction(id, poker.ActionCall{}))
		}
	}
	require.NoError(t, tb.engine.SubmitAction(bob, poker.ActionRaiseTo{Amount: 100}))
	return tb, tb.open(t), "c"
}

func TestResult_ASharedFirstPlaceIsInTheTitleAndThePlacesAreInOrder(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		lastMove func(*testing.T) (table, *gameviewtest.Seat, string)
		title    string
		rows     []string
	}{
		"hearts": {heartsEndsLevel, "MATCH COMPLETE - bob and dave tie for first", []string{"1. bob", "1. dave", "3. carol", "4. alice (you)"}},
		"poker":  {pokerEndsLevelOnTheLastCall, "MATCH COMPLETE - alice and bob tie for first", []string{"1. alice (you)", "1. bob"}},
		"gin":    {ginEndsLevelAtTheHandLimit, "MATCH COMPLETE - alice and bob tie for first", []string{"1. alice (you)", "1. bob"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				tb, m, key := tc.lastMove(t)
				tb.rename(func(seat int) string { return []string{"alice", "bob", "carol", "dave"}[seat] })
				m.Watch(func() { press(m, key) })
				require.True(t, tb.engine.IsFinished())
				m.Skip(t)
				m.Continue(t)

				atEveryFitSize(t, m, func(frame, size string) {
					assert.Contains(t, frame, tc.title, "%s\n%s", size, frame)
					above := -1
					for _, row := range tc.rows {
						at := strings.Index(frame, row)
						assert.Greater(t, at, above, "%s: %s is not in its place\n%s", size, row, frame)
						above = at
					}
				})
			})
		})
	}
}
