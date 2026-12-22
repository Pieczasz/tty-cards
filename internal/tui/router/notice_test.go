package router

import (
	"testing"
	"time"

	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"

	tea "charm.land/bubbletea/v2"
	lg "charm.land/lipgloss/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func idleRouter(idleFor time.Duration) *Router {
	r := New(GlobalContext{Width: 80, Height: 24})
	r.Register(RouteHome, func(GlobalContext, Payload) tea.Model { return MockModel{} })
	r.Goto(RouteHome, Payload{})
	r.lastActivity = time.Now().Add(-idleFor)
	return r
}

func TestRouter_AnIdleSessionSaysWhyBeforeItEnds(t *testing.T) {
	t.Parallel()
	r := idleRouter(6*time.Minute + 10*time.Second)

	_, cmd := r.Update(tickMsg(time.Now()))
	require.NotNil(t, cmd)
	assert.False(t, isQuit(cmd), "the notice has to be on screen before the session ends")
	out := tuitest.StripANSI(r.View().Content)
	assert.Contains(t, out, "Closed after 6 minutes without input.")
	assert.NotContains(t, out, "mock", "the notice replaces the view")

	_, cmd = r.Update(farewellDoneMsg{})
	assert.True(t, isQuit(cmd), "the pause over, the session ends")
}

func TestRouter_AFarewellIgnoresInputButQuit(t *testing.T) {
	t.Parallel()
	var last tea.Msg
	r := New(GlobalContext{})
	r.Register("recording", func(GlobalContext, Payload) tea.Model { return recordingModel{last: &last} })
	r.Goto("recording", Payload{})
	r.Update(Farewell("Your account has been deleted. Goodbye.")())

	for _, msg := range []tea.Msg{tuitest.Key("enter"), tickMsg(time.Now()), ChangeViewMsg{ViewName: RouteHome}} {
		_, cmd := r.Update(msg)
		assert.Nil(t, cmd, "%T acted during the farewell", msg)
	}
	assert.Nil(t, last, "the view behind the farewell heard nothing")
	_, cmd := r.Update(tuitest.Key("ctrl+c"))
	assert.True(t, isQuit(cmd), "ctrl+c still quits at once")
}

func TestRouter_AFarewellFitsTheTerminal(t *testing.T) {
	t.Parallel()
	const notice = "Your account has been deleted. Goodbye."
	for _, size := range tuitest.FitSizes {
		t.Run(size.Name, func(t *testing.T) {
			t.Parallel()
			r := New(GlobalContext{Theme: styles.NewTheme(true)})
			r.Update(Farewell(notice)())
			r.Update(tea.WindowSizeMsg{Width: size.Width, Height: size.Height})

			out := r.View().Content

			assert.Contains(t, tuitest.StripANSI(out), notice)
			assert.LessOrEqual(t, lg.Width(out), size.Width, "wider than the terminal")
			assert.LessOrEqual(t, lg.Height(out), size.Height, "taller than the terminal")
		})
	}
}

func TestNavigateHomeWithNotice_CarriesTheNotice(t *testing.T) {
	t.Parallel()
	change, ok := NavigateHomeWithNotice("You missed three turns in a row and lost your seat.")().(ChangeViewMsg)
	require.True(t, ok)
	assert.Equal(t, RouteHome, change.ViewName)
	assert.Equal(t, "You missed three turns in a row and lost your seat.", change.Payload.Notice)
}
