package ssh

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type builtView struct {
	at      time.Time
	content string
}

type screenModel struct {
	keys          int
	width, height int
	dark          bool
	clock         int
	built         []builtView
}

type clockMsg struct{}

func (*screenModel) Init() tea.Cmd { return nil }

func (m *screenModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		if msg.Code == tea.KeyRight {
			m.keys++
		}
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.BackgroundColorMsg:
		m.dark = msg.IsDark()
	case clockMsg:
		m.clock++
	}
	return m, nil
}

func (m *screenModel) state() string {
	return fmt.Sprintf("keys %d, %dx%d, dark %t, clock %d", m.keys, m.width, m.height, m.dark, m.clock)
}

func (m *screenModel) View() tea.View {
	m.built = append(m.built, builtView{time.Now(), m.state()})
	return tea.NewView(m.state())
}

// eventLoop is Bubble Tea's: a view after every message, and a command's message whenever it comes.
type eventLoop struct {
	model  tea.Model
	screen *screenModel
	msgs   chan tea.Msg
	shown  string
}

func newEventLoop() *eventLoop {
	screen := &screenModel{}
	l := &eventLoop{model: paced(screen), screen: screen, msgs: make(chan tea.Msg, 16)}
	l.shown = l.model.View().Content
	time.Sleep(time.Second)
	return l
}

func (l *eventLoop) send(msg tea.Msg) {
	var cmd tea.Cmd
	l.model, cmd = l.model.Update(msg)
	l.shown = l.model.View().Content
	if cmd != nil {
		go func() { l.msgs <- cmd() }()
	}
}

func (l *eventLoop) idle(d time.Duration) {
	over := time.After(d)
	for {
		select {
		case msg := <-l.msgs:
			l.send(msg)
		case <-over:
			return
		}
	}
}

func (l *eventLoop) builtSince(from time.Time) int {
	n := 0
	for _, b := range l.screen.built {
		if !b.at.Before(from) {
			n++
		}
	}
	return n
}

const aFrameLater = frameInterval + time.Millisecond

var (
	visibleKey = tea.KeyPressMsg{Code: tea.KeyRight}
	deadKey    = tea.KeyPressMsg{Code: 'x', Text: "x"}
)

func TestPacedModel_BuildsAFloodOnceAFrame(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name string
		msg  tea.Msg
		most int
	}{
		{"keys that change the screen", visibleKey, 10 * sessionFPS},
		{"keys that change nothing", deadKey, 10 * (sessionFPS + unpacedViewsPerSecond)},
		{"resizes", tea.WindowSizeMsg{Width: 80, Height: 24}, 10 * (sessionFPS + unpacedViewsPerSecond)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				l := newEventLoop()
				started := time.Now()
				for range 10 * 200 {
					l.send(tt.msg)
					l.idle(time.Second / 200)
				}
				assert.LessOrEqual(t, l.builtSince(started), tt.most+unpacedViewBurst+1)
				l.idle(aFrameLater)
				assert.Equal(t, l.screen.state(), l.shown)
			})
		})
	}
}

func TestPacedModel_ShowsALoneMessageAtOnce(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		l := newEventLoop()
		for _, msg := range []tea.Msg{visibleKey, tea.BackgroundColorMsg{}, clockMsg{}, tea.WindowSizeMsg{Width: 80, Height: 24}} {
			l.send(msg)
			assert.Equal(t, l.screen.state(), l.shown, "%T waited", msg)
			l.idle(aFrameLater)
		}
	})
}

func TestPacedModel_AResizeIsNeverDrawnAtTheOldSize(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		l := newEventLoop()
		for width := range 50 {
			l.send(visibleKey)
			l.send(tea.WindowSizeMsg{Width: 80 + width, Height: 24})
			require.Equal(t, l.screen.state(), l.shown)
			l.idle(resizeInterval)
		}
	})
}

func TestPacedModel_AMoveIsNotHeldBackByItsKey(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		l := newEventLoop()
		for range 20 {
			l.send(deadKey)
			l.send(clockMsg{})
			require.Equal(t, l.screen.state(), l.shown, "the table's event waited for a frame that showed nothing new")
			l.idle(200 * time.Millisecond)
		}
	})
}

func TestPacedModel_EveryStateIsShownWithinAFrame(t *testing.T) {
	t.Parallel()
	kinds := []tea.Msg{visibleKey, deadKey, clockMsg{}, tea.BackgroundColorMsg{}, tea.WindowSizeMsg{}}
	synctest.Test(t, func(t *testing.T) {
		for seed := range uint64(500) {
			rng := rand.New(rand.NewPCG(seed, 0))
			l := newEventLoop()
			for i := range 60 {
				msg := kinds[rng.IntN(len(kinds))]
				if _, resize := msg.(tea.WindowSizeMsg); resize {
					l.idle(resizeInterval)
					msg = tea.WindowSizeMsg{Width: 80 + i, Height: 24}
				}
				l.send(msg)
				require.Contains(t, l.shown, fmt.Sprintf("%dx%d", l.screen.width, l.screen.height), "seed %d: drawn at another size", seed)
				if rng.IntN(4) == 0 {
					l.idle(aFrameLater)
					require.Equal(t, l.screen.state(), l.shown, "seed %d: a frame after the last message", seed)
				}
				l.idle(time.Duration(rng.IntN(70)) * time.Millisecond)
			}
			l.idle(aFrameLater)
			require.Equal(t, l.screen.state(), l.shown, "seed %d", seed)
		}
	})
}

func TestPacedModel_TheLastViewOfAnEndingProgramIsCurrent(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		l := newEventLoop()
		l.send(visibleKey)
		l.send(visibleKey)
		require.NotEqual(t, l.screen.state(), l.shown)
		assert.Equal(t, l.screen.state(), l.model.View().Content)
		l.idle(aFrameLater)
	})
}
