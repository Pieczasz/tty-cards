package finale

import (
	"image/color"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newPoker(t *testing.T) Model {
	t.Helper()
	return New(pokerSix(), styles.NewTheme(true), 120, 40)
}

func runTick(t *testing.T, m Model, cmd tea.Cmd) (Model, tea.Cmd) {
	t.Helper()
	require.NotNil(t, cmd, "an animation in flight always has its next frame scheduled")
	m, next, consumed := m.Update(cmd())
	require.True(t, consumed, "the finale owns its own frames")
	return m, next
}

func TestModel_TicksAdvanceOneFramePerIntervalAndStopAtTheEnd(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		m := newPoker(t)
		start := time.Now()
		cmd := m.Init()
		frames := 0
		for !m.Done() {
			m, cmd = runTick(t, m, cmd)
			frames++
			assert.Equal(t, frames, m.frame, "one tick is one frame")
		}
		elapsed := time.Since(start)

		assert.Nil(t, cmd, "the still final frame schedules nothing")
		assert.Equal(t, lastFrame, frames)
		assert.Equal(t, time.Duration(frames)*frameInterval, elapsed)
		assert.LessOrEqual(t, float64(frames)/elapsed.Seconds(), 20.0, "capped at 20 fps")
	})
}

func TestModel_AnyKeyJumpsToTheFinalFrame(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"x", "space", "left", "1", "q"} {
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			m := newPoker(t)
			m.frame = 20
			m, cmd, consumed := m.Update(tuitest.Key(key))

			assert.True(t, consumed, "a key during the finale is the finale's")
			assert.Nil(t, cmd, "skipping is not leaving")
			assert.True(t, m.Done())
			assert.Equal(t, finalView(newPoker(t)), m.View())
		})
	}
}

func finalView(m Model) string {
	m.frame = lastFrame
	return m.View()
}

func TestModel_EnterAndEscContinueFromTheLastFrame(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"enter", "esc"} {
		m := newPoker(t)
		m.frame = 30
		m, cmd, _ := m.Update(tuitest.Key(key))
		assert.Nil(t, cmd, "%s skips first like any other key", key)

		_, cmd, consumed := m.Update(tuitest.Key(key))
		assert.True(t, consumed)
		require.NotNil(t, cmd, key)
		assert.Equal(t, ContinueMsg{}, cmd(), "%s hands over to the standings", key)
	}
}

func TestModel_AKeyMeantForTheTableDoesNotSkip(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"enter", "left", "c"} {
		m := newPoker(t)
		m.frame = 2
		assert.NotContains(t, tuitest.StripANSI(m.View()), "skip", "no offer before a key works")
		m, cmd, consumed := m.Update(tuitest.Key(key))

		assert.True(t, consumed)
		assert.Nil(t, cmd)
		assert.Equal(t, 2, m.frame, "%s was pressed as the match ended", key)
	}
}

func TestModel_CtrlCQuitsAtAnyFrame(t *testing.T) {
	t.Parallel()
	for _, frame := range []int{0, 1, 35, 70} {
		m := newPoker(t)
		m.frame = frame
		_, cmd, consumed := m.Update(tuitest.Key("ctrl+c"))

		assert.True(t, consumed)
		require.NotNil(t, cmd)
		assert.Equal(t, tea.QuitMsg{}, cmd(), "frame %d", frame)
	}
}

func TestModel_SkippingEndsTheTickChain(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		m := newPoker(t)
		m.frame = 20
		pending := m.Init()
		m, _, _ = m.Update(tuitest.Key("x"))
		m, next := runTick(t, m, pending)

		assert.Nil(t, next, "the tick in flight when the key landed must not start a second chain")
		assert.Equal(t, lastFrame, m.frame)
	})
}

func TestModel_IgnoresAnotherFinalesFrames(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		old, current := newPoker(t), newPoker(t)
		msg := old.Init()()
		current, cmd, consumed := current.Update(msg)

		assert.True(t, consumed, "a finale frame is nobody else's message")
		assert.Nil(t, cmd)
		assert.Zero(t, current.frame)
	})
}

func TestModel_ResizeMidAnimationKeepsTheClockAndFits(t *testing.T) {
	t.Parallel()
	m := newPoker(t)
	m.frame = 27
	m, cmd, consumed := m.Update(tea.WindowSizeMsg{Width: 64, Height: 20})

	assert.False(t, consumed, "the host applies the new size too")
	assert.Nil(t, cmd)
	assert.Equal(t, 27, m.frame)
	assertFits(t, m.View(), 64, 20)

	m, _, _ = m.Update(tea.WindowSizeMsg{Width: 200, Height: 60})
	assertFits(t, m.View(), 200, 60)
}

func TestModel_FollowsATerminalThemeChange(t *testing.T) {
	t.Parallel()
	m := New(pokerSix(), styles.NewTheme(true), 120, 40)
	m.frame = lastFrame
	dark := m.View()
	m, _, consumed := m.Update(tea.BackgroundColorMsg{Color: color.White})

	assert.False(t, consumed)
	assert.False(t, m.theme.Dark)
	assert.NotEqual(t, dark, m.View())
	assert.Equal(t, tuitest.StripANSI(dark), tuitest.StripANSI(m.View()), "only the colours change")
}

func TestModel_UnknownMessagesPassThrough(t *testing.T) {
	t.Parallel()
	m := newPoker(t)
	_, cmd, consumed := m.Update(struct{}{})
	assert.False(t, consumed)
	assert.Nil(t, cmd)
}

func TestModel_RendersNothingUntilTheTerminalIsLargeEnough(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{0, 0}, {1, 1}, {styles.MinWidth - 1, 40}, {120, styles.MinHeight - 1}} {
		m := New(pokerSix(), nil, size[0], size[1])
		assert.Empty(t, m.View(), "%dx%d", size[0], size[1])

		m, _, _ = m.Update(tea.WindowSizeMsg{Width: styles.MinWidth, Height: styles.MinHeight})
		assertFits(t, m.View(), styles.MinWidth, styles.MinHeight)
	}
}

func TestWanted_OnlyEndingsWithAResult(t *testing.T) {
	t.Parallel()
	assert.True(t, Wanted(game.EndReasonWin))
	assert.True(t, Wanted(game.EndReasonForfeit))
	assert.False(t, Wanted(game.EndReasonAbandoned), "every seat left, so there is no winner to celebrate")
	assert.False(t, Wanted(game.EndReasonInterrupted))
	assert.False(t, Wanted(game.EndReasonRulesError))
	assert.False(t, Wanted(game.EndReasonUnknown))
}

func TestBudget_FrameRateAndDuration(t *testing.T) {
	t.Parallel()
	assert.GreaterOrEqual(t, frameInterval, 50*time.Millisecond, "at most 20 fps over ssh")
	assert.LessOrEqual(t, duration, 4*time.Second)
	assert.GreaterOrEqual(t, duration, 3*time.Second)
	assert.Zero(t, duration%frameInterval, "the last frame is the end of the animation")
	assert.LessOrEqual(t, borderBeat.end(), duration, "the frame closes on the last frame, not after it")
	assert.LessOrEqual(t, sparksBeat.end(), duration, "every spark is gone by the still frame")
}
