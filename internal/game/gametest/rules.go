//nolint:thelper // the case functions are subtest bodies, not helpers: a failure belongs on their own line
package gametest

import (
	"fmt"
	"log/slog"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/game"

	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"
)

type Game struct {
	game.Module
	Moves func(t *rapid.T, state *game.State) []game.Action
	// CardsLeavePlay turns off the card count, for rules that burn, fold or win cards out of play.
	CardsLeavePlay bool
}

const (
	clockOnlySteps = 5000
	soakSteps      = 200
	leaveOdds      = 20
	leaveEndsOdds  = 200
)

func RunRules(t *testing.T, g Game) {
	t.Helper()
	cases := []struct {
		name string
		run  func(t *testing.T, g Game)
	}{
		{"a match played by the clock alone ends", clockOnlyMatchEnds},
		{"another game's move is refused", foreignMoveIsRefused},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			c.run(t, g)
		})
	}
}

func clockOnlyMatchEnds(t *testing.T, g Game) {
	rapid.Check(t, func(rt *rapid.T) {
		engine := g.table(rt, g.drawSeats(rt))
		defer engine.Close()

		for step := range clockOnlySteps {
			if engine.IsFinished() {
				requireStandingsShape(rt, engine)
				return
			}
			id := engine.CurrentPlayerID()
			var act game.Action
			engine.WithState(func(s *game.State) { act = timeoutMove(rt, s, step) })
			require.NoError(rt, engine.SubmitAction(id, act), "step %d: %s", step, act.Name())
		}
		rt.Fatalf("a table played by the clock alone was still going after %d moves", clockOnlySteps)
	})
}

func foreignMoveIsRefused(t *testing.T, g Game) {
	engine := g.table(t, g.MinPlayers)
	t.Cleanup(engine.Close)

	engine.WithState(func(s *game.State) {
		require.ErrorIs(t, s.Rules.ValidateAction(s, ForeignAction{}), game.ErrUnknownAction)
		require.ErrorIs(t, s.Rules.ApplyAction(s, ForeignAction{}), game.ErrUnknownAction)
	})
}

func SoakAmongRandomMoves(t *testing.T, g Game) {
	t.Helper()
	rapid.Check(t, func(rt *rapid.T) {
		engine := g.table(rt, g.drawSeats(rt))
		defer engine.Close()
		// rapid's own ranges favour small numbers, and would end most tables within a few moves.
		luck := rand.New(rand.NewPCG(rapid.Uint64().Draw(rt, "leave seed"), 0)) //nolint:gosec // G404: not a secret
		dealt := cardsOnTheTable(engine)

		for step := 0; step < soakSteps && !engine.IsFinished(); step++ {
			if leaver, ok := g.drawLeaver(luck, engine); ok {
				engine.RemovePlayer(leaver)
				g.requireNoCardLost(rt, engine, dealt, "after "+leaver+" left")
				continue
			}
			id := engine.CurrentPlayerID()
			var legal []game.Action
			engine.WithState(func(s *game.State) { legal = g.legalMoves(rt, s, step) })
			act := rapid.SampledFrom(legal).Draw(rt, fmt.Sprintf("move%d", step))
			require.NoError(rt, engine.SubmitAction(id, act), "step %d: %s", step, act.Name())
			g.requireNoCardLost(rt, engine, dealt, "after "+act.Name())
		}
		requireStandingsShape(rt, engine)
	})
}

func (g Game) requireNoCardLost(t TB, engine *game.Engine, dealt int, when string) {
	t.Helper()
	if g.CardsLeavePlay || engine.IsFinished() {
		return
	}
	require.Equal(t, dealt, cardsOnTheTable(engine),
		"cards in the stock, the discard and the hands %s: OnPlayerLeave has to put a leaver's hand back", when)
}

func cardsOnTheTable(engine *game.Engine) (total int) {
	engine.WithState(func(s *game.State) { total = CardsInPlay(s) })
	return total
}

func (g Game) table(t TB, n int) *game.Engine {
	t.Helper()
	players := make([]*game.Player, n)
	for i := range players {
		players[i] = &game.Player{ID: fmt.Sprintf("p%d", i+1)}
	}
	engine := game.NewEngine(g.Factory(), players, game.WithTurnTimeout(0), game.WithLogger(slog.New(slog.DiscardHandler)))
	require.NoError(t, engine.Start())
	return engine
}

