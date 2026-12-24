package router

import (
	"image/color"
	"reflect"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type recordingModel struct{ last *tea.Msg }

func (m recordingModel) Init() tea.Cmd { return nil }
func (m recordingModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	*m.last = msg
	return m, nil
}
func (m recordingModel) View() tea.View { return tea.NewView("recording") }

// Compared, never run: the other branch returns the ten-second tick, and running it would stall the test.
func isQuit(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	return reflect.ValueOf(cmd).Pointer() == reflect.ValueOf(tea.Quit).Pointer()
}

func TestGameRoute(t *testing.T) {
	t.Parallel()

	assert.Equal(t, Route("game_poker"), GameRoute("poker"))
	assert.Equal(t, Route(routeGamePrefix), GameRoute(""))
	assert.Greater(t, len(GameRoute("uno")), len(routeGamePrefix), "a slug contributes to its route")
}

func TestGlobalContext_RequestContext(t *testing.T) {
	t.Parallel()

	fallback := (&GlobalContext{}).RequestContext()
	require.NotNil(t, fallback, "an unset session context falls back to Background rather than nil")
	assert.Nil(t, fallback.Done(), "and the fallback is never cancelled")

	ctx := t.Context()
	assert.Equal(t, ctx, (&GlobalContext{SessionCtx: ctx}).RequestContext(),
		"the session context is what carries the disconnect")
}

func TestRouter_IdleEndsTheSession(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		route    Route
		idleFor  time.Duration
		keyPress bool
		exempt   *bool
		wantEnd  bool
	}{
		{name: "idle at a menu is dropped", route: RouteHome, idleFor: 6 * time.Minute, wantEnd: true},
		{name: "recently active at a menu stays", route: RouteHome, idleFor: time.Minute},
		{name: "just inside the threshold stays", route: RouteHome, idleFor: 5*time.Minute - 30*time.Second},
		{name: "idle at a live table is not dropped", route: GameRoute("poker"), idleFor: time.Hour, exempt: new(true)},
		{name: "idle at a finished table is dropped", route: GameRoute("poker"), idleFor: 6 * time.Minute,
			exempt: new(false), wantEnd: true},
		{name: "a game route alone exempts nothing", route: GameRoute("poker"), idleFor: 6 * time.Minute, wantEnd: true},
		{name: "a key press resets the clock", route: RouteHome, idleFor: time.Hour, keyPress: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			r := New(GlobalContext{})
			r.Register(tt.route, func(GlobalContext, Payload) tea.Model {
				if tt.exempt != nil {
					return &exemptModel{exempt: *tt.exempt}
				}
				return MockModel{}
			})
			r.Goto(tt.route, Payload{})

			r.lastActivity = time.Now().Add(-tt.idleFor)
			if tt.keyPress {
				r.Update(tuitest.Key("a"))
			}

			_, cmd := r.Update(tickMsg(time.Now()))
			assert.False(t, isQuit(cmd), "the session says why before it ends")
			assert.Equal(t, tt.wantEnd, r.farewell != "")
			assert.NotNil(t, cmd, "a session that stays has to re-arm the tick, and one that ends has to time its notice")
		})
	}
}

type exemptModel struct {
	MockModel
	exempt bool
}

func (m *exemptModel) Update(tea.Msg) (tea.Model, tea.Cmd) { return m, nil }

func (m *exemptModel) IdleExempt() bool { return m.exempt }

func TestRouter_TimeSpentExemptIsNotIdleTimeAfterwards(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		watching := &exemptModel{exempt: true}
		r := New(GlobalContext{})
		r.Register(GameRoute("poker"), func(GlobalContext, Payload) tea.Model { return watching })
		r.Goto(GameRoute("poker"), Payload{})
		tickFor := func(d time.Duration) {
			for until := time.Now().Add(d); time.Now().Before(until); time.Sleep(10 * time.Second) {
				r.Update(tickMsg(time.Now()))
			}
		}

		tickFor(12 * time.Minute)
		watching.exempt = false
		tickFor(4 * time.Minute)
		assert.Empty(t, r.farewell, "watching a match to its end counted as idling")

		tickFor(2 * time.Minute)
		assert.NotEmpty(t, r.farewell)
	})
}

