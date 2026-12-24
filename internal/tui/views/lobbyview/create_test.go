package lobbyview

import (
	"errors"
	"strings"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/game/crazyeight"
	"github.com/Pieczasz/tty-cards/internal/game/hearts"
	"github.com/Pieczasz/tty-cards/internal/game/poker"
	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"

	tea "charm.land/bubbletea/v2"
	lg "charm.land/lipgloss/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func bothGames() []game.Module {
	return []game.Module{
		{Name: "Poker", Slug: "poker", MinPlayers: poker.MinPlayers, MaxPlayers: poker.MaxPlayers},
		{Name: "Crazy Eights", Slug: "crazy_eights", MinPlayers: crazyeight.MinPlayers, MaxPlayers: crazyeight.MaxPlayers},
	}
}

func newCreateModel(t *testing.T) *createModel {
	t.Helper()
	global := router.GlobalContext{
		Player: lobby.NewPlayer(testUser(1, "alice")),
		Games:  bothGames(),
		Width:  120,
		Height: 40,
	}
	m, ok := NewCreate(global).(*createModel)
	require.True(t, ok)
	return m
}

func TestCreate_SwitchingGameClampsMaxPlayers(t *testing.T) {
	t.Parallel()
	m := newCreateModel(t)

	pokerIdx, crazyIdx := -1, -1
	for i, mod := range m.gameOptions {
		switch mod.Slug {
		case "poker":
			pokerIdx = i
		case "crazy_eights":
			crazyIdx = i
		}
	}
	require.NotEqual(t, -1, pokerIdx, "Poker must be offered")
	require.NotEqual(t, -1, crazyIdx, "Crazy Eights must be offered")

	m.gameIndex = pokerIdx
	m.seatsAsked = 9
	assert.Equal(t, 9, m.maxPlayers(), "poker allows nine seats")

	m.gameIndex = crazyIdx
	assert.Equal(t, 6, m.maxPlayers(), "crazy eights caps at six, so the setting must come down")
}

func TestNewCreate_OpensAtASeatCountTheFirstGameAccepts(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct{ minPlayers, maxPlayers, want int }{
		"a game for two":          {minPlayers: 2, maxPlayers: 2, want: 2},
		"a game for five or more": {minPlayers: 5, maxPlayers: 8, want: 5},
		"a game that seats four":  {minPlayers: 2, maxPlayers: 9, want: 4},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			first := game.Module{
				Name: "First", Slug: "first", MinPlayers: tt.minPlayers, MaxPlayers: tt.maxPlayers,
				Factory: func() game.Rules { return &poker.Rules{} },
			}
			hero := lobby.NewPlayer(testUser(1, "alice"))
			manager := lobby.NewManager(t.Context(), nil, game.NewRegistry(first))
			t.Cleanup(func() { manager.LeaveLobby(hero) })
			m := NewCreate(router.GlobalContext{Player: hero, LobbyManager: manager, Games: []game.Module{first}})

			for range createCursorSubmit {
				_, _ = m.Update(tuitest.Key("down"))
			}
			_, _ = m.Update(tuitest.Key("enter"))

			require.NoError(t, m.(*createModel).err, "the untouched form is refused")
			assert.Equal(t, tt.want, manager.FindLobbyByPlayer(hero).Snapshot().Limit)
		})
	}
}

func TestCreate_AGameWithOneSeatCountKeepsIt(t *testing.T) {
	t.Parallel()
	heartsOnly := []game.Module{{Name: "Hearts", Slug: "hearts", MinPlayers: hearts.MinPlayers, MaxPlayers: hearts.MaxPlayers}}
	m, ok := NewCreate(router.GlobalContext{Player: lobby.NewPlayer(testUser(1, "alice")), Games: heartsOnly}).(*createModel)
	require.True(t, ok)
	m.cursor = createCursorPlayers

	for _, delta := range []int{-1, 1} {
		m.adjustSetting(delta)
		assert.Equal(t, 4, m.maxPlayers(), "hearts seats exactly four")
	}
}

