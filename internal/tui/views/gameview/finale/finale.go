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

// A key this soon after the start was meant for the table, not for the finale.
const carryOverGuard = 400 * time.Millisecond

var instances atomic.Uint64

type Model struct {
	id     uint64
	tb     table
	tl     timeline
	sparks []spark
	flakes []flake
	theme  *styles.Theme
	pens   pens
	scene  scene
	frame  int
	width  int
	height int
}

func New(m Match, theme *styles.Theme, width, height int) Model {
	tb := newTable(m)
	tl := newTimeline()
	md := Model{id: instances.Add(1), tb: tb, tl: tl}
	inks := len(tb.Inks(styles.Or(theme)))
	md.sparks = newSparks(tb.seed, tl.bursts, len(tb.Glyphs), inks)
	md.flakes = newFlakes(tb.seed, len(tb.Glyphs), inks)
	return md.rethemed(theme).resized(width, height)
}

func (m Model) rethemed(theme *styles.Theme) Model {
	m.theme = styles.Or(theme)
	m.pens = newPens(m.theme, m.tb.Flavour)
	return m
}

func (m Model) resized(width, height int) Model {
	m.width, m.height = max(width, 0), max(height, 0)
	m.scene = layout(m.tb, m.width, m.height)
	return m
}

func (m Model) Init() tea.Cmd {
	return m.tick()
}

func (m Model) tick() tea.Cmd {
	id := m.id
	return tea.Tick(frameInterval, func(time.Time) tea.Msg { return frameMsg{id: id} })
}

func (m Model) lastFrame() int {
	return m.tl.frames()
}

func (m Model) Done() bool {
	return m.frame >= m.lastFrame()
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
		m.frame = m.lastFrame()
	}
	return m, nil, true
}

func (m Model) skippable() bool {
	return m.elapsed() >= carryOverGuard
}

func leaving(key string) bool {
	return key == components.KeyEnter || key == components.KeyEsc
}

func (m Model) View() string {
	if m.width == 0 || m.height == 0 {
		return ""
	}
	st := stage{
		c: newCanvas(m.width, m.height), s: m.scene, tb: m.tb, tl: m.tl, pn: m.pens, theme: m.theme,
		sparks: m.sparks, flakes: m.flakes, t: m.elapsed(), frame: m.frame, last: m.Done(),
	}
	return st.render()
}
