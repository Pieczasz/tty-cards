package gameviewtest_test

import (
	"testing"
	"testing/synctest"

	"github.com/Pieczasz/tty-cards/internal/catalog"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/game/gametest"
	"github.com/Pieczasz/tty-cards/internal/game/ginrummy"
	"github.com/Pieczasz/tty-cards/internal/game/hearts"
	"github.com/Pieczasz/tty-cards/internal/game/poker"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"
	"github.com/Pieczasz/tty-cards/internal/tui/views"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func (tb table) lobbyFrame() tuitest.Frame {
	return tuitest.OuterFrame(views.RenderCenteredLayout(tb.global.Terminal, "title", "", "hints"))
}

func onEveryTerminal(t *testing.T, entry catalog.Entry, check func(t *testing.T, tb table)) {
	t.Helper()
	for _, size := range tuitest.GallerySizes {
		t.Run(entry.Slug+"/"+size.Name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				tb := startTable(t, entry)
				tb.global.Width, tb.global.Height = size.Width, size.Height
				check(t, tb)
			})
		})
	}
}

func TestFrame_TheFinaleAndTheResultKeepTheLobbysFrame(t *testing.T) {
	t.Parallel()
	for _, entry := range catalog.Games {
		onEveryTerminal(t, entry, func(t *testing.T, tb table) {
			t.Helper()
			m, lobby := tb.open(t), tb.lobbyFrame()
			m.Watch(func() { tb.end(t) })

			m.Skip(t)
			settled := tuitest.OuterFrame(m.Screen())
			assert.Equal(t, lobby.LastRow, settled.LastRow, "the hints stay on the same row")
			settled.FirstRow = lobby.FirstRow
			assert.Equal(t, lobby, settled, "the finale is centred in the lobby's frame")

			m.Continue(t)
			assert.Equal(t, lobby, tuitest.OuterFrame(m.Screen()), "the result keeps the lobby's frame, title row and hint row")
		})
	}
}

var betweenHands = map[string]func(s *game.State) bool{
	"poker":     func(s *game.State) bool { return s.Extra.(*poker.State).HandComplete() },
	"hearts":    func(s *game.State) bool { return s.Extra.(*hearts.State).Phase == hearts.PhaseHandOver },
	"gin_rummy": func(s *game.State) bool { return s.Extra.(*ginrummy.State).Phase == ginrummy.PhaseHandOver },
}

func TestFrame_BetweenHandsKeepsTheLobbysFrame(t *testing.T) {
	t.Parallel()
	for slug, handOver := range betweenHands {
		onEveryTerminal(t, gameEntry(t, slug), func(t *testing.T, tb table) {
			t.Helper()
			gametest.PlayUntil(tb.engine, handOver)
			require.False(t, tb.engine.IsFinished())
			assert.Equal(t, tb.lobbyFrame(), tuitest.OuterFrame(tb.open(t).Screen()))
		})
	}
}

func TestFrame_NoSuitStandsBeforeAPlainSpace(t *testing.T) {
	t.Parallel()
	for _, entry := range catalog.Games {
		onEveryTerminal(t, entry, func(t *testing.T, tb table) {
			t.Helper()
			m := tb.open(t)
			requireHeldSuits(t, m.View().Content)
			m.Watch(func() { tb.end(t) })
			for m.NextFrame() {
				requireHeldSuits(t, m.View().Content)
			}
			m.Continue(t)
			requireHeldSuits(t, m.View().Content)
		})
	}
}

func requireHeldSuits(t *testing.T, frame string) {
	t.Helper()
	if row := tuitest.LooseSuitRow(frame); row >= 0 {
		require.Fail(t, "Ghostty draws this suit two cells wide", "row %d:\n%s", row, tuitest.StripANSI(frame))
	}
}