func TestRouter_MouseCountsAsActivity(t *testing.T) {
	t.Parallel()

	r := New(GlobalContext{})
	r.lastActivity = time.Now().Add(-time.Hour)
	r.Update(tea.MouseClickMsg{})

	_, cmd := r.Update(tickMsg(time.Now()))
	assert.False(t, isQuit(cmd), "the mouse is input like any other")
}

func TestTick_KeepsTheIdleCheckComing(t *testing.T) {
	t.Parallel()

	require.NotNil(t, tick(), "Init arms the first one")

	r := New(GlobalContext{})
	_, cmd := r.Update(tickMsg(time.Now()))
	assert.NotNil(t, cmd, "handling a tick arms the next one")
	assert.False(t, isQuit(cmd))
}

func TestRouter_TerminalMessagesUpdateGlobalAndFallThrough(t *testing.T) {
	t.Parallel()

	reseated := &game.Player{ID: "alice", Name: "alice"}
	tests := []struct {
		name   string
		msg    tea.Msg
		verify func(*testing.T, *Router)
	}{
		{
			name: "window size",
			msg:  tea.WindowSizeMsg{Width: 111, Height: 42},
			verify: func(t *testing.T, r *Router) {
				t.Helper()
				assert.Equal(t, 111, r.Global.Width)
				assert.Equal(t, 42, r.Global.Height)
			},
		},
		{
			name: "a light terminal re-themes the session",
			msg:  tea.BackgroundColorMsg{Color: color.White},
			verify: func(t *testing.T, r *Router) {
				t.Helper()
				assert.False(t, r.Global.Palette().Dark, "a white background is a light palette")
			},
		},
		{
			name: "and a dark one themes it back",
			msg:  tea.BackgroundColorMsg{Color: color.Black},
			verify: func(t *testing.T, r *Router) {
				t.Helper()
				assert.True(t, r.Global.Palette().Dark)
			},
		},
		{
			name: "a reseated player replaces the session's",
			msg:  PlayerUpdatedMsg{Player: reseated},
			verify: func(t *testing.T, r *Router) {
				t.Helper()
				assert.Same(t, reseated, r.Global.Player)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var last tea.Msg
			r := New(GlobalContext{})
			r.Register("mock", func(GlobalContext, Payload) tea.Model { return recordingModel{last: &last} })
			r.Goto("mock", Payload{})

			r.Update(tt.msg)

			tt.verify(t, r)
			assert.Equal(t, tt.msg, last, "the active view has its own copy to update")
		})
	}
}

func TestRouter_DefaultsToTheDarkPalette(t *testing.T) {
	t.Parallel()
	assert.True(t, New(GlobalContext{}).Global.Palette().Dark)
}

func TestRouter_ChangeViewMsgRoutes(t *testing.T) {
	t.Parallel()

	var last tea.Msg
	r := New(GlobalContext{})
	r.Register("first", func(GlobalContext, Payload) tea.Model { return recordingModel{last: &last} })
	r.Register("second", func(GlobalContext, Payload) tea.Model { return MockModel{} })
	r.Goto("first", Payload{})

	r.Update(ChangeViewMsg{ViewName: "second"})
	assert.Equal(t, Route("second"), r.activeKey)

	r.Update(ChangeViewMsg{ViewName: "nope"})
	assert.Equal(t, Route("second"), r.activeKey, "an unknown route leaves the player where they were")

	assert.Nil(t, last, "the outgoing view is not asked to handle its own replacement")
}