func (g Game) drawSeats(t *rapid.T) int {
	return rapid.IntRange(g.MinPlayers, g.MaxPlayers).Draw(t, "players")
}

func (g Game) drawLeaver(luck *rand.Rand, engine *game.Engine) (string, bool) {
	seats := engine.Snapshot().Players
	odds := leaveOdds
	if len(seats) <= g.MinPlayers {
		odds = leaveEndsOdds
	}
	if luck.IntN(odds) != 0 {
		return "", false
	}
	return seats[luck.IntN(len(seats))].ID, true
}

func (g Game) legalMoves(t *rapid.T, s *game.State, step int) []game.Action {
	legal := []game.Action{timeoutMove(t, s, step)}
	require.ErrorIs(t, s.Rules.ValidateAction(s, ForeignAction{}), game.ErrUnknownAction, "step %d", step)
	for _, m := range g.Moves(t, s) {
		if s.Rules.ValidateAction(s, m) == nil {
			legal = append(legal, m)
		}
	}
	return legal
}

func timeoutMove(t TB, s *game.State, step int) game.Action {
	t.Helper()
	act := s.Rules.TimeoutAction(s)
	require.NotNil(t, act, "step %d: no timeout move for the seat on turn", step)
	require.NoError(t, s.Rules.ValidateAction(s, act), "step %d: the timeout move %s is not legal", step, act.Name())
	return act
}

func requireStandingsShape(t TB, engine *game.Engine) {
	t.Helper()
	engine.WithState(func(s *game.State) { checkStandings(t, s, s.Rules.Standings(s)) })
}

func checkStandings(t TB, s *game.State, standings []game.Placement) {
	t.Helper()
	everyone := slices.Concat(s.Players, s.LeftPlayers)
	require.Len(t, standings, len(everyone), "standings rank everyone who sat down, the leavers included")
	requireEveryoneRankedOnce(t, everyone, standings)
	requirePlacesInOrder(t, standings)
	requireForfeitsBelowFinishers(t, s.LeftPlayers, standings)
}

func requireEveryoneRankedOnce(t TB, everyone []*game.Player, standings []game.Placement) {
	t.Helper()
	ranked := make(map[string]bool, len(standings))
	for i, st := range standings {
		require.NotNil(t, st.Player, "standing %d names nobody", i)
		require.False(t, ranked[st.Player.ID], "%s is ranked twice", st.Player.ID)
		ranked[st.Player.ID] = true
	}
	for _, p := range everyone {
		require.True(t, ranked[p.ID], "%s sat down and is missing from the standings", p.ID)
	}
}

func requirePlacesInOrder(t TB, standings []game.Placement) {
	t.Helper()
	for i, st := range standings {
		if i == 0 {
			require.Equal(t, 1, st.Place, "places start at 1")
			continue
		}
		prev := standings[i-1]
		require.True(t, st.Place == prev.Place || st.Place == i+1,
			"%s is placed %d after %d at position %d: a place is shared or is its position", st.Player.ID, st.Place, prev.Place, i+1)
	}
}

func requireForfeitsBelowFinishers(t TB, leavers []*game.Player, standings []game.Placement) {
	t.Helper()
	left := make(map[string]bool, len(leavers))
	for _, p := range leavers {
		left[p.ID] = true
	}
	for _, st := range standings {
		require.False(t, st.PlayedOut && !left[st.Player.ID], "%s played out without leaving", st.Player.ID)
		if st.PlayedOut {
			delete(left, st.Player.ID)
		}
	}
	for i := 1; i < len(standings); i++ {
		prev, st := standings[i-1], standings[i]
		require.False(t, left[prev.Player.ID] && !left[st.Player.ID], "leaver %s ranks above finisher %s", prev.Player.ID, st.Player.ID)
		require.False(t, left[st.Player.ID] && !left[prev.Player.ID] && st.Place == prev.Place,
			"leaver %s shares a place with finisher %s", st.Player.ID, prev.Player.ID)
	}
}
