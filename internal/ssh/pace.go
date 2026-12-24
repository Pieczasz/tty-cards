package ssh

import (
	"time"

	tea "charm.land/bubbletea/v2"
)

const (
	frameInterval = time.Second / sessionFPS
	// A move is two messages, the key and then the table's event: the key alone changes nothing and must not hold the event back.
	unpacedViewsPerSecond = 10
	unpacedViewBurst      = 4
)

type redrawMsg struct{}

// Bubble Tea asks for a view after every message but draws once a frame: a burst is shown by one view, of the state it ended in.
type pacedModel struct {
	tea.Model
	shown           tea.View
	built           time.Time
	unpaced         tokenBucket
	stale           bool
	held            bool
	redrawScheduled bool
}

func paced(m tea.Model) *pacedModel {
	return &pacedModel{Model: m, unpaced: newTokenBucket(unpacedViewsPerSecond, unpacedViewBurst)}
}

func (m *pacedModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, redraw := msg.(redrawMsg); redraw {
		m.redrawScheduled, m.held = false, !m.stale
		return m, nil
	}
	inner, cmd := m.Model.Update(msg)
	m.Model, m.stale = inner, true

	wait := time.Until(m.built.Add(frameInterval))
	m.held = wait > 0 && !m.takeUnpacedResize(msg)
	if !m.held || m.redrawScheduled {
		return m, cmd
	}
	m.redrawScheduled = true
	return m, tea.Batch(cmd, tea.Tick(wait, func(time.Time) tea.Msg { return redrawMsg{} }))
}

// The renderer draws whatever view follows a resize, so an old one would be drawn at the wrong size.
func (m *pacedModel) takeUnpacedResize(msg tea.Msg) bool {
	_, resized := msg.(tea.WindowSizeMsg)
	return resized && m.unpaced.take(1, time.Now())
}

func (m *pacedModel) View() tea.View {
	if m.held {
		m.held = false
		return m.shown
	}
	started, before := time.Now(), m.shown.Content
	m.shown, m.stale = m.Model.View(), false
	if m.shown.Content != before || !m.unpaced.take(1, started) {
		m.built = started
	}
	return m.shown
}
