package lobbyview

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/Pieczasz/tty-cards/internal/catalog"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"

	"uuid"

	tea "charm.land/bubbletea/v2"
	lg "charm.land/lipgloss/v2"
	"github.com/Pieczasz/tty-cards/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func openPublicTable(t *testing.T, m *lobby.Manager, id string, dbID uuid.UUID, gameName string, opts ...lobby.Option) *lobby.Lobby {
	t.Helper()
	leader := &game.Player{ID: id, UserID: dbID, Name: id}
	opts = append([]lobby.Option{lobby.WithPrivate(false), lobby.WithCardGame(gameName)}, opts...)
	l, err := m.CreateLobby(leader, opts...)
	require.NoError(t, err)
	return l
}

func newJoinModel(t *testing.T, m *lobby.Manager) *joinModel {
	t.Helper()
	global := router.GlobalContext{
		Player:       lobby.NewPlayer(testUser(99, "browser")),
		LobbyManager: m,
		Games:        testGames(),
		Width:        120,
		Height:       40,
	}
	model, ok := NewJoin(global).(*joinModel)
	require.True(t, ok)
	return model
}

func pressJoin(t *testing.T, m *joinModel, key string) {
	t.Helper()
	updated, _ := m.Update(tuitest.Key(key))
	_, ok := updated.(*joinModel)
	require.True(t, ok)
}

func TestJoin_RefreshPicksUpNewTables(t *testing.T) {
	t.Parallel()
	m := newManager(t)
	view := newJoinModel(t, m)
	require.Empty(t, view.entries, "nothing is open yet")

	openPublicTable(t, m, "host", testutil.UID(1), testGameSlug)

	updated, cmd := view.Update(refreshMsg{owner: view})

	require.NotNil(t, cmd, "the refresh must reschedule itself or the list freezes")
	browser, ok := updated.(*joinModel)
	require.True(t, ok)
	assert.Len(t, browser.entries, 1, "a table opened since the last refresh shows up")
}

func TestJoin_RefreshDropsTablesThatStarted(t *testing.T) {
	t.Parallel()
	m := newManager(t)
	l := openPublicTable(t, m, "host", testutil.UID(1), testGameSlug, lobby.WithMaxPlayers(2))
	guest := &game.Player{ID: "guest", UserID: testutil.UID(2), Name: "guest"}
	_, err := m.JoinLobbyByCode(t.Context(), l.Code(), guest)
	require.NoError(t, err)

	view := newJoinModel(t, m)
	view.filter = lobby.BrowseFilter{}
	view.refresh()
	require.Len(t, view.entries, 1)

	require.NoError(t, m.ToggleReady(l.Snapshot().Leader.Player))
	require.NoError(t, m.ToggleReady(guest))
	// Without this the lobby's result watcher outlives the package and goleak fails the whole run.
	t.Cleanup(func() {
		if engine := l.ActiveGame(); engine != nil {
			engine.Close()
		}
	})

	view.refresh()

	assert.Empty(t, view.entries, "a table in play is not one you can join")
}

func TestJoin_CursorSurvivesAShrinkingList(t *testing.T) {
	t.Parallel()
	m := newManager(t)
	tables := make([]*lobby.Lobby, 0, 3)
	for i, name := range []string{"a", "b", "c"} {
		tables = append(tables, openPublicTable(t, m, name, testutil.UID(byte(i+1)), testGameSlug))
	}

	view := newJoinModel(t, m)
	require.Len(t, view.entries, 3)
	pressJoin(t, view, "j")
	pressJoin(t, view, "j")
	require.Equal(t, 2, view.cursor)

	for _, l := range tables {
		everyoneLeaves(m, l)
	}

	view.refresh()

	assert.Zero(t, view.cursor, "the cursor cannot point past the end of an empty list")
	require.NotPanics(t, func() { view.joinSelected() }, "and joining nothing is a no-op")
}

