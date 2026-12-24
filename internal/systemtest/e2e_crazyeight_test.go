package systemtest

import (
	"testing"

	"github.com/Pieczasz/tty-cards/internal/catalog"
	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	crazyEightsSlug     = "crazy_eights"
	maxCrazyEightsSeats = 6
)

func crazyEightsModule(t *testing.T) game.Module {
	t.Helper()
	mod, ok := catalog.NewRegistry(catalog.Games).Module(crazyEightsSlug)
	require.True(t, ok, "catalog is missing crazy eights")
	return mod
}

func assertCrazyEightsDeck(t *testing.T, engine *game.Engine) {
	t.Helper()
	got := map[deck.Card]int{}
	engine.WithState(func(s *game.State) {
		add := func(cards []deck.Card) {
			for _, c := range cards {
				got[c]++
			}
		}
		if s.Deck != nil {
			add(s.Deck.Cards())
		}
		if s.Discard != nil {
			add(s.Discard.Cards())
		}
		for _, p := range s.Players {
			add(p.Cards)
		}
		for _, p := range s.LeftPlayers {
			add(p.Cards)
		}
	})
	want := map[deck.Card]int{}
	for _, c := range deck.Standard() {
		want[c]++
	}
	require.Equal(t, want, got, "crazy eights must conserve the standard deck")
}

func assertStandingsCover(t *testing.T, engine *game.Engine, stayed []*game.Player) {
	t.Helper()
	standings := engine.Standings()
	require.NotEmpty(t, standings)
	byID := map[string]game.Standing{}
	for _, s := range standings {
		require.NotNil(t, s.Player)
		byID[s.Player.ID] = s
	}
	for _, p := range stayed {
		s, ok := byID[p.ID]
		require.Truef(t, ok, "standings missing %s", p.ID)
		assert.Falsef(t, s.Left, "%s stayed and must not be marked left", p.Name)
	}
}

func TestCrazyEights_RankedMidGameLeaveFinalizes(t *testing.T) {
	t.Parallel()
	mod := crazyEightsModule(t)
	require.GreaterOrEqual(t, min(mod.MaxPlayers, maxCrazyEightsSeats), 4)
	manager, repo := newManager(t)
	l, engine, players := startFilledLobby(t, manager, crazyEightsSlug, 4, true)

	clockSteps(t, engine, 2)
	leaver := players[1]
	require.False(t, l.Snapshot().IsLeader(leaver))
	manager.LeaveLobby(leaver)
	assert.False(t, seatedAt(l, leaver))
	assertCrazyEightsDeck(t, engine)
	require.False(t, engine.IsFinished(), "the remaining seats still have a hand")

	playOutByClock(t, engine)
	require.Equal(t, game.EndReasonWin, engine.EndReason())
	assertCrazyEightsDeck(t, engine)

	stayed := []*game.Player{players[0], players[2], players[3]}
	assertStandingsCover(t, engine, stayed)
	requireLeft(t, engine, leaver.ID)

	match := repo.awaitOnlyMatch(t, manager, rankedMatch, mod.Name)
	assert.ElementsMatch(t, userIDs(players), match.userIDs())
}

func TestCrazyEights_DisconnectAndLeaveConservesDeck(t *testing.T) {
	t.Parallel()
	mod := crazyEightsModule(t)
	n := min(mod.MaxPlayers, maxCrazyEightsSeats)
	require.GreaterOrEqual(t, n, 4)
	manager, _ := newManager(t)
	l, engine, players := startFilledLobby(t, manager, crazyEightsSlug, n, false)
	assertCrazyEightsDeck(t, engine)

	gone := map[string]bool{}
	for point, idx := range []int{1, 2, 3} {
		clockSteps(t, engine, 2)
		p := players[idx]
		if point%2 == 0 {
			manager.DisconnectPlayer(t.Context(), p)
			require.Truef(t, seatedAt(l, p), "point %d: a dropped session keeps the seat", point)
			assertCrazyEightsDeck(t, engine)
			clockSteps(t, engine, 1)
			require.True(t, seatedAt(l, p), "grace has not given the seat up")
		}
		manager.LeaveLobby(p)
		require.Falsef(t, seatedAt(l, p), "point %d: leaving drops the seat", point)
		assertCrazyEightsDeck(t, engine)
		require.False(t, engine.IsFinished())
		gone[p.ID] = true
	}

	stayed := make([]*game.Player, 0, len(players)-len(gone))
	for _, p := range players {
		if !gone[p.ID] {
			stayed = append(stayed, p)
		}
	}
	playOutByClock(t, engine)
	require.Equal(t, game.EndReasonWin, engine.EndReason())
	assertCrazyEightsDeck(t, engine)
	assertStandingsCover(t, engine, stayed)
	for id := range gone {
		requireLeft(t, engine, id)
	}
}