func TestCreate_ClampRaisesBelowMinimum(t *testing.T) {
	t.Parallel()
	m := newCreateModel(t)

	m.seatsAsked = 1
	assert.GreaterOrEqual(t, m.maxPlayers(), 2, "no game starts with fewer than two seats")
}

func TestCreate_ClampLeavesValidValueAlone(t *testing.T) {
	t.Parallel()
	m := newCreateModel(t)

	m.seatsAsked = 4
	assert.Equal(t, 4, m.maxPlayers())
}

func TestCreate_OffersOnlyWhatTheSessionHas(t *testing.T) {
	t.Parallel()

	global := router.GlobalContext{
		Player: lobby.NewPlayer(testUser(1, "alice")),
		Width:  120,
		Height: 40,
	}
	m, ok := NewCreate(global).(*createModel)
	require.True(t, ok)

	assert.Empty(t, m.gameOptions, "no registered game means no game on the form")
	assert.Empty(t, m.selectedGame().Slug)

	require.NotPanics(t, func() { m.View() }, "an empty form still has to render")

	m.cursor = createCursorSubmit
	_, cmd := m.handleKey(tuitest.Key("enter"))
	assert.Nil(t, cmd, "there is nothing to create, so nowhere to navigate")
	assert.ErrorIs(t, m.err, errNoGames)
}

func TestCreate_OffersEveryRegisteredGame(t *testing.T) {
	t.Parallel()
	m := newCreateModel(t)

	var want, got []string
	for _, mod := range m.global.Games {
		want = append(want, mod.Slug)
	}
	for _, mod := range m.gameOptions {
		got = append(got, mod.Slug)
	}
	assert.Equal(t, want, got)
}

func TestCreate_NavigationKeys(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		key  string
		want router.Route
	}{
		{name: "new game", key: "n", want: router.RouteLobbyCreate},
		{name: "join game", key: "f", want: router.RouteLobbyJoin},
		{name: "profile", key: "p", want: router.RouteProfile},
		{name: "leaderboard", key: "t", want: router.RouteLeaderboard},
		{name: "escape goes home", key: "esc", want: router.RouteHome},
		{name: "quit goes home", key: "q", want: router.RouteHome},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := newCreateModel(t)
			_, cmd := m.Update(tuitest.Key(tt.key))
			assert.Equal(t, tt.want, routeOf(t, cmd))
		})
	}
}

func TestCreate_InitSchedulesNothing(t *testing.T) {
	t.Parallel()
	assert.Nil(t, newCreateModel(t).Init())
}

func TestCreate_AdjustSettingPerRow(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		cursor int
		keys   []string
		check  func(t *testing.T, m *createModel)
	}{
		{
			name: "game steps forward through the options", cursor: createCursorGame, keys: []string{"l"},
			check: func(t *testing.T, m *createModel) {
				t.Helper()
				assert.Equal(t, 1, m.gameIndex)
			},
		},
		{
			name: "game goes from the last option to the first", cursor: createCursorGame, keys: []string{"h", "l"},
			check: func(t *testing.T, m *createModel) {
				t.Helper()
				assert.Zero(t, m.gameIndex)
			},
		},
		{
			name: "game goes from the first option to the last", cursor: createCursorGame, keys: []string{"h"},
			check: func(t *testing.T, m *createModel) {
				t.Helper()
				assert.Equal(t, len(m.gameOptions)-1, m.gameIndex)
			},
		},
		{
			name: "max players goes from the fewest to the most", cursor: createCursorPlayers,
			keys: []string{"h", "h", "h"},
			check: func(t *testing.T, m *createModel) {
				t.Helper()
				_, maxP := m.playerBounds()
				assert.Equal(t, maxP, m.maxPlayers())
			},
		},
		{
			name: "max players goes from the most to the fewest", cursor: createCursorPlayers,
			keys: []string{"h", "h", "h", "l"},
			check: func(t *testing.T, m *createModel) {
				t.Helper()
				assert.Equal(t, 2, m.maxPlayers())
			},
		},
		{
			name: "visibility toggles either way", cursor: createCursorVisibility, keys: []string{"l"},
			check: func(t *testing.T, m *createModel) {
				t.Helper()
				assert.False(t, m.isPrivate)
			},
		},
		{
			name: "visibility toggles back", cursor: createCursorVisibility, keys: []string{"l", "h"},
			check: func(t *testing.T, m *createModel) {
				t.Helper()
				assert.True(t, m.isPrivate)
			},
		},
		{
			name: "mode toggles either way", cursor: createCursorMode, keys: []string{"h"},
			check: func(t *testing.T, m *createModel) {
				t.Helper()
				assert.True(t, m.isRanked)
			},
		},
		{
			name: "the submit row has nothing to adjust", cursor: createCursorSubmit, keys: []string{"l", "h"},
			check: func(t *testing.T, m *createModel) {
				t.Helper()
				assert.Zero(t, m.gameIndex)
				assert.Equal(t, 4, m.maxPlayers())
				assert.True(t, m.isPrivate)
				assert.False(t, m.isRanked)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			m := newCreateModel(t)
			m.cursor = tt.cursor
			for _, key := range tt.keys {
				m.Update(tuitest.Key(key))
			}
			tt.check(t, m)
		})
	}
}