func TestJoin_BrowsingKeys(t *testing.T) {
	t.Parallel()

	t.Run("the cursor stops at both ends", func(t *testing.T) {
		t.Parallel()
		m := newManager(t)
		for i, name := range []string{"a", "b"} {
			openPublicTable(t, m, name, testutil.UID(byte(i+1)), testGameSlug)
		}
		view := newJoinModel(t, m)
		require.Len(t, view.entries, 2)

		for _, step := range []struct {
			key  string
			want int
		}{{"down", 1}, {"down", 1}, {"up", 0}, {"k", 0}} {
			pressJoin(t, view, step.key)
			assert.Equal(t, step.want, view.cursor, "after %q", step.key)
		}
	})

	for _, key := range []string{"esc", "q"} {
		t.Run(key+" goes home", func(t *testing.T) {
			t.Parallel()
			view := newJoinModel(t, newManager(t))
			_, cmd := view.Update(tuitest.Key(key))
			assert.Equal(t, router.RouteHome, routeOf(t, cmd))
		})
	}
}

func TestJoin_FiltersCycle(t *testing.T) {
	t.Parallel()

	newBrowser := func(t *testing.T) *joinModel {
		t.Helper()
		m := newManager(t)
		openPublicTable(t, m, "poker", testutil.UID(1), "poker")
		openPublicTable(t, m, "eights", testutil.UID(2), testGameSlug, lobby.WithRanked(true))
		view := newJoinModel(t, m)
		require.Len(t, view.entries, 2)
		return view
	}

	t.Run("game steps through every game on offer and back to any", func(t *testing.T) {
		t.Parallel()
		view := newBrowser(t)
		games := view.games
		require.Len(t, games, 2)
		require.Equal(t, []string{testGameName, "Poker"}, []string{games[0].Name, games[1].Name},
			"sorted, so the cycle is predictable")

		pressJoin(t, view, "g")
		assert.Equal(t, games[0].Slug, view.filter.Slug)
		assert.Len(t, view.entries, 1, "narrowed to one game")

		pressJoin(t, view, "g")
		assert.Equal(t, games[1].Slug, view.filter.Slug)

		pressJoin(t, view, "g")
		assert.Empty(t, view.filter.Slug, "past the last game it comes back to any")
		assert.Len(t, view.entries, 2)
	})

	t.Run("mode cycles any, ranked, casual", func(t *testing.T) {
		t.Parallel()
		view := newBrowser(t)

		pressJoin(t, view, "m")
		assert.Equal(t, lobby.BrowseRanked, view.filter.Mode)
		require.Len(t, view.entries, 1, "only the ranked table matches")
		assert.True(t, view.entries[0].Ranked)

		pressJoin(t, view, "m")
		assert.Equal(t, lobby.BrowseCasual, view.filter.Mode)
		require.Len(t, view.entries, 1)
		assert.False(t, view.entries[0].Ranked)

		pressJoin(t, view, "m")
		assert.Equal(t, lobby.BrowseAny, view.filter.Mode)
		assert.Len(t, view.entries, 2)
	})

	t.Run("seats toggles between joinable and every table", func(t *testing.T) {
		t.Parallel()
		view := newBrowser(t)
		require.True(t, view.filter.OnlyWithRoom, "the browser opens on joinable tables only")

		pressJoin(t, view, "o")
		assert.False(t, view.filter.OnlyWithRoom)

		pressJoin(t, view, "o")
		assert.True(t, view.filter.OnlyWithRoom)
	})
}

func TestJoin_FilterAppliesImmediatelyAndResetsTheCursor(t *testing.T) {
	t.Parallel()
	m := newManager(t)
	openPublicTable(t, m, "poker", testutil.UID(1), "poker")
	openPublicTable(t, m, "eights", testutil.UID(2), testGameSlug)

	view := newJoinModel(t, m)
	pressJoin(t, view, "j")
	require.Equal(t, 1, view.cursor)

	pressJoin(t, view, "g")

	assert.Zero(t, view.cursor, "the list changed, so the cursor goes back to the top")
	assert.Len(t, view.entries, 1, "and the narrower list is already on screen")
}

