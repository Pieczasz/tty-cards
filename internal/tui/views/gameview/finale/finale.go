// Package finale is the match-ending animation: the winner's moment, the podium and the table, then a still results frame.
package finale

import (
	"sync/atomic"
	"time"

	"github.com/Pieczasz/tty-cards/internal/tui/components"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"

	tea "charm.land/bubbletea/v2"
)

type ContinueMsg struct{}

type frameMsg struct {
	id uint64
}

// A key this soon after the finale, or a result, comes up was meant for what was there before.
const CarryOverGuard = 400 * time.Millisecond

var instances atomic.Uint64

type Model struct {
	id      uint64
	outcome outcome
	theme   *styles.Theme
	pens    pens
	sparks  []spark
	flakes  []flake
	scene   scene
	frame   int
	width   int
	height  int
}

func New(m Match, theme *styles.Theme, width, height int) Model {
	md := Model{id: instances.Add(1), outcome: newOutcome(m)}.rethemed(theme).resized(width, height)
	md.sparks = newSparks(m.Seed, m.Flavour.Glyphs, len(md.pens.particles))
	md.flakes = newFlakes(m.Seed, m.Flavour.Glyphs, len(md.pens.particles))
	return md
}

func (m Model) rethemed(theme *styles.Theme) Model {
	m.theme = styles.Or(theme)
	m.pens = newPens(m.theme, m.outcome.Flavour)
	return m
}

func (m Model) resized(width, height int) Model {
	m.width, m.height = width, height
	if m.fits() {
		m.scene = newScene(m.outcome, width, height)
	}
	return m
}

func (m Model) fits() bool {
	return m.width >= styles.MinWidth && m.height >= styles.MinHeight
}

func (m Model) Init() tea.Cmd {
	return m.tick()
}

func (m Model) tick() tea.Cmd {
	id := m.id
	return tea.Tick(frameInterval, func(time.Time) tea.Msg { return frameMsg{id: id} })
}

func (m Model) Done() bool {
	return m.frame >= lastFrame
}

func (m Model) elapsed() time.Duration {
	return time.Duration(m.frame) * frameInterval
}

func (m Model) Update(msg tea.Msg) (Model, tea.Cmd, bool) {
	switch msg := msg.(type) {
	case frameMsg:
		return m.advance(msg)
	case tea.KeyPressMsg:
		return m.press(msg.String())
	case tea.WindowSizeMsg:
		m = m.resized(msg.Width, msg.Height)
	case tea.BackgroundColorMsg:
		m = m.rethemed(styles.NewTheme(msg.IsDark()))
	}
	return m, nil, false
}

func (m Model) advance(msg frameMsg) (Model, tea.Cmd, bool) {
	if msg.id != m.id || m.Done() {
		return m, nil, true
	}
	m.frame++
	if m.Done() {
		return m, nil, true
	}
	return m, m.tick(), true
}

func (m Model) press(key string) (Model, tea.Cmd, bool) {
	switch {
	case key == components.KeyQuit:
		return m, tea.Quit, true
	case m.Done() && leaving(key):
		return m, func() tea.Msg { return ContinueMsg{} }, true
	case m.skippable():
		m.frame = lastFrame
	}
	return m, nil, true
}

func (m Model) skippable() bool {
	return m.elapsed() >= CarryOverGuard
}

func leaving(key string) bool {
	return key == components.KeyEnter || key == components.KeyEsc
}

func (m Model) View() string {
	if !m.fits() {
		return ""
	}
	st := stage{Model: m, canvas: newCanvas(m.width, m.height), now: m.elapsed()}
	return st.render()
}