func TestCreate_CursorStaysInBounds(t *testing.T) {
	t.Parallel()
	m := newCreateModel(t)

	for range 10 {
		m.Update(tuitest.Key("j"))
	}
	assert.Equal(t, createCursorSubmit, m.cursor)

	for range 10 {
		m.Update(tuitest.Key("k"))
	}
	assert.Equal(t, createCursorGame, m.cursor)
}

func TestCreate_SubmitBuildsTheLobbyFromTheForm(t *testing.T) {
	t.Parallel()
	m := newCreateModel(t)
	m.global.LobbyManager = newManager(t)
	m.seatsAsked = 5
	m.isPrivate = false
	m.isRanked = true
	m.cursor = createCursorSubmit

	_, cmd := m.Update(tuitest.Key("enter"))

	require.NotNil(t, cmd)
	change, ok := cmd().(router.ChangeViewMsg)
	require.True(t, ok)
	assert.Equal(t, router.RouteLobby, change.ViewName)
	created := change.Payload.Lobby
	require.NotNil(t, created, "the lobby view is handed the lobby that was just made")
	assert.Equal(t, m.selectedGame().Name, created.Snapshot().GameName)
	assert.Equal(t, 5, created.Snapshot().Limit)
	assert.False(t, created.Snapshot().Private)
	assert.True(t, created.Snapshot().Ranked)
	assert.NoError(t, m.err)
}

func TestCreate_SubmitShowsTheManagersRefusal(t *testing.T) {
	t.Parallel()
	manager := newManager(t)
	m := newCreateModel(t)
	m.global.LobbyManager = manager
	_, err := manager.CreateLobby(m.global.Player, lobby.WithCardGame(m.selectedGame().Slug))
	require.NoError(t, err)

	m.cursor = createCursorSubmit
	_, cmd := m.Update(tuitest.Key("enter"))

	assert.Nil(t, cmd, "nothing was created, so there is nowhere to navigate")
	require.Error(t, m.err)
	assert.Contains(t, m.View().Content, "Error:")
}

func TestCreate_EnterOffTheSubmitRowDoesNothing(t *testing.T) {
	t.Parallel()
	m := newCreateModel(t)
	m.global.LobbyManager = newManager(t)
	m.cursor = createCursorVisibility

	_, cmd := m.Update(tuitest.Key("enter"))

	assert.Nil(t, cmd)
	assert.NoError(t, m.err)
}

func TestCreate_MaxPlayersFallsBackWithNoGameToSelect(t *testing.T) {
	t.Parallel()
	m := newCreateModel(t)
	m.gameOptions = nil

	minP, maxP := m.playerBounds()
	assert.Equal(t, fallbackMinPlayers, minP)
	assert.Equal(t, fallbackMaxPlayers, maxP)
}

