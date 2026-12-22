package router

import (
	"fmt"
	"time"

	"github.com/Pieczasz/tty-cards/internal/tui/styles"

	tea "charm.land/bubbletea/v2"
	lg "charm.land/lipgloss/v2"
)

const farewellPause = 2 * time.Second

func NavigateHomeWithNotice(notice string) tea.Cmd {
	return navigate(RouteHome, Payload{Notice: notice})
}

type farewellMsg struct{ notice string }

type farewellDoneMsg struct{}

func Farewell(notice string) tea.Cmd {
	return func() tea.Msg { return farewellMsg{notice: notice} }
}

func (r *Router) sayFarewell(notice string) tea.Cmd {
	r.farewell = notice
	return tea.Tick(farewellPause, func(time.Time) tea.Msg { return farewellDoneMsg{} })
}

func idleFarewell(idleFor time.Duration) string {
	return fmt.Sprintf("Closed after %d minutes without input.", int(idleFor.Minutes()))
}

func (r *Router) updateFarewell(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case farewellDoneMsg:
		return tea.Quit
	case tea.KeyPressMsg:
		return quitOnly(msg)
	}
	r.Global.Apply(msg)
	return nil
}

func (r *Router) farewellView() string {
	g := r.Global
	theme := g.Palette()
	width := styles.InnerWidth(g.Width)
	if r.tooSmallToShowItsView() || width <= 0 {
		return theme.Accented.Render(r.farewell)
	}
	notice := theme.Accented.Render(lg.Wrap(r.farewell, width, ""))
	return styles.Place(g.Width, g.Height, lg.Center, lg.Center,
		theme.RenderMainLayout(g.Width, g.Height, "", notice, ""))
}
