package views_test

import (
	"image/color"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"
	"github.com/Pieczasz/tty-cards/internal/tui/views"

	tea "charm.land/bubbletea/v2"
	lg "charm.land/lipgloss/v2"
	"github.com/Pieczasz/tty-cards/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHomeHintsAllRoute(t *testing.T) {
	t.Parallel()

	for _, hint := range views.HomeHints {
		t.Run(hint.Key, func(t *testing.T) {
			t.Parallel()
			if hint.Key == "q" {
				return
			}
			route, ok := views.GlobalRoute(hint.Key)
			assert.True(t, ok, "home offers %q but no route resolves it", hint.Key)
			assert.NotEmpty(t, route)
		})
	}
}

func TestNavigateOn(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		key     string
		want    router.Route
		handled bool
	}{
		{name: "new lobby", key: "n", want: router.RouteLobbyCreate, handled: true},
		{name: "join lobby", key: "f", want: router.RouteLobbyJoin, handled: true},
		{name: "profile", key: "p", want: router.RouteProfile, handled: true},
		{name: "leaderboard", key: "t", want: router.RouteLeaderboard, handled: true},
		{name: "escape means back", key: "esc", want: router.RouteHome, handled: true},
		{name: "q means back", key: "q", want: router.RouteHome, handled: true},
		{name: "an unbound key is left to the view", key: "z", handled: false},
		{name: "enter is left to the view", key: "enter", handled: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cmd, ok := views.NavigateOn(tt.key)
			require.Equal(t, tt.handled, ok)
			if !tt.handled {
				assert.Nil(t, cmd, "an unhandled key must not produce a command")
				return
			}

			require.NotNil(t, cmd)
			msg, isChange := cmd().(router.ChangeViewMsg)
			require.True(t, isChange, "a handled key must navigate")
			assert.Equal(t, tt.want, msg.ViewName)
		})
	}
}

func TestGlobalRouteExcludesBackKeys(t *testing.T) {
	t.Parallel()

	for _, key := range []string{"esc", "q"} {
		_, ok := views.GlobalRoute(key)
		assert.False(t, ok, "%q must not be a global shortcut", key)
	}
}

func TestSessionPlayerID(t *testing.T) {
	t.Parallel()

	t.Run("no player yet", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, views.SessionPlayerID(router.GlobalContext{}),
			"an empty ID is what a caller can test; a formatted zero is not")
	})

	t.Run("a signed-in player", func(t *testing.T) {
		t.Parallel()
		g := router.GlobalContext{Player: lobby.NewPlayer(&db.User{ID: testutil.UID(7), Username: "alice"})}
		assert.Equal(t, testutil.UID(7).String(), views.SessionPlayerID(g))
	})
}

func TestListenOn(t *testing.T) {
	t.Parallel()

	open := make(chan int, 1)
	open <- 42

	closed := make(chan int)
	close(closed)

	tests := []struct {
		name string
		ch   <-chan int
		want tea.Msg
	}{
		{name: "a nil channel is a released subscription", ch: nil, want: nil},
		{name: "a closed channel ends the stream", ch: closed, want: nil},
		{name: "a value is handed to the wrapper", ch: open, want: "42"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cmd := views.ListenOn(tt.ch, func(v int) tea.Msg { return strconv.Itoa(v) })
			require.NotNil(t, cmd)

			got := make(chan tea.Msg, 1)
			go func() { got <- cmd() }()

			select {
			case msg := <-got:
				assert.Equal(t, tt.want, msg)
			case <-time.After(2 * time.Second):
				t.Fatal("ListenOn blocked; it must return rather than park a goroutine")
			}
		})
	}
}

func TestHandleCommonMsg(t *testing.T) {
	t.Parallel()

	t.Run("a resize updates the view's context", func(t *testing.T) {
		t.Parallel()
		g := router.GlobalContext{Width: 10, Height: 5}

		handled, cmd := views.HandleCommonMsg(tea.WindowSizeMsg{Width: 120, Height: 50}, &g)

		assert.True(t, handled)
		assert.Nil(t, cmd)
		assert.Equal(t, 120, g.Width)
		assert.Equal(t, 50, g.Height)
	})

	t.Run("a background change swaps the theme in place", func(t *testing.T) {
		t.Parallel()
		g := router.GlobalContext{Theme: styles.NewTheme(true)}
		require.True(t, g.Palette().Dark)

		handled, cmd := views.HandleCommonMsg(tea.BackgroundColorMsg{Color: color.White}, &g)

		assert.True(t, handled)
		assert.Nil(t, cmd)
		assert.False(t, g.Palette().Dark, "a light terminal must not keep the dark palette")

		handled, _ = views.HandleCommonMsg(tea.BackgroundColorMsg{Color: color.Black}, &g)
		assert.True(t, handled)
		assert.True(t, g.Palette().Dark)
	})

	t.Run("a reseated player replaces the session's", func(t *testing.T) {
		t.Parallel()
		g := router.GlobalContext{Player: lobby.NewPlayer(&db.User{ID: testutil.UID(1), Username: "alice"})}
		p := &game.Player{ID: testutil.UID(1).String(), UserID: testutil.UID(1), Name: "alice"}

		handled, cmd := views.HandleCommonMsg(router.UpdatePlayer(p)(), &g)

		assert.True(t, handled)
		assert.Nil(t, cmd)
		assert.Same(t, p, g.Player)
	})

	t.Run("ctrl+c quits", func(t *testing.T) {
		t.Parallel()
		g := router.GlobalContext{}

		handled, cmd := views.HandleCommonMsg(tuitest.Key("ctrl+c"), &g)

		assert.True(t, handled)
		require.NotNil(t, cmd)
		assert.IsType(t, tea.QuitMsg{}, cmd())
	})

	t.Run("any other key is left to the view", func(t *testing.T) {
		t.Parallel()
		g := router.GlobalContext{}

		for _, key := range []tea.KeyPressMsg{
			tuitest.Key("g"),
			tuitest.Key("enter"),
			{Code: 'c'},
		} {
			handled, cmd := views.HandleCommonMsg(key, &g)
			assert.False(t, handled, "%s must reach the view", key.String())
			assert.Nil(t, cmd)
		}
	})

	t.Run("an unrelated message is not ours", func(t *testing.T) {
		t.Parallel()
		g := router.GlobalContext{}

		handled, cmd := views.HandleCommonMsg("something else", &g)

		assert.False(t, handled)
		assert.Nil(t, cmd)
	})
}

