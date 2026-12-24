package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"github.com/Pieczasz/tty-cards/internal/catalog"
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

var ownRoutes = []router.Route{
	router.RouteHome,
	router.RouteProfile,
	router.RouteLeaderboard,
	router.RouteLobby,
	router.RouteLobbyCreate,
	router.RouteLobbyJoin,
}

func opensAScreen(r *router.Router, route router.Route) bool {
	r.Close()
	defer r.Close()
	nothing := r.View().Content
	r.Goto(route, router.Payload{})
	return r.View().Content != nothing
}

func TestRegisterGameViews_EveryCatalogSlugResolves(t *testing.T) {
	t.Parallel()

	r := router.New(router.GlobalContext{})
	registerGameViews(r, catalog.Games)

	for _, e := range catalog.Games {
		assert.Truef(t, opensAScreen(r, router.GameRoute(e.Slug)),
			"%s (slug %q) has no registered route", e.Name, e.Slug)
	}
}

func sessionModel(t *testing.T) (*router.Router, *lobby.Manager, *db.User) {
	t.Helper()

	manager := lobby.NewManager(t.Context(), nil, catalog.NewRegistry(catalog.Games))
	user := &db.User{ID: testutil.UID(1), Username: "alice"}

	r := New(Deps{
		SessionCtx:   t.Context(),
		Player:       lobby.NewPlayer(user),
		LobbyManager: manager,
		Games:        catalog.Games,
	})
	r.Global.Width, r.Global.Height = 120, 50
	return r, manager, user
}

func TestNew_MenusOfferTheGamesItRoutes(t *testing.T) {
	t.Parallel()
	only := catalog.Games[1:2]

	r := New(Deps{Player: lobby.NewPlayer(&db.User{ID: testutil.UID(1)}), Games: only})

	require.Len(t, r.Global.Games, 1)
	assert.Equal(t, only[0].Slug, r.Global.Games[0].Slug)
	assert.True(t, opensAScreen(r, router.GameRoute(only[0].Slug)))
	assert.False(t, opensAScreen(r, router.GameRoute(catalog.Games[0].Slug)), "a game not handed in has no route")
}

func TestNew_KeepsTheSessionPlayerItIsGiven(t *testing.T) {
	t.Parallel()
	p := lobby.NewPlayer(&db.User{ID: testutil.UID(1), Username: "alice"})
	r := New(Deps{Player: p})

	assert.Same(t, p, r.Global.Player)
}

func TestModel_RegistersEveryRoute(t *testing.T) {
	t.Parallel()
	r, _, _ := sessionModel(t)

	for _, route := range ownRoutes {
		assert.Truef(t, opensAScreen(r, route), "%s is not registered", route)
	}
}

func TestModel_ASeatedPlayerIsBouncedBackToTheirLobby(t *testing.T) {
	t.Parallel()

	for _, route := range []router.Route{
		router.RouteHome,
		router.RouteLobbyCreate,
		router.RouteLobbyJoin,
		router.RouteProfile,
		router.RouteLeaderboard,
	} {
		t.Run(string(route), func(t *testing.T) {
			t.Parallel()
			r, manager, user := sessionModel(t)

			l, err := manager.CreateLobby(lobby.NewPlayer(user), lobby.WithCardGame(catalog.Games[0].Slug))
			require.NoError(t, err)
			t.Cleanup(func() { manager.LeaveLobby(lobby.NewPlayer(user)) })

			r.Goto(route, router.Payload{})
			t.Cleanup(r.Close)

			assert.Contains(t, r.View().Content, l.Code(), "the lobby view names the code; home does not")
		})
	}
}

func TestModel_ARemovalNoticeLandsOnHomeEvenBeforeTheSeatIsDropped(t *testing.T) {
	t.Parallel()
	const notice = "You missed three turns in a row and lost your seat."
	r, manager, user := sessionModel(t)
	l, err := manager.CreateLobby(lobby.NewPlayer(user), lobby.WithCardGame(catalog.Games[0].Slug))
	require.NoError(t, err)
	t.Cleanup(func() { manager.LeaveLobby(lobby.NewPlayer(user)) })
	t.Cleanup(r.Close)

	r.Update(router.NavigateHomeWithNotice(notice)())

	out := tuitest.StripANSI(r.View().Content)
	assert.Contains(t, out, notice)
	assert.NotContains(t, out, l.Code(), "the notice was swapped for the lobby it reports leaving")
}

func TestModel_AnUnseatedPlayerGetsTheOrdinaryScreens(t *testing.T) {
	t.Parallel()
	r, _, _ := sessionModel(t)
	t.Cleanup(r.Close)

	r.Goto(router.RouteHome, router.Payload{})
	assert.True(t, greets(r.View().Content, "alice"), "home greets the player by name")
}

