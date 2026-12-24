// Package home is the landing screen every session starts on.
package home

import (
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/views"

	tea "charm.land/bubbletea/v2"
	lg "charm.land/lipgloss/v2"
)

type model struct {
	global router.GlobalContext
	notice string

	nameKey    nameBannerKey
	nameBanner string
}

type nameBannerKey struct {
	name          string
	width, height int
}

func New(global router.GlobalContext) tea.Model {
	return &model{global: global}
}

func WithNotice(global router.GlobalContext, notice string) tea.Model {
	return &model{global: global, notice: notice}
}

func (m *model) Init() tea.Cmd {
	return nil
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if cmd, handled := views.HandleCommonMsg(msg, &m.global); handled {
		return m, cmd
	}

	key, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}
	if key.String() == "q" {
		return m, tea.Quit
	}
	if route, ok := views.GlobalRoute(key.String()); ok {
		return m, router.Navigate(route)
	}
	return m, nil
}

func (m *model) View() tea.View {
	name := "Player"
	if p := m.global.Player; p != nil {
		name = p.Name
	}

	term, theme := m.global.Terminal, m.global.Palette()
	footer := views.HomeFooter(term)
	width := styles.InnerWidth(term.Width)
	notice := m.renderNotice(width)
	budget := styles.AvailableContentHeight(term.Width, term.Height, "", footer) - 2*styles.BlockGap - noticeRows(notice)
	title := styles.RenderFigureASCII("tty cards", width, budget-2)
	each := max((budget-lg.Height(title))/2, 1)

	hero := []string{
		theme.Title.Render(title),
		"",
		theme.Welcome.Render(styles.RenderFigureASCII("Welcome", width, each)),
		"",
		theme.Accented.Render(m.nameBannerFor(name, width, each)),
	}
	if notice != "" {
		hero = append(hero, "", notice)
	}
	return tea.NewView(views.RenderCenteredLayout(term, "", styles.JoinVertical(lg.Center, hero...), footer))
}

func (m *model) renderNotice(width int) string {
	if m.notice == "" {
		return ""
	}
	return m.global.Palette().WarningText.Render(lg.Wrap(m.notice, width, ""))
}

func noticeRows(notice string) int {
	if notice == "" {
		return 0
	}
	return lg.Height(notice) + 1
}

// A player chooses their name, so its banner stays out of the shared, uncapped figure cache.
func (m *model) nameBannerFor(name string, width, height int) string {
	key := nameBannerKey{name: name, width: width, height: height}
	if key != m.nameKey || m.nameBanner == "" {
		m.nameKey, m.nameBanner = key, styles.RenderFigureUncached(name, width, height)
	}
	return m.nameBanner
}
