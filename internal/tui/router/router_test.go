package router

import (
	"log/slog"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"
)

type MockModel struct {
	handledMsg tea.Msg
}

func (m MockModel) Init() tea.Cmd { return nil }
func (m MockModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.handledMsg = msg
	return m, nil
}
func (m MockModel) View() tea.View { return tea.NewView("mock") }

func TestRouter_RegistrationAndRouting(t *testing.T) {
	t.Parallel()
	r := New(GlobalContext{})

	r.Register("mock", func(GlobalContext, Payload) tea.Model {
		return MockModel{}
	})

	cmd := r.Goto("mock", Payload{})
	assert.Nil(t, cmd)
	assert.NotNil(t, r.active)
	assert.Equal(t, Route("mock"), r.activeKey)
}

//nolint:paralleltest // swaps the slog default
func TestRouter_AnUnknownRouteIsLoggedAndKeepsTheView(t *testing.T) {
	var logs strings.Builder
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	r := New(GlobalContext{})
	r.Register("mock", func(GlobalContext, Payload) tea.Model { return MockModel{} })
	r.Goto("mock", Payload{})
	require.Empty(t, logs.String())

	assert.Nil(t, r.Goto("game_gone", Payload{}))

	assert.Equal(t, Route("mock"), r.activeKey)
	assert.Contains(t, logs.String(), "level=ERROR")
	assert.Contains(t, logs.String(), "route=game_gone")
}

func TestRouter_UpdatePropagation(t *testing.T) {
	t.Parallel()
	r := New(GlobalContext{})

	r.Register("mock", func(GlobalContext, Payload) tea.Model {
		return MockModel{}
	})

	r.Goto("mock", Payload{})

	keyMsg := tuitest.Key("a")
	newModel, _ := r.Update(keyMsg)

	assert.Equal(t, keyMsg, newModel.(*Router).active.(MockModel).handledMsg)
}

func TestRouter_WindowSize(t *testing.T) {
	t.Parallel()
	r := New(GlobalContext{})

	sizeMsg := tea.WindowSizeMsg{Width: 100, Height: 200}
	newModel, _ := r.Update(sizeMsg)

	assert.Equal(t, 100, newModel.(*Router).Global.Width)
	assert.Equal(t, 200, newModel.(*Router).Global.Height)
}

func TestRouter_UpdatePlayerStoresAndForwards(t *testing.T) {
	t.Parallel()
	r := New(GlobalContext{})
	var built []*game.Player
	recordPlayer := func(g GlobalContext, _ Payload) tea.Model {
		built = append(built, g.Player)
		return MockModel{}
	}
	r.Register("mock", recordPlayer)
	r.Register("next", recordPlayer)
	r.Goto("mock", Payload{})
	p := &game.Player{ID: "p1", Ratings: map[string]uint32{"poker": 1516}}

	msg := UpdatePlayer(p)()
	r.Update(msg)
	assert.Equal(t, msg, r.active.(MockModel).handledMsg, "the view on screen never heard")
	r.Goto("next", Payload{})

	assert.Same(t, p, r.Global.Player)
	assert.Equal(t, []*game.Player{nil, p}, built)
}

func TestRouter_ChangeViewMsg(t *testing.T) {
	t.Parallel()
	r := New(GlobalContext{})
	r.Register("mock", func(GlobalContext, Payload) tea.Model {
		return MockModel{}
	})

	msg := ChangeViewMsg{ViewName: "mock"}
	r.Update(msg)

	assert.Equal(t, Route("mock"), r.activeKey)
}

type closableModel struct {
	closed *int
}

func (m closableModel) Init() tea.Cmd                       { return nil }
func (m closableModel) Update(tea.Msg) (tea.Model, tea.Cmd) { return m, nil }
func (m closableModel) View() tea.View                      { return tea.NewView("closable") }
func (m closableModel) Close()                              { *m.closed++ }

func TestRouter_ReleasesOutgoingView(t *testing.T) {
	t.Parallel()
	var closed int
	r := New(GlobalContext{})
	r.Register("first", func(GlobalContext, Payload) tea.Model { return closableModel{closed: &closed} })
	r.Register("second", func(GlobalContext, Payload) tea.Model { return MockModel{} })

	r.Goto("first", Payload{})
	assert.Zero(t, closed)

	r.Goto("second", Payload{})
	assert.Equal(t, 1, closed)

	r.Close()
	assert.Equal(t, 1, closed)
}

func TestRouter_CloseReleasesActiveView(t *testing.T) {
	t.Parallel()
	var closed int
	r := New(GlobalContext{})
	r.Register("first", func(GlobalContext, Payload) tea.Model { return closableModel{closed: &closed} })
	r.Goto("first", Payload{})

	r.Close()
	assert.Equal(t, 1, closed, "session teardown releases the active view")

	r.Close()
	assert.Equal(t, 1, closed, "Close is idempotent")
}