func TestModel_AWrongPayloadFallsBackToHome(t *testing.T) {
	t.Parallel()

	e := catalog.Games[0]
	rules := e.Factory()
	engine := game.NewEngine(rules, testutil.Players(e.MinPlayers))
	require.NoError(t, engine.Start())
	t.Cleanup(engine.Close)

	for _, tc := range []struct {
		name    string
		route   router.Route
		payload router.Payload
	}{
		{name: "the lobby route without a lobby", route: router.RouteLobby},
		{name: "a game route without a seat", route: router.GameRoute(e.Slug)},
		{
			name:    "a game route with another player's seat",
			route:   router.GameRoute(e.Slug),
			payload: router.Payload{Table: game.Bind(engine, testutil.SeatID(2))},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r, _, _ := sessionModel(t)
			t.Cleanup(r.Close)

			r.Goto(tc.route, tc.payload)
			assert.True(t, greets(r.View().Content, "alice"), "home is what a bad payload falls back to")
		})
	}
}

// A synctest bubble, because the router's first commands include its idle tick.
func TestModel_AReconnectingPlayerResumesTheirSeat(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		manager := lobby.NewManager(t.Context(), nil, catalog.NewRegistry(catalog.Games))

		user := &db.User{ID: testutil.UID(1), Username: "alice"}
		host := lobby.NewPlayer(user)
		l, err := manager.CreateLobby(host,
			lobby.WithCardGame(catalog.Games[0].Slug),
			lobby.WithMaxPlayers(2),
		)
		require.NoError(t, err)

		guest := &game.Player{ID: testutil.SeatID(2), UserID: testutil.UID(2), Name: "bob"}
		_, err = manager.JoinLobbyByCode(t.Context(), l.Code(), guest)
		require.NoError(t, err)
		require.NoError(t, manager.ToggleReady(host))
		require.NoError(t, manager.ToggleReady(guest))
		require.NotNil(t, l.Seat(host.ID), "the match has to be under way for the seat to survive")
		t.Cleanup(l.ActiveGame().Close)

		manager.DisconnectPlayer(t.Context(), host)

		r := New(Deps{
			SessionCtx:   t.Context(),
			Player:       lobby.NewPlayer(user),
			LobbyManager: manager,
			Games:        catalog.Games,
		})
		r.Global.Width, r.Global.Height = 120, 50
		ResumeSeat(r)
		t.Cleanup(r.Close)

		change := navigationIn(t, r.Init())
		assert.Equal(t, router.GameRoute(catalog.Games[0].Slug), change.ViewName)
		require.NotNil(t, change.Payload.Table)
		assert.Equal(t, host.ID, change.Payload.Table.PlayerID(), "the seat is this session's and nobody else's")

		r.Update(change)
		out := r.View().Content
		assert.NotContains(t, out, l.Code(), "the session is back at the table, not the roster")
		assert.Contains(t, out, "bob", "the table shows the opponent")
	})
}

func navigationIn(t *testing.T, cmd tea.Cmd) router.ChangeViewMsg {
	t.Helper()
	var found []router.ChangeViewMsg
	var walk func(tea.Cmd)
	walk = func(c tea.Cmd) {
		if c == nil {
			return
		}
		switch msg := c().(type) {
		case tea.BatchMsg:
			for _, inner := range msg {
				walk(inner)
			}
		case router.ChangeViewMsg:
			found = append(found, msg)
		}
	}
	walk(cmd)
	require.Len(t, found, 1)
	return found[0]
}

func TestModel_EveryRouteRendersInsideTheTerminal(t *testing.T) {
	t.Parallel()

	routes := slices.Clone(ownRoutes)
	for _, e := range catalog.Games {
		routes = append(routes, router.GameRoute(e.Slug))
	}

	for _, size := range tuitest.FitSizes {
		for _, route := range routes {
			t.Run(fmt.Sprintf("%dx%d_%s", size.Width, size.Height, route), func(t *testing.T) {
				t.Parallel()
				r, _, _ := sessionModel(t)
				r.Global.Width, r.Global.Height = size.Width, size.Height

				r.Goto(route, router.Payload{})
				t.Cleanup(r.Close)

				out := r.View().Content
				assert.NotEmpty(t, out)
				assert.LessOrEqual(t, lg.Width(out), size.Width)
				assert.LessOrEqual(t, lg.Height(out), size.Height)
			})
		}
	}
}

func TestModel_EveryCatalogGameBuildsItsViewFromAnEngine(t *testing.T) {
	t.Parallel()

	for _, e := range catalog.Games {
		t.Run(e.Slug, func(t *testing.T) {
			t.Parallel()

			rules := e.Factory()
			players := testutil.Players(e.MinPlayers)
			engine := game.NewEngine(rules, players)
			require.NoError(t, engine.Start())
			t.Cleanup(engine.Close)

			r, _, _ := sessionModel(t)
			r.Goto(router.GameRoute(e.Slug), router.Payload{Table: game.Bind(engine, views.SessionPlayerID(r.Global))})
			t.Cleanup(r.Close)

			out := r.View().Content
			assert.NotEmpty(t, out)
			assert.LessOrEqual(t, lg.Width(out), r.Global.Width)
			assert.LessOrEqual(t, lg.Height(out), r.Global.Height)
		})
	}
}

func greets(screen, name string) bool {
	plain := tuitest.StripANSI(screen)
	for row := range strings.Lines(styles.RenderFigureUncached(name, 200, 20)) {
		if row = strings.TrimRight(row, " \n"); strings.TrimSpace(row) != "" && !strings.Contains(plain, row) {
			return false
		}
	}
	return true
}
