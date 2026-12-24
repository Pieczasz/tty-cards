package gameviewtest_test

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/Pieczasz/tty-cards/internal/catalog"
	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/testutil"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"
	"github.com/Pieczasz/tty-cards/internal/tui/views"
	"github.com/Pieczasz/tty-cards/internal/tui/views/gameview/gameviewtest"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var names = []string{"alice", "bob", "carol_the_great_", "dave", "erin", "frank_1999"}

type table struct {
	engine *game.Engine
	entry  catalog.Entry
	global router.GlobalContext
}

func startTable(t *testing.T, entry catalog.Entry) table {
	t.Helper()
	return seat(t, entry, entry.MinPlayers)
}

func seat(t *testing.T, entry catalog.Entry, seats int) table {
	t.Helper()
	engine := game.NewEngine(entry.Factory(), testutil.NamedPlayers(names[:seats]...))
	require.NoError(t, engine.Start())
	t.Cleanup(engine.Close)
	global := router.GlobalContext{
		Player:       lobby.NewPlayer(&db.User{ID: testutil.UID(1), Username: names[0]}),
		LobbyManager: lobby.NewManager(t.Context(), nil, catalog.NewRegistry(catalog.Games)),
		Games:        catalog.Modules(catalog.Games),
		Width:        120, Height: 40,
	}
	return table{engine: engine, entry: entry, global: global}
}

func (tb table) open(t *testing.T) *gameviewtest.Seat {
	t.Helper()
	m := tb.entry.View(tb.global, game.Bind(tb.engine, views.SessionPlayerID(tb.global)), tb.entry.Slug)
	t.Cleanup(m.(router.Closer).Close)
	return gameviewtest.Sit(t, m)
}

func TestFinale_PlaysOnceWhenTheMatchEndsThenHandsOverToTheResult(t *testing.T) {
	t.Parallel()
	for _, entry := range catalog.Games {
		t.Run(entry.Slug, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				tb := startTable(t, entry)
				m := tb.open(t)

				m.Watch(func() { tb.end(t) })
				require.True(t, m.FinaleShowing(), "the end of the match opens the finale")
				m.Skip(t)
				settled := m.Screen()
				assert.Contains(t, settled, "You won "+entry.Name, "the finale names the game as the catalog does")
				assert.Contains(t, settled, "enter continue")

				m.Continue(t)
				assert.Contains(t, m.Screen(), "back to lobby", "the result follows the finale")

				_, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
				assert.False(t, m.FinaleShowing(), "a resize does not replay the finale")
				assert.Contains(t, m.Screen(), "back to lobby")

				again := tb.open(t)
				assert.False(t, again.FinaleShowing(), "a reconnect does not replay the finale")
				assert.Contains(t, again.Screen(), "back to lobby")
			})
		})
	}
}

func TestFinale_TheLastPlayerStandingAfterThreeForfeitsGetsIt(t *testing.T) {
	t.Parallel()
	for _, slug := range []string{"crazy_eights", "poker", "uno"} {
		t.Run(slug, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				tb := seat(t, gameEntry(t, slug), 4)
				m := tb.open(t)

				for _, leaver := range []int{2, 3} {
					m.Watch(func() { tb.engine.RemovePlayer(testutil.SeatID(leaver)) })
					require.False(t, m.FinaleShowing(), "two players are still at the table")
				}
				m.Watch(func() { tb.engine.RemovePlayer(testutil.SeatID(4)) })
				require.True(t, m.FinaleShowing(), "the last player standing gets the finale")

				frames := 0
				for m.NextFrame() {
					frames++
				}
				assert.Greater(t, frames, 60, "a win by forfeit gets the whole animation, over three seconds of it")
				settled := m.Screen()
				assert.Contains(t, settled, "alice (you)")
				for _, name := range names[1:4] {
					assert.Contains(t, settled, name, "a leaver keeps their place")
				}
				m.Continue(t)
				result := m.Screen()
				assert.Contains(t, result, "back to lobby")
				for _, name := range names[1:4] {
					assert.Contains(t, result, name)
				}
			})
		})
	}
}

func TestFinale_AFinishedAnimationWaitsForEnter(t *testing.T) {
	t.Parallel()
	for _, entry := range catalog.Games {
		t.Run(entry.Slug, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				tb := startTable(t, entry)
				m := tb.open(t)
				m.Watch(func() { tb.end(t) })
				for m.NextFrame() {
					require.True(t, m.FinaleShowing(), "nothing but enter ends the finale")
				}

				assert.True(t, m.FinaleShowing())
				assert.Contains(t, m.Screen(), "enter continue")
				assert.NotContains(t, m.Screen(), "any key skip")
				_, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
				assert.Contains(t, m.Screen(), "enter continue", "a resize does not leave the last frame")
			})
		})
	}
}

func TestFinale_ATableCutShortIsNotCelebrated(t *testing.T) {
	t.Parallel()
	tb := startTable(t, gameEntry(t, "hearts"))
	m := tb.open(t)

	m.Watch(func() { tb.engine.RemovePlayer(testutil.SeatID(2)) })

	assert.False(t, m.FinaleShowing())
	assert.Contains(t, m.Screen(), "MATCH ENDED EARLY - bob left the table")
}

func TestFinale_EnterOnTheResultStillLeavesForTheLobby(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		tb := startTable(t, catalog.Games[0])
		m := tb.open(t)
		m.Watch(func() { everyoneElseLeaves(t, tb) })
		m.Continue(t)

		time.Sleep(theGuardIsOver)
		_, cmd := m.Update(tuitest.Key("enter"))
		require.NotNil(t, cmd)
		change, ok := cmd().(router.ChangeViewMsg)
		require.True(t, ok)
		assert.Equal(t, router.RouteLobby, change.ViewName)
	})
}

func TestFinale_KeysDuringTheFinaleNeverReachTheTable(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		tb := startTable(t, catalog.Games[0])
		m := tb.open(t)
		m.Watch(func() { everyoneElseLeaves(t, tb) })

		m.Skip(t)
		_, cmd := m.Update(tuitest.Key("left"))
		assert.Nil(t, cmd, "the table's keys do nothing while the finale is up")
		assert.True(t, m.FinaleShowing())
	})
}

func TestFinale_GinForfeitStillEndsOnTheScoreboard(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		entry := gameEntry(t, "gin_rummy")
		tb := startTable(t, entry)
		m := tb.open(t)
		m.Watch(func() { everyoneElseLeaves(t, tb) })
		m.Continue(t)

		out := m.Screen()
		assert.Contains(t, out, "MATCH COMPLETE - alice wins")
		assert.Regexp(t, `bob\s+0`, out, "the leaver keeps their row on the scoreboard")
	})
}

func gameEntry(t *testing.T, slug string) catalog.Entry {
	t.Helper()
	for _, e := range catalog.Games {
		if e.Slug == slug {
			return e
		}
	}
	t.Fatalf("no game %q", slug)
	return catalog.Entry{}
}
