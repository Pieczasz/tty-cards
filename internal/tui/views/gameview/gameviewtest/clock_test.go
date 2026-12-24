package gameviewtest_test

import (
	"fmt"
	"regexp"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Pieczasz/tty-cards/internal/catalog"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var turnClock = regexp.MustCompile(`\b\d:\d\d\b`)

func TestClock_TheOpponentOnTurnHasExactlyOneAtEverySize(t *testing.T) {
	t.Parallel()
	for _, entry := range catalog.Games {
		for seats := entry.MinPlayers; seats <= entry.MaxPlayers; seats++ {
			for turn := 1; turn < seats; turn++ {
				t.Run(fmt.Sprintf("%s/%d/turn=%d", entry.Slug, seats, turn), func(t *testing.T) {
					t.Parallel()
					m := crowdedTable(t, entry.Slug, seats, func(s *game.State) { s.CurrentTurn = turn })

					atNarrowSizes(m, func(frame, size string) {
						assert.Len(t, turnClock.FindAllString(frame, -1), 1, "%s\n%s", size, frame)
					})
				})
			}
		}
	}
}

func TestClock_TicksOnTheStatusLineAsOnASeatAndNoTickRedrawsForNothing(t *testing.T) {
	t.Parallel()
	for _, entry := range catalog.Games {
		t.Run(entry.Slug, func(t *testing.T) {
			t.Parallel()
			onTheSeat, _ := readWhileAnOpponentThinks(t, entry, 120, 40)
			onTheStatusLine, ticks := readWhileAnOpponentThinks(t, entry, 64, 20)

			assert.Greater(t, len(onTheStatusLine), 3, "the clock stands still")
			assert.Equal(t, onTheSeat, onTheStatusLine)
			theFirstTickComesAfterASecond := 1
			assert.LessOrEqual(t, ticks, len(onTheStatusLine)+theFirstTickComesAfterASecond)
		})
	}
}

func readWhileAnOpponentThinks(t *testing.T, entry catalog.Entry, width, height int) (readings []string, ticks int) {
	t.Helper()
	const almostATurn = game.DefaultTurnTimeout - 3*time.Second
	synctest.Test(t, func(t *testing.T) {
		m := crowdedTable(t, entry.Slug, entry.MinPlayers, func(s *game.State) { s.CurrentTurn = 1 })
		_, _ = m.Update(tea.WindowSizeMsg{Width: width, Height: height})
		armed, ok := m.Init()().(tea.BatchMsg)
		require.True(t, ok)

		start, tick := time.Now(), armed[len(armed)-1]
		for time.Since(start) < almostATurn {
			readings = append(readings, turnClock.FindString(tuitest.StripANSI(m.View().Content)))
			_, tick = m.Update(tick())
			ticks++
		}
	})
	return slices.Compact(readings), ticks
}