func TestJoin_GameFilterWithNoTablesFallsBackToAny(t *testing.T) {
	t.Parallel()
	m := newManager(t)
	view := newJoinModel(t, m)
	view.filter.Slug = "poker"

	view.cycleGame()

	assert.Empty(t, view.filter.Slug)
}

func TestJoin_ViewShowsTheColumns(t *testing.T) {
	t.Parallel()
	m := newManager(t)
	ranked := openPublicTable(t, m, "poker", testutil.UID(1), "poker", lobby.WithRanked(true), lobby.WithMaxPlayers(4))

	view := newJoinModel(t, m)
	rendered := tuitest.StripANSI(view.View().Content)

	assert.NotContains(t, rendered, ranked.Code(), "public browse must not advertise join codes")
	assert.NotContains(t, rendered, "CODE", "the code column is gone")
	assert.Contains(t, rendered, "Game")
	assert.Contains(t, rendered, "Seats")
	assert.Contains(t, rendered, "Poker")
	assert.Contains(t, rendered, "1/4", "seats taken over seats available")
	assert.Contains(t, rendered, "ranked", "ranked or casual has to be visible before joining")
	assert.Contains(t, rendered, "g any game", "the active filters are on screen")
	assert.Contains(t, rendered, ">", "the selection marker sits left of the table")
}

func TestJoin_OnlyTheMarkerHangsLeftOfTheText(t *testing.T) {
	t.Parallel()
	m := newManager(t)
	openPublicTable(t, m, "poker", testutil.UID(1), "poker")
	view := newJoinModel(t, m)

	columnOf := func(text string) int {
		for line := range strings.Lines(tuitest.StripANSI(view.renderContent(30))) {
			if before, _, found := strings.Cut(line, text); found {
				return lg.Width(before)
			}
		}
		t.Fatalf("%q is not on the screen", text)
		return 0
	}

	assert.Zero(t, columnOf("> Poker"))
	for _, text := range []string{"g any game", "Game  ", "-----", "Poker", "1-1 of 1", "Have a private", "> 8-character"} {
		assert.Equal(t, lg.Width(rowCursor), columnOf(text), text)
	}
}

func TestJoin_GlobalKeysSurviveTheCodePrompt(t *testing.T) {
	t.Parallel()
	m := newManager(t)
	view := newJoinModel(t, m)

	pressJoin(t, view, "c")
	require.True(t, view.writingCode, "the code prompt has to be open for this to mean anything")

	_, cmd := view.Update(tuitest.Key("ctrl+c"))
	require.NotNil(t, cmd, "ctrl+c has to quit from a focused field too")
	assert.IsType(t, tea.QuitMsg{}, cmd())

	view.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	assert.Equal(t, 100, view.global.Width, "a resize still has to reach the layout")
	assert.Equal(t, 30, view.global.Height)
}

func TestJoin_TypingReachesTheCodeField(t *testing.T) {
	t.Parallel()
	m := newManager(t)
	view := newJoinModel(t, m)

	pressJoin(t, view, "c")
	for _, key := range []string{"a", "b"} {
		pressJoin(t, view, key)
	}

	assert.Equal(t, "AB", view.textInput.Value(), "codes are upper-cased as they are typed")
}

func TestJoin_TheCodePromptFooterOffersOnlyItsOwnKeys(t *testing.T) {
	t.Parallel()
	view := newJoinModel(t, newManager(t))

	pressJoin(t, view, "c")
	out := tuitest.StripANSI(view.View().Content)

	for _, swallowed := range []string{"c enter code", "g any game", "m any mode", "o with seats", "n new game", "p profile"} {
		assert.NotContains(t, out, swallowed, "the code field takes this key as text")
	}
	assert.Contains(t, out, "enter join · esc cancel")

	pressJoin(t, view, "esc")
	assert.Contains(t, tuitest.StripANSI(view.View().Content), "g any game", "browsing offers the filters again")
}