func TestRouter_UnknownRouteKeepsActiveView(t *testing.T) {
	t.Parallel()
	var closed int
	r := New(GlobalContext{})
	r.Register("first", func(GlobalContext, Payload) tea.Model { return closableModel{closed: &closed} })
	r.Goto("first", Payload{})

	assert.Nil(t, r.Goto("nope", Payload{}))
	assert.Zero(t, closed)
}

func TestNavigate_RoutesThroughTheRouter(t *testing.T) {
	t.Parallel()
	table := &lobby.Lobby{}
	seat := game.Bind(&game.Engine{}, "7")

	tests := []struct {
		name  string
		cmd   tea.Cmd
		route Route
		want  Payload
	}{
		{name: "no payload", cmd: Navigate(RouteHome), route: RouteHome},
		{name: "a lobby", cmd: NavigateToLobby(table), route: RouteLobby, want: Payload{Lobby: table}},
		{name: "a seat", cmd: NavigateToGame("uno", seat), route: GameRoute("uno"), want: Payload{Table: seat}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var got Payload
			r := New(GlobalContext{})
			r.Register(tt.route, func(_ GlobalContext, p Payload) tea.Model { got = p; return MockModel{} })

			msg := tt.cmd()

			assert.Equal(t, ChangeViewMsg{ViewName: tt.route, Payload: tt.want}, msg)
			r.Update(msg)
			assert.Equal(t, tt.route, r.activeKey)
			assert.Equal(t, tt.want, got)
		})
	}
}

type lifecycleCounts struct{ built, initialized, closed int }

type lifecycleModel struct{ counts *lifecycleCounts }

func (m lifecycleModel) Init() tea.Cmd {
	m.counts.initialized++
	return func() tea.Msg { return nil }
}
func (m lifecycleModel) Update(tea.Msg) (tea.Model, tea.Cmd) { return m, nil }
func (m lifecycleModel) View() tea.View                      { return tea.NewView("lifecycle") }
func (m lifecycleModel) Close()                              { m.counts.closed++ }

func countingFactory(counts *lifecycleCounts) ViewFactory {
	return func(GlobalContext, Payload) tea.Model {
		counts.built++
		return lifecycleModel{counts: counts}
	}
}

func TestRouter_GotoTheRouteAlreadyShowingBuildsNothing(t *testing.T) {
	t.Parallel()
	var profile lifecycleCounts
	r := New(GlobalContext{})
	r.Register(RouteProfile, countingFactory(&profile))

	require.NotNil(t, r.Goto(RouteProfile, Payload{}))
	for range 1000 {
		assert.Nil(t, r.Goto(RouteProfile, Payload{}))
		_, cmd := r.Update(ChangeViewMsg{ViewName: RouteProfile})
		assert.Nil(t, cmd)
	}

	assert.Equal(t, lifecycleCounts{built: 1, initialized: 1}, profile)
}

func TestRouter_GotoTheActiveRouteWithAnotherPayloadRebuilds(t *testing.T) {
	t.Parallel()
	var lobbies lifecycleCounts
	r := New(GlobalContext{})
	r.Register(RouteLobby, countingFactory(&lobbies))
	first, second := &lobby.Lobby{}, &lobby.Lobby{}

	r.Goto(RouteLobby, Payload{Lobby: first})
	r.Goto(RouteLobby, Payload{Lobby: first})
	assert.Equal(t, lifecycleCounts{built: 1, initialized: 1}, lobbies)

	r.Goto(RouteLobby, Payload{Lobby: second})
	assert.Equal(t, lifecycleCounts{built: 2, initialized: 2, closed: 1}, lobbies)
}

func TestRouter_GotoAfterCloseBuildsTheRouteAgain(t *testing.T) {
	t.Parallel()
	var home lifecycleCounts
	r := New(GlobalContext{})
	r.Register(RouteHome, countingFactory(&home))

	r.Goto(RouteHome, Payload{})
	r.Close()
	r.Goto(RouteHome, Payload{})

	assert.Equal(t, lifecycleCounts{built: 2, initialized: 2, closed: 1}, home)
}

func TestRouter_ARedirectedRouteIsShownUnderItsDestination(t *testing.T) {
	t.Parallel()
	var home, waitingRoom lifecycleCounts
	table := &lobby.Lobby{}
	seated := true
	r := New(GlobalContext{})
	r.Register(RouteHome, countingFactory(&home))
	r.Register(RouteLobby, countingFactory(&waitingRoom))
	r.RedirectWith(func(_ GlobalContext, to Route, p Payload) (Route, Payload) {
		if seated && to == RouteHome {
			return RouteLobby, Payload{Lobby: table}
		}
		return to, p
	})

	r.Goto(RouteHome, Payload{})
	r.Goto(RouteHome, Payload{})
	assert.Equal(t, RouteLobby, r.activeKey)
	assert.Equal(t, lifecycleCounts{built: 1, initialized: 1}, waitingRoom)
	assert.Zero(t, home.built)

	seated = false
	r.Goto(RouteHome, Payload{})
	assert.Equal(t, RouteHome, r.activeKey, "the view that left its lobby has to reach home")
	assert.Equal(t, 1, waitingRoom.closed)
	assert.Equal(t, 1, home.built)
}
