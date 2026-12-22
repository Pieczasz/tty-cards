package finale

import (
	"io"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Pieczasz/tty-cards/internal/tui/styles"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type wire struct {
	mu     sync.Mutex
	writes []int
}

func (w *wire) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.writes = append(w.writes, len(p))
	return len(p), nil
}

func (w *wire) sent() (total, largest, flushes int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, n := range w.writes {
		total += n
	}
	return total, slices.Max(append([]int{0}, w.writes...)), len(w.writes)
}

type stageHost struct {
	finale Model
}

func (h stageHost) Init() tea.Cmd {
	return h.finale.Init()
}

func (h stageHost) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	f, cmd, _ := h.finale.Update(msg)
	h.finale = f
	if f.Done() {
		return h, tea.Quit
	}
	return h, cmd
}

func (h stageHost) View() tea.View {
	v := tea.NewView(h.finale.View())
	v.AltScreen = true
	return v
}

const sessionFPS = 20

func playOverTheWire(t *testing.T, sc scenario) *wire {
	t.Helper()
	w := &wire{}
	p := tea.NewProgram(stageHost{finale: sc.model()},
		tea.WithInput(nil), tea.WithOutput(w), tea.WithoutSignalHandler(),
		tea.WithWindowSize(sc.width, sc.height), tea.WithFPS(sessionFPS),
		tea.WithColorProfile(colorprofile.TrueColor), tea.WithEnvironment([]string{"TERM=xterm-256color"}))
	done := make(chan error, 1)
	go func() {
		_, err := p.Run()
		done <- err
	}()
	select {
	case err := <-done:
		require.NoError(t, err)
	case <-time.After(20 * time.Second):
		p.Kill()
		t.Fatal("the finale never finished")
	}
	return w
}

const playerBudget = 1 << 20

func TestBudget_BytesAPlayerReceivesOverTheRealRenderer(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("plays the animation in real time")
	}
	for _, sc := range []scenario{previews[0], previews[1], previews[2], previews[5]} {
		t.Run(sc.name, func(t *testing.T) {
			t.Parallel()
			total, largest, flushes := playOverTheWire(t, sc).sent()
			frames := sc.model().lastFrame()
			t.Logf("%s: %d bytes in %d flushes over %d frames (%.1f KB/frame, largest flush %d bytes)",
				sc.name, total, flushes, frames, float64(total)/float64(frames)/1024, largest)
			assert.Less(t, total, playerBudget*sc.width*sc.height/(120*40), "the whole animation for one player")
		})
	}
}

func BenchmarkView_120x40(b *testing.B) {
	m := New(pokerSix(), styles.NewTheme(true), 120, 40)
	m.frame = 28
	for b.Loop() {
		_, _ = io.WriteString(io.Discard, m.View())
	}
}