func TestJoin_ViewSaysWhenNothingMatches(t *testing.T) {
	t.Parallel()
	m := newManager(t)
	view := newJoinModel(t, m)

	rendered := tuitest.StripANSI(view.View().Content)

	assert.Contains(t, rendered, "No lobbies match")
}

func TestJoin_TheCodePromptNoticeOffersNoFilterKeys(t *testing.T) {
	t.Parallel()
	view := newJoinModel(t, newManager(t))

	pressJoin(t, view, "c")
	out := tuitest.StripANSI(view.View().Content)

	assert.Contains(t, out, "No lobbies match", "the empty list still says why it is empty")
	assert.NotContains(t, out, "to widen", "the code field takes these keys as text")

	pressJoin(t, view, "esc")
	assert.Contains(t, tuitest.StripANSI(view.View().Content), "Press o to widen",
		"browsing offers the filters again")
}

func TestJoin_TheWidenHintNamesOnlyTheFiltersThatAreNarrowed(t *testing.T) {
	t.Parallel()
	view := newJoinModel(t, newManager(t))
	hint := func() string {
		out := strings.Join(strings.Fields(tuitest.StripANSI(view.View().Content)), " ")
		_, after, found := strings.Cut(out, "No lobbies match right now")
		require.True(t, found, "no empty-list notice on screen:\n%s", out)
		return after
	}

	assert.True(t, strings.HasPrefix(hint(), ". Press o to widen the filters."), "only the seats filter is narrowed")

	pressJoin(t, view, "o")
	assert.NotContains(t, hint(), "to widen the filters", "every filter is at its widest, so there is nothing to press")

	pressJoin(t, view, "m")
	assert.True(t, strings.HasPrefix(hint(), ". Press m to widen the filters."))

	pressJoin(t, view, "o")
	assert.True(t, strings.HasPrefix(hint(), ". Press m or o to widen the filters."))
}

func TestJoin_TypingAgainClearsTheLastCodesError(t *testing.T) {
	t.Parallel()
	view := newJoinModel(t, newManager(t))
	pressJoin(t, view, "c")
	for k := range strings.SplitSeq("NOPE1234", "") {
		pressJoin(t, view, k)
	}
	pressJoin(t, view, "enter")
	require.Contains(t, tuitest.StripANSI(view.View().Content), "Error: lobby not found")

	pressJoin(t, view, "backspace")

	assert.NotContains(t, tuitest.StripANSI(view.View().Content), "Error:", "the error outlived the code it was about")
}

func TestJoin_TheCodePromptKeepsTheNoticeInPlace(t *testing.T) {
	t.Parallel()
	view := newJoinModel(t, newManager(t))

	column := func() int {
		for line := range strings.SplitSeq(tuitest.StripANSI(view.View().Content), "\n") {
			if c := strings.Index(line, "No lobbies match"); c >= 0 {
				return c
			}
		}
		t.Fatal("no empty-list notice on screen")
		return 0
	}

	browsing := column()
	pressJoin(t, view, "c")
	assert.Equal(t, browsing, column(), "the notice moved sideways when the code prompt opened")
}

func framedLine(t *testing.T, out, needle string) (left, right int) {
	t.Helper()
	for line := range strings.SplitSeq(out, "\n") {
		if !strings.Contains(line, needle) {
			continue
		}
		_, inner, ok := strings.Cut(line, "│")
		require.True(t, ok, "%q is outside the frame", line)
		inner, _, ok = strings.Cut(inner, "│")
		require.True(t, ok, "%q is outside the frame", line)
		text := strings.TrimLeft(inner, " ")
		left = lg.Width(inner) - lg.Width(text)
		return left, lg.Width(text) - lg.Width(strings.TrimRight(text, " "))
	}
	require.Failf(t, "not on screen", "%q is missing from:\n%s", needle, out)
	return 0, 0
}

