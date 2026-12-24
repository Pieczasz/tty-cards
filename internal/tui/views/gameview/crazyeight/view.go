package crazyeight

import (
	"github.com/Pieczasz/tty-cards/internal/tui/styles"

	tea "charm.land/bubbletea/v2"
	lg "charm.land/lipgloss/v2"
)

func (m *model) View() tea.View {
	return m.RenderTable(m.renderCenterTable())
}

func (m *model) renderCenterTable() string {
	return styles.JoinVertical(lg.Center, m.RenderPiles(m.Base.TopDiscard), m.renderCurrentSuitIndicator())
}

func (m *model) renderCurrentSuitIndicator() string {
	c, ok := suitPicker.Lookup(m.currentSuit)
	if !ok {
		return ""
	}
	return m.Global.Palette().Muted.Render("Current Suit: ") +
		lg.NewStyle().Bold(true).Foreground(c.Tone(m.Global.Palette())).Render(c.Label)
}
