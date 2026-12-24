package gameview

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"

	tea "charm.land/bubbletea/v2"
	lg "charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func terminal(width, height int) router.Terminal {
	return router.Terminal{Theme: styles.NewTheme(true), Width: width, Height: height}
}

func TestRenderBands_StaysInsideTheTerminal(t *testing.T) {
	t.Parallel()

	tall := strings.Repeat("x\n", 60)
	wide := strings.Repeat("y", 300)

	for _, tc := range []struct{ name, top, player, mid string }{
		{name: "an oversized top band", top: tall + wide},
		{name: "an oversized hand", player: tall + wide},
		{name: "an oversized table", mid: tall + wide},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			term := terminal(80, 24)
			out := RenderBands(term, tc.top, tc.player, WaitingKeyHints, func(int) string { return tc.mid })

			assert.LessOrEqual(t, lg.Width(out), 80)
			assert.LessOrEqual(t, lg.Height(out), 24)
		})
	}
}

func TestRenderBands_KeepsTheHeroBand(t *testing.T) {
	t.Parallel()

	term := terminal(80, 24)
	out := RenderBands(term, strings.Repeat("top\n", 40), "MY HAND", WaitingKeyHints, func(int) string { return "" })

	assert.Contains(t, out, "MY HAND")
}

func TestRenderTableRow_GivesTheCentreTheRoomTheSidesDoNotNeed(t *testing.T) {
	t.Parallel()

	row := RenderTableRow(64, 3, "left seat", "a rather long centre line", "right seat")
	assert.Equal(t, 64, lg.Width(row))
	assert.Contains(t, row, "a rather long centre line", "the centre is not squeezed by a fixed third")
}

func TestRenderTableRow_CapsTheSidesAtAThird(t *testing.T) {
	t.Parallel()

	row := RenderTableRow(64, 3, strings.Repeat("L", 200), "centre", strings.Repeat("R", 200))
	assert.Equal(t, 64, lg.Width(row))
}

func TestHandleFrame_ReArmsTheClockWhenTheTableStartsPlaying(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := &Session{Base: BaseState{Phase: game.Waiting}}
		events := make(chan game.Event, 1)
		events <- game.Event{Type: game.EventTurnAdvanced}
		s.events = events

		sync := func() { s.Base.Phase = game.Playing }

		cmd, handled := s.handleFrame(EventMsg{Type: game.EventTurnAdvanced, Source: events}, sync)
		require.True(t, handled)
		require.NotNil(t, cmd, "the event has to arm both the listener and the clock")

		assert.True(t, hasClockTick(cmd), "the countdown has to be re-armed")
	})
}

func TestHandleFrame_DoesNotStartASecondClock(t *testing.T) {
	t.Parallel()

	s := &Session{Base: BaseState{Phase: game.Playing}}
	cmd, handled := s.handleFrame(EventMsg{Type: game.EventTurnAdvanced}, func() {})
	require.True(t, handled)
	assert.False(t, hasClockTick(cmd), "the running chain is not doubled")
}

func TestHandleFrame_ReArmsTheClockWhenTheTurnPassesToTheHero(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		s := &Session{Base: BaseState{Phase: game.Playing, MyTurn: false}}
		sync := func() { s.Base.MyTurn, s.Base.TurnRemaining = true, 30*time.Second }

		cmd, handled := s.handleFrame(EventMsg{Type: game.EventTurnAdvanced}, sync)
		require.True(t, handled)
		assert.True(t, hasClockTick(cmd), "the hero's countdown has to start at once")
	})
}

func TestHandleFrame_DropsATickFromAReplacedChain(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		before BaseState
		sync   func(*BaseState)
	}{
		"the table starts playing": {
			before: BaseState{Phase: game.Waiting},
			sync:   func(b *BaseState) { b.Phase = game.Playing },
		},
		"the turn passes to the hero": {
			before: BaseState{Phase: game.Playing},
			sync:   func(b *BaseState) { b.MyTurn = true },
		},
	} {
		t.Run(strings.ReplaceAll(name, " ", "_"), func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				s := &Session{Base: tc.before}
				sync := func() { tc.sync(&s.Base) }
				stale := ClockTickMsg{Source: s.events, Gen: s.clockGen}

				cmd, _ := s.handleFrame(EventMsg{Type: game.EventTurnAdvanced}, sync)
				require.True(t, hasClockTick(cmd), "the event re-arms the clock")

				cmd, handled := s.handleFrame(stale, sync)
				require.True(t, handled)
				assert.Nil(t, cmd, "the replaced chain's tick re-armed a second chain")
			})
		})
	}
}

func TestHandleFrame_ClockStopsOffThePlayingPhase(t *testing.T) {
	t.Parallel()

	s := &Session{Base: BaseState{Phase: game.Finished}}
	cmd, handled := s.handleFrame(ClockTickMsg{}, func() {})
	require.True(t, handled)
	assert.Nil(t, cmd)
}

func TestHandleFrame_UnknownEventTypesStillResync(t *testing.T) {
	t.Parallel()

	s := &Session{Base: BaseState{Phase: game.Playing}}
	synced := false
	cmd, handled := s.handleFrame(
		EventMsg{Type: game.EventPlayerLeft, Reason: game.EndReasonAbandoned},
		func() { synced = true })

	require.True(t, handled)
	assert.True(t, synced)
	assert.NotNil(t, cmd, "the listener has to stay armed")
}

func hasClockTick(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	switch msg := cmd().(type) {
	case ClockTickMsg:
		return true
	case tea.BatchMsg:
		return slices.ContainsFunc(msg, hasClockTick)
	}
	return false
}

func TestRenderBands_TheKeyLineIsOneRowAtEverySupportedWidth(t *testing.T) {
	t.Parallel()

	for _, hints := range [][]styles.Hint{handKeyHints, WaitingKeyHints, pickerKeyHints} {
		for _, width := range []int{styles.MinWidth, 70, 80} {
			t.Run(fmt.Sprintf("%d_%s", width, hints[len(hints)-2].Label), func(t *testing.T) {
				t.Parallel()
				out := ansi.Strip(RenderBands(terminal(width, 24), "", "", hints, func(int) string { return "" }))

				var shown []string
				for line := range strings.Lines(out) {
					if line = strings.TrimSpace(line); line != "" {
						shown = append(shown, line)
					}
				}
				require.Len(t, shown, 1, "the key line wrapped")
				for _, h := range hints {
					assert.Contains(t, shown[0], h.Key+" ", "%q is missing", h.Key)
				}
			})
		}
	}
}

func TestDealHints_SayWhoDealsWhichHandAndFit(t *testing.T) {
	t.Parallel()

	s := Session{Base: BaseState{CurrentPlayerName: "sixteen_chars_aa"}}
	for _, size := range tuitest.FitSizes {
		width := HandOverWidth(terminal(size.Width, size.Height))
		bar := tuitest.StripANSI(styles.NewTheme(true).KeyBar(width, s.DealHints(50, LeaveHint)...))
		assert.Contains(t, bar, "waiting for sixteen_chars_aa to deal hand 50", size.Name)
		assert.Contains(t, bar, "esc leave", size.Name)
		assert.LessOrEqual(t, lg.Width(bar), width, size.Name)
	}

	s.Base.MyTurn = true
	assert.Equal(t, styles.Hint{Key: "enter", Label: "deal hand 2"}, s.DealHints(2, LeaveHint)[0])

	s.Base = BaseState{}
	assert.Equal(t, "waiting for the next hand", s.DealHints(2, LeaveHint)[0].Label)
}