func TestJoin_AnEmptyListKeepsTheLayoutAtTheMinimumSize(t *testing.T) {
	t.Parallel()
	view := newJoinModel(t, newManager(t))
	view.global.Theme = styles.NewTheme(true)
	view.global.Width, view.global.Height = styles.MinWidth, styles.MinHeight

	out := tuitest.StripANSI(view.View().Content)

	assert.Contains(t, out, "c enter code · esc back", "the footer broke inside an action:\n%s", out)
	left, right := framedLine(t, out, "Join Game")
	assert.InDelta(t, left, right, 1, "the title is off centre:\n%s", out)
}

func TestJoin_AnErrorKeepsTheScreenCentred(t *testing.T) {
	t.Parallel()
	for _, size := range []tuitest.Size{{Name: "80x24", Width: 80, Height: 24}, {Name: "100x30", Width: 100, Height: 30}} {
		t.Run(size.Name, func(t *testing.T) {
			t.Parallel()
			view := newJoinModel(t, newManager(t))
			view.global.Theme = styles.NewTheme(true)
			view.global.Width, view.global.Height = size.Width, size.Height
			view.entries = manyTables(3)
			before, _ := framedLine(t, tuitest.StripANSI(view.View().Content), "g any game")

			view.err = errors.New("invalid lobby code")
			out := tuitest.StripANSI(view.View().Content)

			after, _ := framedLine(t, out, "g any game")
			assert.Equal(t, before, after, "the filter line moved:\n%s", out)
			assert.Contains(t, out, "Error: invalid lobby code")
		})
	}
}

func manyTables(n int) []lobby.BrowseEntry {
	out := make([]lobby.BrowseEntry, 0, n)
	for i := range n {
		out = append(out, lobby.BrowseEntry{
			Code: fmt.Sprintf("T%03d", i), GameName: "Poker", Players: 1 + i%3, MaxPlayers: 4,
			Ranked: i%2 == 0, AvgElo: uint32(1500 + i),
		})
	}
	return out
}

func TestJoin_ViewFitsTheTerminal(t *testing.T) {
	t.Parallel()
	for _, size := range tuitest.FitSizes {
		t.Run(size.Name, func(t *testing.T) {
			t.Parallel()
			m := newJoinModel(t, newManager(t))
			m.global.Width, m.global.Height = size.Width, size.Height
			m.entries = manyTables(30)
			m.cursor = 25

			out := m.View().Content

			assert.LessOrEqual(t, lg.Height(out), size.Height, "taller than the terminal")
			assert.LessOrEqual(t, lg.Width(out), size.Width, "wider than the terminal")
			assert.Contains(t, tuitest.StripANSI(out), "> Poker", "the cursor row is on screen")
			assert.Contains(t, tuitest.StripANSI(out), "1525", "and it is the 26th table, not the first screenful")
		})
	}
}

func TestJoin_ViewWithAnErrorFitsTheTerminal(t *testing.T) {
	t.Parallel()
	for _, size := range tuitest.FitSizes {
		for _, n := range []int{30, 0} {
			t.Run(fmt.Sprintf("%s/%d_tables", size.Name, n), func(t *testing.T) {
				t.Parallel()
				m := newJoinModel(t, newManager(t))
				m.global.Width, m.global.Height = size.Width, size.Height
				m.entries = manyTables(n)
				m.err = errors.New("too many join attempts, please try again later")

				out := m.View().Content

				assert.LessOrEqual(t, lg.Height(out), size.Height, "taller than the terminal")
				assert.LessOrEqual(t, lg.Width(out), size.Width, "wider than the terminal")
				assert.Contains(t, tuitest.StripANSI(out), "Error:", "the error is still shown")
			})
		}
	}
}

func TestJoin_InitStartsTheRefreshLoop(t *testing.T) {
	t.Parallel()
	view := newJoinModel(t, newManager(t))

	assert.NotNil(t, view.Init())
}

