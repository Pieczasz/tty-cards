package lobby

import (
	"fmt"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/ratelimit"
	"github.com/Pieczasz/tty-cards/internal/testutil"

	"github.com/stretchr/testify/require"
)

var benchGames = []string{"crazy_eights", "uno", "poker", "hearts", "gin_rummy"}

func benchRegistry() *game.Registry {
	mods := make([]game.Module, len(benchGames))
	for i, slug := range benchGames {
		mods[i] = game.Module{
			Name:       strings.ToUpper(slug),
			Slug:       slug,
			MinPlayers: 2,
			MaxPlayers: 6,
			Factory:    func() game.Rules { return stubRules{} },
		}
	}
	return game.NewRegistry(mods...)
}

func benchPlayer(i int) *game.Player {
	ratings := make(map[string]uint32, len(benchGames))
	for g, slug := range benchGames {
		ratings[slug] = uint32(900 + (i*37+g*101)%900)
	}
	return &game.Player{ID: fmt.Sprintf("bench-%06d", i), UserID: testutil.UID(i + 1), Ratings: ratings}
}

type browseFixture struct {
	m       *Manager
	public  []*Lobby
	browser *game.Player
}

func newBrowseFixture(b *testing.B, n int) browseFixture {
	b.Helper()
	registry := benchRegistry()
	m := newManagerFor(b, nil, registry)
	f := browseFixture{m: m, browser: benchPlayer(2 * n)}
	for i := range n {
		leader, guest := benchPlayer(2*i), benchPlayer(2*i+1)
		l, err := m.CreateLobby(leader, WithCardGame(benchGames[i%len(benchGames)]), WithPrivate(i%4 == 2))
		require.NoError(b, err)
		require.NoError(b, joinErr(m.JoinLobbyByCode(b.Context(), l.Code(), guest)))
		switch i % 4 {
		case 0, 1:
			f.public = append(f.public, l)
		case 3:
			require.NoError(b, m.ToggleReady(leader))
			require.NoError(b, m.ToggleReady(guest))
		}
	}
	require.NotZero(b, f.refresh(), "a browse that finds nothing measures nothing")
	return f
}

func (f browseFixture) refresh() int {
	entries := f.m.BrowseLobbies(f.browser, BrowseFilter{OnlyWithRoom: true, Limit: MaxBrowseLimit})
	return len(entries) + len(f.m.GamesOnOffer())
}

var churnRates = []time.Duration{0, time.Millisecond}

func churnName(every time.Duration) string {
	if every == 0 {
		return "none"
	}
	return every.String()
}

// The returned stop waits for the goroutine: goleak checks the package after benchmarks too.
func startChurn(tables []*Lobby, every time.Duration) (stop func()) {
	if every == 0 || len(tables) == 0 {
		return func() {}
	}
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Go(func() {
		tick := time.NewTicker(every)
		defer tick.Stop()
		for i := 0; ; i++ {
			select {
			case <-done:
				return
			case <-tick.C:
			}
			l := tables[(i/2)%len(tables)]
			_ = l.SetPrivate(l.Snapshot().Leader.Player, i%2 == 0)
		}
	})
	return func() {
		close(done)
		wg.Wait()
	}
}

func BenchmarkBrowse(b *testing.B) {
	for _, n := range []int{10, 100, 1000} {
		for _, churn := range churnRates {
			b.Run(fmt.Sprintf("lobbies=%d/churn=%s", n, churnName(churn)), func(b *testing.B) {
				f := newBrowseFixture(b, n)
				stop := startChurn(f.public, churn)
				defer stop()

				b.ReportAllocs()
				b.ResetTimer()
				b.RunParallel(func(pb *testing.PB) {
					for pb.Next() {
						f.refresh()
					}
				})
				b.StopTimer()
			})
		}
	}
}

func BenchmarkJoinUnderBrowse(b *testing.B) {
	const n = 1000
	for _, churn := range churnRates {
		b.Run(fmt.Sprintf("lobbies=%d/churn=%s", n, churnName(churn)), func(b *testing.B) {
			f := newBrowseFixture(b, n)
			f.m.joinLimiter = ratelimit.New(1_000_000, time.Microsecond)
			table, err := f.m.CreateLobby(benchPlayer(2*n+1), WithCardGame(benchGames[0]), WithPrivate(false))
			require.NoError(b, err)
			joiner := benchPlayer(2*n + 2)

			stopChurn := startChurn(f.public, churn)
			defer stopChurn()
			stopBrowsers := startBrowsers(f, max(runtime.GOMAXPROCS(0)-1, 1))
			defer stopBrowsers()

			b.ReportAllocs()
			for b.Loop() {
				if _, err := f.m.JoinLobbyByCode(b.Context(), table.Code(), joiner); err != nil {
					b.Fatal(err)
				}
				f.m.LeaveLobby(joiner)
			}
			b.StopTimer()
		})
	}
}

func startBrowsers(f browseFixture, count int) (stop func()) {
	done := make(chan struct{})
	var wg sync.WaitGroup
	for range count {
		wg.Go(func() {
			for {
				select {
				case <-done:
					return
				default:
				}
				f.refresh()
			}
		})
	}
	return func() {
		close(done)
		wg.Wait()
	}
}
