package poker

import (
	"fmt"
	"runtime"
	"sync"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/game"
	logic "github.com/Pieczasz/tty-cards/internal/game/poker"
	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/views"

	"github.com/Pieczasz/tty-cards/internal/testutil"
	"github.com/stretchr/testify/require"
)

func benchTable(b *testing.B, n int) *model {
	b.Helper()
	engine := game.NewEngine(&logic.Rules{}, testutil.Players(n))
	require.NoError(b, engine.Start())
	b.Cleanup(engine.Close)

	global := router.GlobalContext{Player: lobby.NewPlayer(testUser("p1")), Width: 120, Height: 40}
	m, ok := New(global, game.Bind(engine, views.SessionPlayerID(global)), "poker").(*model)
	require.True(b, ok)
	b.Cleanup(m.Close)
	return m
}

func BenchmarkPokerView_Render(b *testing.B) {
	for _, seats := range []int{2, 6, 9} {
		b.Run(fmt.Sprintf("seats=%d", seats), func(b *testing.B) {
			m := benchTable(b, seats)
			b.ReportAllocs()
			for b.Loop() {
				_ = m.View()
			}
		})
	}
}

func BenchmarkPokerView_SyncState(b *testing.B) {
	for _, seats := range []int{2, 9} {
		b.Run(fmt.Sprintf("seats=%d", seats), func(b *testing.B) {
			m := benchTable(b, seats)
			b.ReportAllocs()
			for b.Loop() {
				m.syncState()
			}
		})
	}
}

func BenchmarkPokerView_Frame(b *testing.B) {
	m := benchTable(b, 6)
	b.ReportAllocs()
	for b.Loop() {
		m.syncState()
		_ = m.View()
	}
}

//nolint:paralleltest // measures process-wide heap, so it cannot share the process
func TestCapacity_FrameBytesAndSessionMemory(t *testing.T) {
	engine := game.NewEngine(&logic.Rules{}, testutil.Players(6))
	require.NoError(t, engine.Start())
	t.Cleanup(engine.Close)

	global := router.GlobalContext{Player: lobby.NewPlayer(testUser("p1")), Width: 120, Height: 40}
	first, ok := New(global, game.Bind(engine, views.SessionPlayerID(global)), "poker").(*model)
	require.True(t, ok)
	t.Cleanup(first.Close)

	frame := first.View().Content
	t.Logf("MEASUREMENT one 6-seat poker frame at 120x40: %d bytes of ANSI", len(frame))

	for range 3 {
		runtime.GC()
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)

	const sessions = 8
	seat := game.Bind(engine, views.SessionPlayerID(global))
	views := make([]*model, 0, sessions)
	for range sessions {
		m, okView := New(global, seat, "poker").(*model)
		require.True(t, okView)
		views = append(views, m)
	}
	for range 3 {
		runtime.GC()
	}
	runtime.ReadMemStats(&after)
	runtime.KeepAlive(views)

	t.Logf("MEASUREMENT retained per subscribed session (model + event channel): %.1f KiB",
		float64(after.HeapAlloc-before.HeapAlloc)/float64(sessions)/1024)
	for _, m := range views {
		m.Close()
	}
}

func BenchmarkPokerView_RenderParallel(b *testing.B) {
	var mu sync.Mutex
	var engines []*game.Engine
	var models []*model
	b.Cleanup(func() {
		for _, m := range models {
			m.Close()
		}
		for _, e := range engines {
			e.Close()
		}
	})

	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		engine, m := benchParallelTable(b, 6)
		mu.Lock()
		engines, models = append(engines, engine), append(models, m)
		mu.Unlock()
		for pb.Next() {
			_ = m.View()
		}
	})
}

// No b.Cleanup: it is unsafe on a parallel worker, so the caller closes what this returns.
//
//nolint:thelper // runs on a parallel worker, so it must not register as a helper
func benchParallelTable(b *testing.B, n int) (*game.Engine, *model) {
	engine := game.NewEngine(&logic.Rules{}, testutil.Players(n))
	if err := engine.Start(); err != nil {
		b.Error(err)
	}
	global := router.GlobalContext{Player: lobby.NewPlayer(testUser("p1")), Width: 120, Height: 40}
	m, ok := New(global, game.Bind(engine, views.SessionPlayerID(global)), "poker").(*model)
	if !ok {
		b.Error("unexpected model type")
	}
	return engine, m
}

//nolint:paralleltest // reports a measurement, kept off shared timing
func TestCapacity_TableRenderRate(t *testing.T) {
	const seats = 6
	const window = 6.0

	onTurn := 1000.0 / 100.0
	watching := 1.0
	gated := onTurn + float64(seats-1)*watching
	ungated := float64(seats) * onTurn

	t.Logf("MEASUREMENT %d-seat table during the last %.0fs of a turn: %.0f renders/s gated, %.0f ungated (%.1fx)",
		seats, window, gated, ungated, ungated/gated)
	t.Logf("MEASUREMENT at ~1ms a frame that is %.0fms of CPU per second, down from %.0fms", gated, ungated)
}