func TestJoin_RefreshTickProducesARefreshMsg(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		view := newJoinModel(t, newManager(t))

		assert.Equal(t, refreshMsg{owner: view}, view.refreshTick()())
	})
}

func TestJoin_AStaleRefreshIsDroppedWithoutRearming(t *testing.T) {
	t.Parallel()
	m := newManager(t)
	left, current := newJoinModel(t, m), newJoinModel(t, m)

	_, cmd := current.Update(refreshMsg{owner: left})

	assert.Nil(t, cmd, "the old screen's tick must not start a second chain here")
}

func TestJoin_JoinByCode(t *testing.T) {
	t.Parallel()

	t.Run("an empty code is not a join attempt", func(t *testing.T) {
		t.Parallel()
		view := newJoinModel(t, newManager(t))

		_, cmd := view.joinByCode("")

		assert.Nil(t, cmd)
		assert.NoError(t, view.err, "the player typed nothing, which is not an error")
	})

	t.Run("an unknown code says so and re-reads the list", func(t *testing.T) {
		t.Parallel()
		m := newManager(t)
		view := newJoinModel(t, m)
		openPublicTable(t, m, "host", testutil.UID(1), testGameSlug)

		_, cmd := view.joinByCode("NOSUCH12")

		assert.Nil(t, cmd, "there is nowhere to navigate")
		require.Error(t, view.err)
		assert.Len(t, view.entries, 1, "the list was refreshed, not left stale")
		assert.Contains(t, tuitest.StripANSI(view.View().Content), "Error:")
	})

	t.Run("a good code seats the player and opens the lobby", func(t *testing.T) {
		t.Parallel()
		m := newManager(t)
		table := openPublicTable(t, m, "host", testutil.UID(1), testGameSlug)
		view := newJoinModel(t, m)

		_, cmd := view.joinByCode(table.Code())

		require.NotNil(t, cmd)
		change, ok := cmd().(router.ChangeViewMsg)
		require.True(t, ok)
		assert.Equal(t, router.RouteLobby, change.ViewName)
		assert.Same(t, table, change.Payload.Lobby, "the lobby view is handed the table that was joined")
		assert.NoError(t, view.err)
	})
}

func TestJoin_SelectingARowJoinsIt(t *testing.T) {
	t.Parallel()

	for _, key := range []string{"enter", "space"} {
		t.Run("with "+key, func(t *testing.T) {
			t.Parallel()
			m := newManager(t)
			openPublicTable(t, m, "host", testutil.UID(1), testGameSlug)
			view := newJoinModel(t, m)
			require.Len(t, view.entries, 1)

			_, cmd := view.Update(tuitest.Key(key))

			require.NotNil(t, cmd)
			change, ok := cmd().(router.ChangeViewMsg)
			require.True(t, ok)
			assert.Equal(t, router.RouteLobby, change.ViewName)
		})
	}
}

