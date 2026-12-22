// Package router is the session's root model: it swaps the active view and drops idle sessions.
package router

import (
	"context"
	"maps"
	"slices"
	"time"

	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/tui/components"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"

	tea "charm.land/bubbletea/v2"
)

type Route string

const (
	RouteHome        Route = "home"
	RouteProfile     Route = "profile"
	RouteLeaderboard Route = "leaderboard"
	RouteLobby       Route = "lobby"
	RouteLobbyCreate Route = "lobby_create"
	RouteLobbyJoin   Route = "lobby_join"
)

const routeGamePrefix = "game_"

func GameRoute(slug string) Route {
	return Route(routeGamePrefix + slug)
}

type Payload struct {
	Lobby  *lobby.Lobby
	Table  *game.BoundEngine
	Notice string
}

type ViewFactory func(g GlobalContext, p Payload) tea.Model

type ChangeViewMsg struct {
	ViewName Route
	Payload  Payload
}

func Navigate(route Route) tea.Cmd {
	return navigate(route, Payload{})
}

func NavigateToLobby(l *lobby.Lobby) tea.Cmd {
	return navigate(RouteLobby, Payload{Lobby: l})
}

func NavigateToGame(slug string, table *game.BoundEngine) tea.Cmd {
	return navigate(GameRoute(slug), Payload{Table: table})
}

func navigate(route Route, p Payload) tea.Cmd {
	return func() tea.Msg { return ChangeViewMsg{ViewName: route, Payload: p} }
}

type PlayerUpdatedMsg struct{ Player *game.Player }

func UpdatePlayer(p *game.Player) tea.Cmd {
	return func() tea.Msg { return PlayerUpdatedMsg{Player: p} }
}

type GlobalContext struct {
	Player       *game.Player
	Profiles     db.Profiles
	Leaderboard  db.Leaderboard
	LobbyManager *lobby.Manager
	Games        []game.Module
	// SessionCtx outlives the session: it ends with the SSH connection, which sibling channels share.
	SessionCtx context.Context
	Width      int
	Height     int
	Loads      *LoadQueue
	Theme      *styles.Theme
}

func (g *GlobalContext) Palette() *styles.Theme {
	return styles.Or(g.Theme)
}

func (g *GlobalContext) Apply(msg tea.Msg) bool {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		g.Width = msg.Width
		g.Height = msg.Height
	case tea.BackgroundColorMsg:
		g.Theme = styles.NewTheme(msg.IsDark())
	case PlayerUpdatedMsg:
		g.Player = msg.Player
	default:
		return false
	}
	return true
}

func (g *GlobalContext) RequestContext() context.Context {
	if g.SessionCtx != nil {
		return g.SessionCtx
	}
	return context.Background()
}

const (
	idleCheckInterval = 10 * time.Second
	idleTimeout       = 5 * time.Minute
)

type tickMsg time.Time

func tick() tea.Cmd {
	return tea.Tick(idleCheckInterval, func(t time.Time) tea.Msg {
		return tickMsg(t)
	})
}

type Router struct {
	Global        GlobalContext
	views         map[Route]ViewFactory
	redirect      Redirect
	active        tea.Model
	activeKey     Route
	activePayload Payload
	lastActivity  time.Time
	farewell      string
}

type Redirect func(g GlobalContext, to Route, p Payload) (Route, Payload)

func (r *Router) RedirectWith(redirect Redirect) {
	r.redirect = redirect
}

func (r *Router) destination(to Route, p Payload) (Route, Payload) {
	if r.redirect == nil {
		return to, p
	}
	return r.redirect(r.Global, to, p)
}

func (r *Router) showing(name Route, p Payload) bool {
	return r.active != nil && r.activeKey == name && r.activePayload == p
}

func New(global GlobalContext) *Router {
	return &Router{
		Global:       global,
		views:        make(map[Route]ViewFactory),
		lastActivity: time.Now(),
	}
}

func (r *Router) Register(name Route, factory ViewFactory) {
	r.views[name] = factory
}

func (r *Router) Routes() []Route {
	return slices.Sorted(maps.Keys(r.views))
}

func (r *Router) HasRoute(name Route) bool {
	_, ok := r.views[name]
	return ok
}

type Closer interface {
	Close()
}

type IdleExempt interface {
	IdleExempt() bool
}

func (r *Router) activeIdleExempt() bool {
	e, ok := r.active.(IdleExempt)
	return ok && e.IdleExempt()
}

func (r *Router) closeActive() {
	if c, ok := r.active.(Closer); ok {
		c.Close()
	}
}

func (r *Router) Close() {
	r.closeActive()
	r.active = nil
	r.activeKey, r.activePayload = "", Payload{}
}

func (r *Router) Goto(name Route, p Payload) tea.Cmd {
	name, p = r.destination(name, p)
	factory, ok := r.views[name]
	if !ok || r.showing(name, p) {
		return nil
	}
	r.closeActive()
	r.active = factory(r.Global, p)
	r.activeKey, r.activePayload = name, p
	return r.active.Init()
}

func (r *Router) Init() tea.Cmd {
	return tea.Batch(tick(), tea.RequestBackgroundColor, r.Goto(RouteHome, Payload{}))
}

func (r *Router) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if r.farewell != "" {
		cmd := r.updateFarewell(msg)
		return r, cmd
	}
	switch msg := msg.(type) {
	case tea.KeyPressMsg, tea.MouseMsg:
		r.lastActivity = time.Now()
		if r.tooSmallToShowItsView() {
			return r, quitOnly(msg)
		}
	case tickMsg:
		if r.activeIdleExempt() {
			r.lastActivity = time.Now()
		}
		if r.idledOut() {
			cmd := r.sayFarewell(idleFarewell(time.Since(r.lastActivity)))
			return r, cmd
		}
		return r, tea.Batch(tick(), r.forward(msg))
	case farewellMsg:
		cmd := r.sayFarewell(msg.notice)
		return r, cmd
	case ChangeViewMsg:
		cmd := r.Goto(msg.ViewName, msg.Payload)
		return r, cmd
	}
	r.Global.Apply(msg)
	cmd := r.forward(msg)
	return r, cmd
}

func (r *Router) tooSmallToShowItsView() bool {
	return styles.TooSmall(r.Global.Width, r.Global.Height)
}

func quitOnly(input tea.Msg) tea.Cmd {
	if key, ok := input.(tea.KeyPressMsg); ok && key.String() == components.KeyQuit {
		return tea.Quit
	}
	return nil
}

func (r *Router) idledOut() bool {
	return time.Since(r.lastActivity) > idleTimeout
}

func (r *Router) forward(msg tea.Msg) tea.Cmd {
	if r.active == nil {
		return nil
	}
	var cmd tea.Cmd
	r.active, cmd = r.active.Update(msg)
	return cmd
}

func (r *Router) View() tea.View {
	var v tea.View
	switch {
	case r.farewell != "":
		v = tea.NewView(r.farewellView())
	case r.tooSmallToShowItsView():
		v = tea.NewView(r.Global.Palette().RenderTooSmall(r.Global.Width, r.Global.Height))
	case r.active != nil:
		v = r.active.View()
	default:
		v = tea.NewView("No active view")
	}
	v.AltScreen = true
	return v
}
