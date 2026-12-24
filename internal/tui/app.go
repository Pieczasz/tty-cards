// Package tui builds a session's Bubble Tea program: the router with every view registered.
package tui

import (
	"context"

	"github.com/Pieczasz/tty-cards/internal/catalog"
	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/views"
	"github.com/Pieczasz/tty-cards/internal/tui/views/home"
	"github.com/Pieczasz/tty-cards/internal/tui/views/leaderboard"
	"github.com/Pieczasz/tty-cards/internal/tui/views/lobbyview"
	"github.com/Pieczasz/tty-cards/internal/tui/views/profile"

	tea "charm.land/bubbletea/v2"
)

type Deps struct {
	SessionCtx   context.Context
	Player       *game.Player
	Profiles     db.Profiles
	Leaderboard  db.Leaderboard
	LobbyManager *lobby.Manager
	Games        []catalog.Entry
}

func New(deps Deps) *router.Router {
	global := router.GlobalContext{
		Player:       deps.Player,
		LobbyManager: deps.LobbyManager,
		Games:        catalog.Modules(deps.Games),
		SessionCtx:   deps.SessionCtx,
		Loads:        router.NewLoadQueue(),
	}

	r := router.New(global)
	menus := menuViews(deps)
	r.RedirectWith(keepSeatedPlayerAtTheirLobby(menus))
	for route, build := range menus {
		r.Register(route, func(g router.GlobalContext, _ router.Payload) tea.Model { return build(g) })
	}
	r.Register(router.RouteHome, func(g router.GlobalContext, p router.Payload) tea.Model {
		return home.WithNotice(g, p.Notice)
	})
	r.Register(router.RouteLobby, func(g router.GlobalContext, p router.Payload) tea.Model {
		if p.Lobby == nil {
			return home.New(g)
		}
		return lobbyview.New(g, p.Lobby)
	})
	registerGameViews(r, deps.Games)
	return r
}

type menuView func(router.GlobalContext) tea.Model

func menuViews(deps Deps) map[router.Route]menuView {
	return map[router.Route]menuView{
		router.RouteHome:        home.New,
		router.RouteProfile:     func(g router.GlobalContext) tea.Model { return profile.New(g, deps.Profiles) },
		router.RouteLeaderboard: func(g router.GlobalContext) tea.Model { return leaderboard.New(g, deps.Leaderboard) },
		router.RouteLobbyCreate: lobbyview.NewCreate,
		router.RouteLobbyJoin:   lobbyview.NewJoin,
	}
}

// A menu keeps the seat but hears nothing from the lobby, so a seated player left on one never sees the game start.
func keepSeatedPlayerAtTheirLobby(menus map[router.Route]menuView) router.Redirect {
	return func(g router.GlobalContext, to router.Route, p router.Payload) (router.Route, router.Payload) {
		// A notice reports a removal, whose seat is already gone or about to be.
		if _, isMenu := menus[to]; !isMenu || p.Notice != "" {
			return to, p
		}
		if l := g.LobbyManager.FindLobbyByPlayer(g.Player); l != nil {
			return router.RouteLobby, router.Payload{Lobby: l}
		}
		return to, p
	}
}

func ResumeSeat(r *router.Router) {
	r.Global.LobbyManager.ResumePlayer(r.Global.RequestContext(), r.Global.Player)
}

func registerGameViews(r *router.Router, games []catalog.Entry) {
	for _, e := range games {
		r.Register(router.GameRoute(e.Slug), func(g router.GlobalContext, p router.Payload) tea.Model {
			if p.Table == nil || p.Table.PlayerID() != views.SessionPlayerID(g) {
				return home.New(g)
			}
			return e.View(g, p.Table, e.Slug)
		})
	}
}