func TestJoin_CodeEntryFlow(t *testing.T) {
	t.Parallel()

	t.Run("escape cancels without joining", func(t *testing.T) {
		t.Parallel()
		view := newJoinModel(t, newManager(t))
		pressJoin(t, view, "c")
		require.True(t, view.writingCode)
		assert.Contains(t, tuitest.StripANSI(view.View().Content), "esc cancel",
			"the prompt says how to get out of it")

		pressJoin(t, view, "a")
		pressJoin(t, view, "esc")

		assert.False(t, view.writingCode)
		assert.NoError(t, view.err, "cancelling is not a failed join")
	})

	t.Run("escape clears the code and its error", func(t *testing.T) {
		t.Parallel()
		view := newJoinModel(t, newManager(t))
		pressJoin(t, view, "c")
		for _, key := range []string{"a", "b", "c", "enter"} {
			pressJoin(t, view, key)
		}
		require.Error(t, view.err, "an unknown code has to fail for this to mean anything")

		pressJoin(t, view, "esc")
		assert.Empty(t, view.textInput.Value(), "a cancelled code is gone")
		require.NoError(t, view.err, "and so is the error it left")
		assert.NotContains(t, tuitest.StripANSI(view.View().Content), "Error:")

		pressJoin(t, view, "c")
		pressJoin(t, view, "d")
		assert.Equal(t, "D", view.textInput.Value(), "the next code starts empty")
	})

	t.Run("backspace corrects a typo", func(t *testing.T) {
		t.Parallel()
		view := newJoinModel(t, newManager(t))
		pressJoin(t, view, "c")
		for _, key := range []string{"a", "b", "backspace"} {
			pressJoin(t, view, key)
		}

		assert.Equal(t, "A", view.textInput.Value())
	})

	t.Run("enter submits what was typed", func(t *testing.T) {
		t.Parallel()
		m := newManager(t)
		table := openPublicTable(t, m, "host", testutil.UID(1), testGameSlug)
		view := newJoinModel(t, m)

		pressJoin(t, view, "c")
		for _, r := range strings.ToLower(table.Code()) {
			pressJoin(t, view, string(r))
		}
		_, cmd := view.Update(tuitest.Key("enter"))

		require.NotNil(t, cmd, "a typed code is upper-cased on the way to the manager")
		change, ok := cmd().(router.ChangeViewMsg)
		require.True(t, ok)
		assert.Equal(t, router.RouteLobby, change.ViewName)
	})
}

func TestJoin_NonKeyMessagesReachTheFocusedField(t *testing.T) {
	t.Parallel()
	view := newJoinModel(t, newManager(t))

	_, cmd := view.Update(struct{ tea.Msg }{})
	assert.Nil(t, cmd, "while browsing there is nothing to forward it to")

	pressJoin(t, view, "c")
	updated, _ := view.Update(struct{ tea.Msg }{})
	_, ok := updated.(*joinModel)
	assert.True(t, ok, "a focused field still owns the message")
}

func TestJoin_FilterLineNamesEveryFilter(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		filter lobby.BrowseFilter
		want   string
	}{
		{name: "the defaults", filter: lobby.BrowseFilter{OnlyWithRoom: true}, want: "g any game · m any mode · o with seats"},
		{name: "ranked only", filter: lobby.BrowseFilter{Mode: lobby.BrowseRanked}, want: "g any game · m ranked · o all lobbies"},
		{name: "casual only", filter: lobby.BrowseFilter{Mode: lobby.BrowseCasual}, want: "g any game · m casual · o all lobbies"},
		{name: "pinned to a game", filter: lobby.BrowseFilter{Slug: "poker"}, want: "g Poker · m any mode · o all lobbies"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			view := newJoinModel(t, newManager(t))
			view.games = []game.Module{{Name: "Poker", Slug: "poker"}}
			view.global.Games = view.games
			view.filter = tt.filter

			assert.Equal(t, tt.want, tuitest.StripANSI(view.filterLine()))
		})
	}
}

func TestJoin_FilterLineNamesAGameWithNoTablesLeft(t *testing.T) {
	t.Parallel()
	view := newJoinModel(t, newManager(t))
	view.games = nil
	view.filter = lobby.BrowseFilter{Slug: testGameSlug}

	assert.Equal(t, "g "+testGameName+" · m any mode · o all lobbies", tuitest.StripANSI(view.filterLine()))
}

func TestJoin_TheFiltersStayWholeOnOneRowAtEverySize(t *testing.T) {
	t.Parallel()
	view := newJoinModel(t, newManager(t))
	view.entries = manyTables(20)
	for _, size := range tuitest.FitSizes {
		view.global.Width, view.global.Height = size.Width, size.Height
		for _, g := range catalog.Modules(catalog.Games) {
			for mode, label := range map[lobby.BrowseMode]string{lobby.BrowseAny: "any mode", lobby.BrowseRanked: "ranked", lobby.BrowseCasual: "casual"} {
				for withRoom, lobbies := range map[bool]string{true: "with seats", false: "all lobbies"} {
					view.global.Games = catalog.Modules(catalog.Games)
					view.filter = lobby.BrowseFilter{Slug: g.Slug, Mode: mode, OnlyWithRoom: withRoom}
					assert.Contains(t, tuitest.StripANSI(view.View().Content),
						"g "+g.Name+" · m "+label+" · o "+lobbies, size.Name)
				}
			}
		}
	}
}

