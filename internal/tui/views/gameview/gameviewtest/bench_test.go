package gameviewtest_test

import (
	"fmt"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/catalog"
	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/testutil"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"

	"github.com/stretchr/testify/require"
)

func BenchmarkFrame(b *testing.B) {
	for _, entry := range catalog.Games {
		for _, seats := range []int{2, 4, 6, 9} {
			if seats < entry.MinPlayers || seats > entry.MaxPlayers {
				continue
			}
			for _, height := range []int{24, 40, 50} {
				b.Run(fmt.Sprintf("%s/%d/120x%d", entry.Slug, seats, height), func(b *testing.B) {
					benchFrame(b, entry, seats, height)
				})
			}
		}
	}
}

func benchFrame(b *testing.B, entry catalog.Entry, seats, height int) {
	b.Helper()
	engine := game.NewEngine(entry.Factory(), testutil.Players(seats))
	require.NoError(b, engine.Start())
	b.Cleanup(engine.Close)
	global := router.GlobalContext{
		Player: lobby.NewPlayer(&db.User{ID: testutil.UID(1), Username: "p1"}),
		Theme:  styles.NewTheme(true), Width: 120, Height: height,
	}
	m := entry.View(global, game.Bind(engine, testutil.SeatID(1)), entry.Slug)
	b.Cleanup(m.(router.Closer).Close)
	b.ReportAllocs()
	for b.Loop() {
		_ = m.View()
	}
}