func TestRenderScreen_AgreesWithScreenContentHeight(t *testing.T) {
	t.Parallel()

	for _, size := range []struct {
		name string
		w, h int
	}{
		{"the declared minimum", styles.MinWidth, styles.MinHeight},
		{"a stock terminal", 80, 24},
		{"a roomy terminal", 100, 30},
		{"a tall terminal", 120, 50},
	} {
		t.Run(size.name, func(t *testing.T) {
			t.Parallel()
			g := router.GlobalContext{Theme: styles.NewTheme(true), Width: size.w, Height: size.h}
			actions := []styles.Hint{{Key: "g", Label: "filter"}, {Key: "↑/↓", Label: "page"}}

			budget := views.ScreenContentHeight(g, "Leaderboard", actions)
			require.Positive(t, budget, "a supported size must leave room for content")

			var handed int
			out := views.RenderScreen(g, "Leaderboard", actions, func(height int) string {
				handed = height
				return strings.TrimRight(strings.Repeat("x\n", budget), "\n")
			})

			assert.Equal(t, budget, handed,
				"the budget a view pages by must be the one it is handed to draw into")
			assert.LessOrEqual(t, lg.Height(out), size.h, "the frame is taller than the terminal")
			assert.LessOrEqual(t, lg.Width(out), size.w, "the frame is wider than the terminal")
		})
	}
}

func TestRenderScreen_LeavesTheCallersHintsAlone(t *testing.T) {
	t.Parallel()

	g := router.GlobalContext{Theme: styles.NewTheme(true), Width: 100, Height: 30}
	backing := make([]styles.Hint, 3)
	local := backing[:2:3]
	local[0], local[1] = styles.Hint{Key: "g", Label: "game"}, styles.Hint{Key: "r", Label: "result"}

	views.RenderScreen(g, "Profile", local, func(int) string { return "" })
	views.ScreenContentHeight(g, "Profile", local)

	assert.Equal(t, styles.Hint{}, backing[2], "the back hint must not be written into the caller's array")
}

func TestRenderScreen_ShowsLocalActionsAndTheWayBack(t *testing.T) {
	t.Parallel()

	g := router.GlobalContext{Theme: styles.NewTheme(true), Width: 120, Height: 50}
	out := tuitest.StripANSI(views.RenderScreen(g, "Profile", []styles.Hint{{Key: "g", Label: "game"}},
		func(int) string { return "body" }))

	assert.Contains(t, out, "g game · esc back")
	assert.Contains(t, out, "body")
	assert.NotContains(t, out, "n new game", "the destinations live on the home screen")
}

func TestRenderSeatedScreen_OffersOnlyItsOwnHints(t *testing.T) {
	t.Parallel()

	g := router.GlobalContext{Theme: styles.NewTheme(true), Width: 120, Height: 50}
	out := tuitest.StripANSI(views.RenderSeatedScreen(g, "Lobby", []styles.Hint{{Key: "r", Label: "ready"}},
		func(int) string { return "body" }))

	assert.Contains(t, out, "r ready")
	assert.NotContains(t, out, "esc back")
	assert.NotContains(t, out, "n new game")
}

func TestRenderCenteredLayout(t *testing.T) {
	t.Parallel()

	t.Run("fills the terminal", func(t *testing.T) {
		t.Parallel()
		g := router.GlobalContext{Theme: styles.NewTheme(true), Width: 100, Height: 30}

		out := views.RenderCenteredLayout(g, "header", "content", "footer")

		assert.Contains(t, out, "content")
		assert.LessOrEqual(t, lg.Height(out), 30)
		assert.LessOrEqual(t, lg.Width(out), 100)
	})

	t.Run("survives a terminal that has not reported its size", func(t *testing.T) {
		t.Parallel()
		g := router.GlobalContext{Theme: styles.NewTheme(true)}

		assert.NotPanics(t, func() {
			views.RenderCenteredLayout(g, "header", "content", "footer")
		})
	})
}
