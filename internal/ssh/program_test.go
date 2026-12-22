package ssh

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/ssh"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type appMsg struct{}

type countingModel struct {
	updates *atomic.Int64
	views   *atomic.Int64
	sizes   chan tea.WindowSizeMsg
}

func newCountingModel() countingModel {
	return countingModel{updates: new(atomic.Int64), views: new(atomic.Int64), sizes: make(chan tea.WindowSizeMsg, 1024)}
}

func (countingModel) Init() tea.Cmd { return nil }

func (m countingModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.updates.Add(1)
	if size, ok := msg.(tea.WindowSizeMsg); ok {
		m.sizes <- size
	}
	return m, nil
}

func (m countingModel) View() tea.View {
	m.views.Add(1)
	return tea.NewView("")
}

func budgetedSession() *sessionState {
	st := &sessionState{
		input:    newInputGuard(nil, nil),
		messages: newTokenBucket(terminalMessagesPerSecond, terminalMessageBurst),
	}
	st.size.start(&sizeBudget{}, termSize{80, 24})
	return st
}

func passedOf(st *sessionState, msg tea.Msg, count int, every time.Duration) int {
	passed := 0
	for range count {
		if st.filter(nil, msg) != nil {
			passed++
		}
		time.Sleep(every)
	}
	return passed
}

func TestSessionFilter_BoundsTheMessagesATerminalCanSend(t *testing.T) {
	t.Parallel()

	flood := map[string]tea.Msg{
		"key presses":         tea.KeyPressMsg{Code: 'j', Text: "j"},
		"key releases":        tea.KeyReleaseMsg{Code: 'j'},
		"mouse clicks":        tea.MouseClickMsg{X: 1, Y: 1},
		"mouse motion":        tea.MouseMotionMsg{X: 1, Y: 1},
		"pastes":              tea.PasteMsg{Content: "x"},
		"paste starts":        tea.PasteStartMsg{},
		"paste ends":          tea.PasteEndMsg{},
		"focus reports":       tea.FocusMsg{},
		"blur reports":        tea.BlurMsg{},
		"in-band resizes":     tea.WindowSizeMsg{Width: 100, Height: 30},
		"cursor reports":      tea.CursorPositionMsg{X: 1, Y: 1},
		"colour reports":      tea.BackgroundColorMsg{},
		"mode reports":        tea.ModeReportMsg{},
		"unknown sequences":   uv.UnknownCsiEvent("\x1b[x"),
		"undecodable bytes":   uv.UnknownEvent("\x1b"),
		"device attributes":   uv.PrimaryDeviceAttributesEvent{1},
		"kitty graphics":      uv.KittyGraphicsEvent{},
		"pixel size reports":  uv.PixelSizeEvent{Width: 1, Height: 1},
		"colour scheme hints": uv.DarkColorSchemeEvent{},
	}
	for name, msg := range flood {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				st := budgetedSession()

				passed := passedOf(st, msg, 1000, time.Millisecond)

				assert.GreaterOrEqual(t, passed, terminalMessageBurst)
				assert.LessOrEqual(t, passed, terminalMessageBurst+terminalMessagesPerSecond)

				time.Sleep(time.Minute)
				assert.Equal(t, terminalMessageBurst, passedOf(st, msg, 1000, 0), "the budget did not refill to its burst")
			})
		})
	}
}

func TestSessionFilter_NeverDropsWhatAPersonSends(t *testing.T) {
	t.Parallel()

	key := tea.KeyPressMsg{Code: 'j', Text: "j"}
	tests := []struct {
		name  string
		count int
		every time.Duration
	}{
		{name: "an hour of fast typing", count: 15 * 3600, every: time.Second / 15},
		{name: "an hour of key repeat", count: 40 * 3600, every: time.Second / 40},
		{name: "the fastest key repeat a desktop offers, held for 19 seconds", count: 66 * 19, every: time.Second / 66},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				assert.Equal(t, tt.count, passedOf(budgetedSession(), key, tt.count, tt.every))
			})
		})
	}
}

func TestSessionFilter_NeverDropsTheProgramsOwnMessages(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		st := budgetedSession()
		passedOf(st, tea.KeyPressMsg{Code: 'j'}, 1000, 0)
		require.Nil(t, st.filter(nil, tea.KeyPressMsg{Code: 'j'}), "the budget is not spent yet")

		for _, own := range []tea.Msg{appMsg{}, &appMsg{}, tea.Quit(), tea.BatchMsg{}, tea.ColorProfileMsg{}, tea.EnvMsg{}, tea.ResumeMsg{}} {
			assert.Equal(t, own, st.filter(nil, own))
		}
		assert.Equal(t, tea.ResumeMsg{}, st.filter(nil, tea.SuspendMsg{}))
	})
}

func runBudgeted(t *testing.T, model tea.Model, input string) {
	t.Helper()
	pr, pw := io.Pipe()
	st := budgetedSession()
	st.input = newInputGuard(pr, nil)
	p := tea.NewProgram(model, tea.WithInput(st.input), tea.WithOutput(io.Discard),
		tea.WithFilter(st.filter), tea.WithWindowSize(80, 24), tea.WithoutSignalHandler())
	go func() {
		_, _ = io.WriteString(pw, input)
		_ = pw.CloseWithError(errInputEnded)
	}()
	_, err := p.Run()
	require.ErrorIs(t, err, errInputEnded)
}