func TestCreate_UpdateIgnoresWhatIsNotAKey(t *testing.T) {
	t.Parallel()
	m := newCreateModel(t)

	_, cmd := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	assert.Nil(t, cmd)
	assert.Equal(t, 80, m.global.Width)
	assert.Equal(t, 24, m.global.Height)

	_, cmd = m.Update(refreshMsg{})
	assert.Nil(t, cmd)
	assert.Zero(t, m.cursor, "and it is not read as a cursor move")
}

func TestCreateView_FitsTheTerminal(t *testing.T) {
	t.Parallel()
	for _, size := range tuitest.FitSizes {
		t.Run(size.Name, func(t *testing.T) {
			t.Parallel()
			m := newCreateModel(t)
			m.global.Theme = styles.NewTheme(true)
			m.global.Width, m.global.Height = size.Width, size.Height
			m.err = errors.New("no games are available right now")

			out := m.View().Content

			assert.LessOrEqual(t, lg.Height(out), size.Height, "taller than the terminal")
			assert.LessOrEqual(t, lg.Width(out), size.Width, "wider than the terminal")
		})
	}
}

func TestCreateView_TheFooterNamesTheArrows(t *testing.T) {
	t.Parallel()
	m := newCreateModel(t)

	out := tuitest.StripANSI(m.View().Content)

	assert.Contains(t, out, "↑/↓ select · ←/→ change · esc back")

	m.cursor = createCursorSubmit
	assert.Contains(t, tuitest.StripANSI(m.View().Content), "↑/↓ select · enter create · esc back",
		"enter is offered only where it creates")
}

func TestSettingLabels(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "Ranked", modeLabel(true))
	assert.Equal(t, "Private", visibilityLabel(true))
	assert.Equal(t, "Public", visibilityLabel(false), "no gap before the arrow")
	assert.Len(t, modeLabel(false), len(modeLabel(true)))
}

func TestCreate_ChangingAChoiceMovesNothing(t *testing.T) {
	t.Parallel()
	for _, row := range []int{createCursorGame, createCursorPlayers, createCursorVisibility, createCursorMode} {
		m := newCreateModel(t)
		m.cursor = row
		before := columnOf(t, m, "Visibility")

		m.Update(tuitest.Key("l"))
		assert.Equal(t, before, columnOf(t, m, "Visibility"), "row %d", row)
	}
}

func columnOf(t *testing.T, m tea.Model, label string) int {
	t.Helper()
	for line := range strings.Lines(tuitest.StripANSI(m.View().Content)) {
		if column := strings.Index(line, label); column >= 0 {
			return column
		}
	}
	require.Failf(t, "not on the screen", "%q", label)
	return 0
}

func TestCreate_BrowsingGamesKeepsThePlayerCountTheyChose(t *testing.T) {
	t.Parallel()
	m := newCreateModel(t)
	m.gameOptions = []game.Module{
		{Name: "Crazy Eights", Slug: "crazy_eights", MinPlayers: 2, MaxPlayers: 6},
		{Name: "Gin Rummy", Slug: "gin_rummy", MinPlayers: 2, MaxPlayers: 2},
		{Name: "Poker", Slug: "poker", MinPlayers: 2, MaxPlayers: 9},
	}
	pressAndRead := func(keys ...string) string {
		for _, key := range keys {
			_, _ = m.Update(tuitest.Key(key))
		}
		return tuitest.StripANSI(m.View().Content)
	}

	require.Contains(t, pressAndRead(), "Max Players: < 4 >")
	assert.Contains(t, pressAndRead("right"), "Max Players: < 2 >", "gin rummy seats two")
	assert.Contains(t, pressAndRead("right"), "Max Players: < 4 >", "poker seats the four asked for")

	require.Contains(t, pressAndRead("down", "right", "right", "right", "up"), "Max Players: < 7 >")
	assert.Contains(t, pressAndRead("right"), "Max Players: < 6 >", "crazy eights caps at six")
	assert.Contains(t, pressAndRead("left"), "Max Players: < 7 >")

	require.Contains(t, pressAndRead("right", "down", "left", "up"), "Max Players: < 5 >", "a change starts from the number shown")
	assert.Contains(t, pressAndRead("left"), "Max Players: < 5 >", "and is the choice from then on")
}
