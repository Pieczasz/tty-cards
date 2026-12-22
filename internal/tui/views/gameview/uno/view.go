package uno

import (
	"github.com/Pieczasz/tty-cards/internal/deck"
	logic "github.com/Pieczasz/tty-cards/internal/game/uno"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"

	tea "charm.land/bubbletea/v2"
	lg "charm.land/lipgloss/v2"
)

func (m *model) View() tea.View {
	return m.RenderTable(m.renderCenterTable())
}

func (m *model) renderCenterTable() string {
	return styles.JoinVertical(lg.Center,
		m.RenderPiles(m.shownDiscard()),
		m.renderCurrentColorIndicator(),
		m.renderDirectionIndicator(),
	)
}

func (m *model) shownDiscard() deck.Card {
	top := m.Base.TopDiscard
	if logic.IsWild(top) && deck.IsSuit(m.currentColor) {
		top.Suit = m.currentColor
	}
	return top
}

func (m *model) renderCurrentColorIndicator() string {
	c, ok := colorPicker.Lookup(m.currentColor)
	if !ok {
		return ""
	}
	return m.Global.Palette().Muted.Render("Color: ") +
		lg.NewStyle().Bold(true).Foreground(c.Tone(m.Global.Palette())).Render(c.Label)
}

func (m *model) renderDirectionIndicator() string {
	dir := "⟳ Clockwise"
	if m.direction == logic.Counterclockwise {
		dir = "⟲ Counterclockwise"
	}
	return m.Global.Palette().Dim.Render(dir)
}