func TestSessionProgram_AFloodOfInputRunsABoundedNumberOfUpdatesAndViews(t *testing.T) {
	t.Parallel()

	const (
		floodMessages  = 1000
		startupUpdates = 16
	)
	floods := map[string]string{
		"keys":              "j",
		"focus reports":     "\x1b[I",
		"unknown sequences": "\x1b[x",
		"in-band resizes":   "\x1b[8;30;100t",
	}
	for name, sequence := range floods {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			model := newCountingModel()
			started := time.Now()

			runBudgeted(t, model, strings.Repeat(sequence, floodMessages))

			allowed := int64(terminalMessageBurst + startupUpdates +
				int(time.Since(started).Seconds()*terminalMessagesPerSecond) + 1)
			assert.LessOrEqual(t, model.updates.Load(), allowed)
			assert.LessOrEqual(t, model.views.Load(), allowed+1)
			assert.GreaterOrEqual(t, model.updates.Load(), int64(terminalMessageBurst), "the flood never reached the program")
		})
	}
}

func steeredProgram(t *testing.T, reg *sessionRegistry, resizes <-chan ssh.Window) (*tea.Program, countingModel, <-chan struct{}) {
	t.Helper()
	model := newCountingModel()
	program := tea.NewProgram(model, tea.WithInput(nil), tea.WithOutput(io.Discard),
		tea.WithoutSignalHandler(), tea.WithoutRenderer())
	go reg.steerProgram(t.Context(), program, resizes)
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		_, _ = program.Run()
	}()
	return program, model, ended
}

func drainSizes(model countingModel) []tea.WindowSizeMsg {
	var sizes []tea.WindowSizeMsg
	for {
		select {
		case size := <-model.sizes:
			sizes = append(sizes, size)
		default:
			return sizes
		}
	}
}

func TestSteerProgram_CoalescesWindowChanges(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		reg := newSessionRegistry(cellBudget, extraCellBudget)
		resizes := make(chan ssh.Window)
		program, model, ended := steeredProgram(t, reg, resizes)
		synctest.Wait()
		startup := len(drainSizes(model))

		const flood = 5000
		for i := range flood {
			resizes <- ssh.Window{Width: 100 + i%50, Height: 30 + i%20}
			time.Sleep(time.Millisecond)
		}
		time.Sleep(resizeInterval)
		synctest.Wait()

		sizes := drainSizes(model)
		floodSeconds := flood / 1000
		assert.LessOrEqual(t, len(sizes), floodSeconds*int(time.Second/resizeInterval)+1,
			"%d window changes reached the program (%d at startup)", len(sizes), startup)
		require.NotEmpty(t, sizes)
		last := flood - 1
		assert.Equal(t, tea.WindowSizeMsg{Width: 100 + last%50, Height: 30 + last%20}, sizes[len(sizes)-1],
			"the final size was lost")

		program.Kill()
		<-ended
	})
}

func TestSteerProgram_ALoneWindowChangeIsNotDelayed(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		reg := newSessionRegistry(cellBudget, extraCellBudget)
		resizes := make(chan ssh.Window)
		program, model, ended := steeredProgram(t, reg, resizes)
		synctest.Wait()
		drainSizes(model)
		time.Sleep(time.Second)

		sent := time.Now()
		resizes <- ssh.Window{Width: 132, Height: 43}
		synctest.Wait()

		assert.Equal(t, []tea.WindowSizeMsg{{Width: 132, Height: 43}}, drainSizes(model))
		assert.Zero(t, time.Since(sent))

		program.Kill()
		<-ended
	})
}

func TestSteerProgram_AQuitSentBeforeTheProgramStartsIsNotLost(t *testing.T) {
	t.Parallel()

	for _, end := range []string{"the drain", "the connection closing"} {
		t.Run(end, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				reg := newSessionRegistry(cellBudget, extraCellBudget)
				ctx, hangUp := context.WithCancel(t.Context())
				defer hangUp()
				if end == "the drain" {
					close(reg.ending)
				} else {
					hangUp()
				}
				program := tea.NewProgram(newCountingModel(), tea.WithInput(nil), tea.WithOutput(io.Discard),
					tea.WithoutSignalHandler(), tea.WithoutRenderer())
				go reg.steerProgram(ctx, program, nil)
				synctest.Wait()

				ended := make(chan error, 1)
				go func() {
					_, err := program.Run()
					ended <- err
				}()

				select {
				case err := <-ended:
					require.NoError(t, err, "the program was killed, not quit")
				case <-time.After(time.Minute):
					program.Kill()
					<-ended
					t.Fatal("the program never got the quit")
				}
			})
		})
	}
}

type panicsInACommand struct{}

func (panicsInACommand) Init() tea.Cmd                         { return func() tea.Msg { panic("a query blew up") } }
func (m panicsInACommand) Update(tea.Msg) (tea.Model, tea.Cmd) { return m, nil }
func (panicsInACommand) View() tea.View                        { return tea.NewView("") }

//nolint:paralleltest // swaps the slog default
func TestReportProgramExit_APanicInACommandIsASessionPanic(t *testing.T) {
	logs := captureLogs(t)
	s := &stubSession{addr: stubAddr{"10.0.0.32:1"}}
	st := &sessionState{traceCtx: t.Context()}
	reg := &sessionRegistry{}
	reg.store(s, st)
	p := tea.NewProgram(reportingModel{Model: panicsInACommand{}, session: s, reg: reg},
		tea.WithoutSignalHandler(), tea.WithInput(strings.NewReader("")), tea.WithOutput(io.Discard))

	_, err := p.Run()
	reg.reportProgramExit(s, err)

	assert.Equal(t, "panic", st.endedAs())
	assert.Equal(t, map[slog.Level]int{slog.LevelError: 1}, logs.levels("critical panic recovered during ssh session"))
	assert.Contains(t, s.errOut.String(), "An unexpected internal error occurred")
}