func TestJoin_OffersNoKeyThatDoesNothing(t *testing.T) {
	t.Parallel()
	view := newJoinModel(t, newManager(t))
	screen := func() string { return tuitest.StripANSI(view.View().Content) }

	assert.NotContains(t, screen(), "enter join", "there is no lobby to join")
	assert.Contains(t, screen(), "c enter code · esc back")

	view.entries = manyTables(20)
	assert.Contains(t, screen(), "enter join · c enter code")
	assert.Contains(t, screen(), "of 20 · ↑/↓ scroll")

	pressJoin(t, view, "c")
	assert.Contains(t, screen(), "of 20")
	assert.NotContains(t, screen(), "scroll", "the code field has the keys")
}

func TestJoin_TheCursorStaysOnItsTableWhenAnotherCloses(t *testing.T) {
	t.Parallel()
	m := newManager(t)
	for i := range uint64(3) {
		openPublicTable(t, m, fmt.Sprintf("host%d", i), testutil.UID(i+1), testGameSlug)
	}
	view := newJoinModel(t, m)
	pressJoin(t, view, "down")
	picked := view.entries[1].Code

	closing, err := m.FindLobbyByCode(view.entries[0].Code)
	require.NoError(t, err)
	everyoneLeaves(m, closing)
	view.Update(refreshMsg{owner: view})

	require.Len(t, view.entries, 2)
	assert.Equal(t, picked, view.entries[view.cursor].Code)
}

func TestJoin_PasteComesFromThePlayersTerminalOnly(t *testing.T) {
	t.Parallel()
	view := newJoinModel(t, newManager(t))
	pressJoin(t, view, "c")

	_, cmd := view.Update(tuitest.Key("ctrl+v"))
	assert.Nil(t, cmd, "ctrl+v would read the server's own clipboard")

	view.Update(tea.PasteMsg{Content: "ABCD1234"})
	assert.Equal(t, "ABCD1234", view.textInput.Value())
}

func TestJoin_APastedCodeReadsLikeATypedOne(t *testing.T) {
	t.Parallel()

	for _, paste := range []string{"abcd1234", " ABCD1234", "\tabcd1234 \n"} {
		t.Run(paste, func(t *testing.T) {
			t.Parallel()
			view := newJoinModel(t, newManager(t))
			pressJoin(t, view, "c")

			view.Update(tea.PasteMsg{Content: paste})

			assert.Equal(t, "ABCD1234", view.textInput.Value())
		})
	}
}

func TestJoin_APastedCodeReplacesTheOneInTheField(t *testing.T) {
	t.Parallel()
	view := newJoinModel(t, newManager(t))
	pressJoin(t, view, "c")
	view.Update(tea.PasteMsg{Content: "ABCD1235"})
	pressJoin(t, view, "enter")
	require.Error(t, view.err)

	view.Update(tea.PasteMsg{Content: "ABCD1234"})

	assert.Equal(t, "ABCD1234", view.textInput.Value())
	assert.NoError(t, view.err, "the error outlived the code it was about")
}

func TestJoin_ARefusalIsNotShownBesideTheNextTable(t *testing.T) {
	t.Parallel()

	for _, key := range []string{"up", "down", "g", "m", "o", "c"} {
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			view := newJoinModel(t, newManager(t))
			view.entries = manyTables(3)
			pressJoin(t, view, "enter")
			require.Error(t, view.err, "a table that is gone has to be refused for this to mean anything")
			view.Update(refreshMsg{owner: view})
			require.Error(t, view.err, "the refusal stays until the player does something")

			pressJoin(t, view, key)

			assert.NoError(t, view.err)
		})
	}
}
