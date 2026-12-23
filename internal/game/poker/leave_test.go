package poker

import (
	"testing"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLeave_AfterBustingKeepsThePlaceEarned(t *testing.T) {
	t.Parallel()
	for name, leaves := range map[string]bool{"stays to watch": false, "leaves": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			engine := startTable(t, 4)
			t.Cleanup(engine.Close)
			busted := bustOneSeat(t, engine)
			if leaves {
				engine.RemovePlayer(busted)
			}
			require.NoError(t, engine.SubmitAction(engine.CurrentPlayerID(), ActionNextHand{}))
			quitter := engine.CurrentPlayerID()
			engine.RemovePlayer(quitter)

			standings := engine.Standings()

			require.Len(t, standings, 4)
			assert.Equal(t, game.Standing{Player: &game.Player{ID: busted}, Place: 3}, standings[2])
			assert.Equal(t, game.Standing{Player: &game.Player{ID: quitter}, Place: 4, Left: true}, standings[3])
		})
	}
}

func TestMatchStandings_ShowsAnEliminatedLeaverAsOutNotLeft(t *testing.T) {
	t.Parallel()
	engine := startTable(t, 3)
	t.Cleanup(engine.Close)
	busted := bustOneSeat(t, engine)
	engine.RemovePlayer(busted)

	engine.WithState(func(state *game.State) {
		for _, placing := range MatchStandings(state, busted) {
			assert.False(t, placing.Left, "%s", placing.PlayerID)
		}
	})
}

func TestLeave_AllInBeforeTheHandIsDecidedIsStillAForfeit(t *testing.T) {
	t.Parallel()
	engine := startTable(t, 3)
	t.Cleanup(engine.Close)
	shover := engine.CurrentPlayerID()
	require.NoError(t, engine.SubmitAction(shover, ActionAllIn{}))
	engine.RemovePlayer(shover)
	finishHandWith(t, engine, ActionAllIn{}, ActionFold{})

	standings := engine.Standings()

	assert.Equal(t, game.Standing{Player: &game.Player{ID: shover}, Place: 3, Left: true}, standings[2])
}

func TestLeave_WhenTheBoardCannotBeDealtTheTableEndsUnrated(t *testing.T) {
	t.Parallel()
	engine := startTable(t, 3)
	t.Cleanup(engine.Close)
	for range 2 {
		require.NoError(t, engine.SubmitAction(engine.CurrentPlayerID(), ActionCall{}))
	}
	engine.WithState(func(state *game.State) { state.Deck = deck.New(nil) })

	engine.RemovePlayer(engine.CurrentPlayerID())

	assert.Equal(t, game.EndReasonRulesError, engine.EndReason())
}

func bustOneSeat(t *testing.T, engine *game.Engine) string {
	t.Helper()
	finishHandWith(t, engine, ActionFold{}, ActionFold{}, ActionFold{})
	busted := "p2"
	engine.WithState(func(state *game.State) {
		extra := state.Extra.(*State)
		loser, winner := extra.Seats[busted], extra.Seats["p1"]
		winner.Chips += loser.Chips
		loser.Chips, loser.BustedAtHand = 0, extra.HandNumber
	})
	return busted
}

func finishHandWith(t *testing.T, engine *game.Engine, actions ...game.Action) {
	t.Helper()
	for _, action := range actions {
		if readExtra(t, engine, (*State).HandComplete) {
			return
		}
		require.NoError(t, engine.SubmitAction(engine.CurrentPlayerID(), action))
	}
	require.True(t, readExtra(t, engine, (*State).HandComplete))
}