func TestRouter_View(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		w, h     int
		register bool
		contains string
	}{
		{name: "an undersized terminal gets the resize prompt", w: 40, h: 12, register: true, contains: "Terminal too small"},
		{name: "the prompt wins even with a view mounted", w: 20, h: 5, register: true, contains: "need"},
		{name: "a mounted view renders itself", w: 100, h: 40, register: true, contains: "mock"},
		{name: "nothing mounted says so rather than rendering blank", w: 100, h: 40, contains: "No active view"},
		{name: "an unknown size is not the resize prompt", w: 0, h: 0, register: true, contains: "mock"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			r := New(GlobalContext{Width: tt.w, Height: tt.h})
			if tt.register {
				r.Register("mock", func(GlobalContext, Payload) tea.Model { return MockModel{} })
				r.Goto("mock", Payload{})
			}

			v := r.View()
			assert.True(t, v.AltScreen, "the session owns the whole screen")
			assert.Contains(t, v.Content, tt.contains)
		})
	}
}

func TestRouter_KeysDoNotReachAHiddenView(t *testing.T) {
	t.Parallel()

	var last tea.Msg
	r := New(GlobalContext{})
	r.Register("recording", func(GlobalContext, Payload) tea.Model { return recordingModel{last: &last} })
	r.Goto("recording", Payload{})
	r.Update(tea.WindowSizeMsg{Width: 40, Height: 12})
	r.lastActivity = time.Now().Add(-time.Hour)

	for _, msg := range []tea.Msg{tuitest.Key("enter"), tea.MouseClickMsg{}} {
		_, cmd := r.Update(msg)
		assert.Nil(t, cmd)
		assert.IsType(t, tea.WindowSizeMsg{}, last, "%T reached the hidden view", msg)
	}
	_, cmd := r.Update(tickMsg(time.Now()))
	assert.False(t, isQuit(cmd), "input while too small is still activity")

	_, cmd = r.Update(tuitest.Key("ctrl+c"))
	assert.True(t, isQuit(cmd), "ctrl+c still quits")

	r.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	r.Update(tuitest.Key("enter"))
	assert.Equal(t, tuitest.Key("enter"), last, "keys reach the view again once it is drawn")
}

func TestRouter_CtrlCQuitsBeforeTheViewHearsIt(t *testing.T) {
	t.Parallel()
	var last tea.Msg
	r := New(GlobalContext{Width: 80, Height: 24})
	r.Register("recording", func(GlobalContext, Payload) tea.Model { return recordingModel{last: &last} })
	r.Goto("recording", Payload{})

	_, cmd := r.Update(tuitest.Key("ctrl+c"))

	assert.True(t, isQuit(cmd))
	assert.Nil(t, last, "no dialog, picker or finale gets to answer it")
}

func TestRouter_ViewUsesTheSessionTheme(t *testing.T) {
	t.Parallel()

	r := New(GlobalContext{Width: 40, Height: 12})
	r.Update(tea.BackgroundColorMsg{Color: color.White})

	assert.Equal(t, styles.NewTheme(false).RenderTooSmall(40, 12), r.View().Content)
}

type commandingModel struct{ cmd tea.Cmd }

func (m commandingModel) Init() tea.Cmd                       { return m.cmd }
func (m commandingModel) Update(tea.Msg) (tea.Model, tea.Cmd) { return m, m.cmd }
func (m commandingModel) View() tea.View                      { return tea.NewView("commanding") }

func TestRouter_CarriesTheViewsOwnCommands(t *testing.T) {
	t.Parallel()

	type ranMsg struct{}
	ran := func() tea.Msg { return ranMsg{} }

	r := New(GlobalContext{})
	r.Register(RouteHome, func(GlobalContext, Payload) tea.Model { return commandingModel{cmd: ran} })

	initCmd := r.Init()
	require.NotNil(t, initCmd, "the view's Init command is batched with the router's own")
	assert.IsType(t, tea.BatchMsg{}, initCmd(), "the tick, the background query and the view's command")

	_, cmd := r.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	require.NotNil(t, cmd, "a resize the view answers must not be swallowed")
	assert.Equal(t, ranMsg{}, cmd(), "one command needs no batch around it")
}
