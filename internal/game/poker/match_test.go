package poker

import (
	"fmt"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/game/gametest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMatch_ChipsAndButtonCarryIntoTheNextHand(t *testing.T) {
	t.Parallel()
	engine := startTable(t, 3)
	t.Cleanup(engine.Close)

	firstDealer := readExtra(t, engine, func(e *State) int { return e.DealerIndex })

	for range 3 {
		if readExtra(t, engine, (*State).HandComplete) {
			break
		}
		require.NoError(t, engine.SubmitAction(engine.CurrentPlayerID(), ActionFold{}))
	}

	require.True(t, readExtra(t, engine, (*State).HandComplete))
	require.False(t, engine.IsFinished())
	won := readExtra(t, engine, stacks)

	require.NoError(t, engine.SubmitAction(engine.CurrentPlayerID(), ActionNextHand{}))

	withExtra(t, engine, func(next *State) {
		assert.Equal(t, 2, next.HandNumber)
		assert.NotEqual(t, firstDealer, next.DealerIndex, "the button moves on between hands")
		for id, want := range won {
			assert.Equal(t, want, next.Seats[id].Chips+next.Seats[id].Bet,
				"player %s must start the hand with what they finished the last one with", id)
		}
	})

	engine.WithState(func(s *game.State) {
		for _, p := range s.Players {
			assert.Len(t, p.Cards, 2, "every funded player is dealt a fresh hand")
		}
	})
}

func TestStandings_LeavingForfeitsTheMatchButNotTheChipsWon(t *testing.T) {
	t.Parallel()
	engine := startTable(t, 3)
	t.Cleanup(engine.Close)

	engine.WithState(func(s *game.State) {
		extra := gametest.Extra[*State](t, s)
		extra.Seats["p1"].Chips = 700
		extra.Seats["p2"].Chips = 1600
		extra.Seats["p3"].Chips = 700
		extra.handStartChips = chipsInPlay(extra)
	})

	engine.RemovePlayer("p2")
	assert.Equal(t, []string{"p1", "p3", "p2"}, standingIDs(engine),
		"the chip leader drops behind both players still at the table")

	engine.RemovePlayer("p3")
	assert.Equal(t, []string{"p1", "p2", "p3"}, standingIDs(engine),
		"between leavers the bigger stack still places higher")

	assert.Equal(t, "p1", engine.Snapshot().WinnerName, "the last player standing wins the match")
}

func TestMatch_NextHandRejectedWhileTheHandIsLive(t *testing.T) {
	t.Parallel()
	engine := startTable(t, 2)
	t.Cleanup(engine.Close)

	err := engine.SubmitAction(engine.CurrentPlayerID(), ActionNextHand{})
	assert.ErrorContains(t, err, "still being played")
}

func TestFinishHand(t *testing.T) {
	t.Parallel()

	t.Run("parks the turn on the next dealer", func(t *testing.T) {
		t.Parallel()
		state := createTestState()
		extra := gametest.Extra[*State](t, state)
		extra.HandNumber, extra.HandsTotal = 1, HandsPerMatch
		extra.DealerIndex = 0

		finishHand(state, extra)

		assert.False(t, extra.MatchComplete)
		require.NotNil(t, state.OverrideNextTurn)
		assert.Equal(t, 1, *state.OverrideNextTurn, "seat after the button deals next")
	})

	t.Run("ends the match once the hands run out", func(t *testing.T) {
		t.Parallel()
		state := createTestState()
		extra := gametest.Extra[*State](t, state)
		extra.HandNumber, extra.HandsTotal = HandsPerMatch, HandsPerMatch

		finishHand(state, extra)

		assert.True(t, extra.MatchComplete)
		assert.True(t, (&Rules{}).CheckWinCondition(state))
	})

	t.Run("ends the match once one player holds every chip", func(t *testing.T) {
		t.Parallel()
		state := createTestState()
		extra := gametest.Extra[*State](t, state)
		extra.HandNumber, extra.HandsTotal = 1, HandsPerMatch
		extra.Seats = seatsWithChips(map[string]uint{"p1": 3000, "p2": 0, "p3": 0})

		finishHand(state, extra)

		assert.True(t, extra.MatchComplete)
		assert.Equal(t, "p1", (&Rules{}).Standings(state)[0].Player.ID, "the biggest stack wins the match")
	})
}

func tableWithChips(stacks ...uint) (*game.State, *State) {
	players := make([]*game.Player, 0, len(stacks))
	extra := &State{
		SmallBlind: DefaultSmallBlind,
		BigBlind:   DefaultBigBlind,
		HandsTotal: HandsPerMatch,
		Table:      make([]deck.Card, 0, BoardSize),
		Seats:      make(map[string]*Seat, len(stacks)),
	}
	for i, chips := range stacks {
		id := fmt.Sprintf("p%d", i)
		players = append(players, &game.Player{ID: id})
		extra.Seats[id] = &Seat{Chips: chips}
	}
	extra.handStartChips = chipsInPlay(extra)
	state := game.NewState(&Rules{}, players, deck.Standard())
	state.Extra = extra
	state.Phase = game.Playing
	return state, extra
}

func TestBeginHand_ShortBlindsDoNotMakeTheTableLookHeadsUp(t *testing.T) {
	t.Parallel()
	state, extra := tableWithChips(1000, 20, 30, 1470)

	require.NoError(t, beginHand(state, extra, 0))

	assert.Equal(t, state.Players[1].ID, extra.dealt.smallBlind)
	assert.Equal(t, state.Players[2].ID, extra.dealt.bigBlind)
	assert.Equal(t, 3, state.CurrentTurn, "the seat after the big blind is under the gun, not the button")
}

func TestBeginHandOrFinish_ClosesAHandTheDealAlreadyFinished(t *testing.T) {
	t.Parallel()
	state, extra := tableWithChips(20, 20)

	require.NoError(t, beginHandOrFinish(state, extra, 0))

	require.True(t, extra.HandComplete(), "nobody could act, so the board ran out")
	assert.Equal(t, PhaseShowdown, extra.Phase, "the hand was closed, not left hanging")
	assert.NotEmpty(t, extra.Winners, "somebody took the chips")
	if extra.MatchComplete {
		assert.True(t, (&Rules{}).CheckWinCondition(state))
	} else {
		require.NotNil(t, state.OverrideNextTurn, "a live match needs a dealer for NextHand")
		assert.Equal(t, *state.OverrideNextTurn, state.CurrentTurn)
	}
}

func TestBeginHand_ABlindThatCoversTheOtherAllInRunsTheBoardOutWithNobodyOnTurn(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name             string
		button, bigBlind uint
	}{
		{name: "the big blind is all-in for less than the small blind", button: 1990, bigBlind: 10},
		{name: "the small blind is all-in for less than the big blind", button: 20, bigBlind: 1980},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			state, extra := tableWithChips(tt.button, tt.bigBlind)
			atStake := min(tt.button, tt.bigBlind)

			require.NoError(t, beginHandOrFinish(state, extra, 0))

			require.True(t, extra.HandComplete(), "neither seat has a decision to make")
			assert.True(t, extra.ReachedShowdown, "the hand is shown down, not folded")
			assert.Len(t, extra.Table, BoardSize)
			button, bigBlind := extra.Seats["p0"].Chips, extra.Seats["p1"].Chips
			assert.Equal(t, tt.button+tt.bigBlind, button+bigBlind)
			assert.GreaterOrEqual(t, button, tt.button-atStake, "the button risks only what the big blind can match")
			assert.GreaterOrEqual(t, bigBlind, tt.bigBlind-atStake, "the big blind risks only what the button can match")
		})
	}
}

func TestStandings_BustedPlayersRankByHowLongTheyLasted(t *testing.T) {
	t.Parallel()
	state, extra := tableWithChips(3000, 0, 0)
	extra.HandNumber, extra.HandsTotal = HandsPerMatch, HandsPerMatch
	extra.Seats["p1"].BustedAtHand, extra.Seats["p2"].BustedAtHand = 2, 9

	standings := (&Rules{}).Standings(state)

	assert.Equal(t, []string{"p0", "p2", "p1"},
		[]string{standings[0].Player.ID, standings[1].Player.ID, standings[2].Player.ID})
}

func TestFinishHand_StampsTheHandAPlayerWentOutOn(t *testing.T) {
	t.Parallel()
	state, extra := tableWithChips(3000, 0, 500)
	extra.HandNumber, extra.HandsTotal = 4, HandsPerMatch

	finishHand(state, extra)

	assert.Equal(t, map[string]int{"p1": 4}, bustedAt(extra))

	extra.HandNumber = 5
	extra.Seats["p2"].Chips = 0
	extra.handStartChips = chipsInPlay(extra)
	finishHand(state, extra)
	assert.Equal(t, map[string]int{"p1": 4, "p2": 5}, bustedAt(extra))
}

func bustedAt(extra *State) map[string]int {
	out := map[string]int{}
	for id, seat := range extra.Seats {
		if seat.BustedAtHand > 0 {
			out[id] = seat.BustedAtHand
		}
	}
	return out
}

func TestFoldedOutHand_IsNotShownDown(t *testing.T) {
	t.Parallel()
	engine := startTable(t, 3)
	t.Cleanup(engine.Close)

	for range 3 {
		if readExtra(t, engine, (*State).HandComplete) {
			break
		}
		require.NoError(t, engine.SubmitAction(engine.CurrentPlayerID(), ActionFold{}))
	}

	withExtra(t, engine, func(extra *State) {
		require.True(t, extra.HandComplete())
		assert.False(t, extra.ReachedShowdown, "nobody called, so nobody has to show")
	})
}

func TestShowdown_MarksTheHandAsShownDown(t *testing.T) {
	t.Parallel()
	engine := startTable(t, 3)
	t.Cleanup(engine.Close)

	for range 10 {
		if readExtra(t, engine, (*State).HandComplete) {
			break
		}
		require.NoError(t, engine.SubmitAction(engine.CurrentPlayerID(), ActionAllIn{}))
	}

	withExtra(t, engine, func(extra *State) {
		require.True(t, extra.HandComplete())
		assert.True(t, extra.ReachedShowdown, "an all-in board that runs out is shown down")
	})
}

func TestBeginHand_BustedPlayerSitsOut(t *testing.T) {
	t.Parallel()
	state := createTestState()
	extra := gametest.Extra[*State](t, state)
	extra.HandsTotal = HandsPerMatch
	extra.Seats["p2"].Chips = 0

	require.NoError(t, beginHand(state, extra, 0))

	assert.True(t, extra.Seats["p2"].Folded, "a busted player is folded for the rest of the match")
	assert.Empty(t, state.Players[1].Cards, "a busted player is not dealt in")
	assert.NotEqual(t, "p2", extra.dealt.smallBlind)
	assert.NotEqual(t, "p2", extra.dealt.bigBlind)
	assert.NotEqual(t, 1, state.CurrentTurn, "the turn cursor skips the empty seat")
}

func TestBeginHand_AnEarlierLeaverStaysFolded(t *testing.T) {
	t.Parallel()
	state, extra := tableWithChips(1000, 1000, 1000)
	leaver := state.Players[2]
	leaver.Cards = []deck.Card{{Rank: deck.Nine, Suit: deck.Clubs}, {Rank: deck.Four, Suit: deck.Hearts}}
	state.Players = state.Players[:2]
	state.LeftPlayers = []*game.Player{leaver}
	extra.Seats[leaver.ID].Folded = true

	require.NoError(t, beginHand(state, extra, 0))

	assert.True(t, extra.Seats[leaver.ID].Folded, "a leaver is not dealt back in")
	extra.ReachedShowdown = true
	for _, s := range SeatsFor(state, "p0") {
		assert.NotEqual(t, leaver.ID, s.PlayerID, "an earlier leaver is shown at a later showdown")
	}
}

func TestBeginHand_AShortBigBlindDoesNotLowerTheBringIn(t *testing.T) {
	t.Parallel()
	state, extra := tableWithChips(1000, 1000, 30)
	rules := &Rules{}

	require.NoError(t, beginHand(state, extra, 0))

	require.Equal(t, 0, state.CurrentTurn, "the seat after the big blind is under the gun")
	assert.Equal(t, uint(30), extra.Seats["p2"].Bet, "the short blind posts what it has")
	assert.True(t, extra.Seats["p2"].AllIn, "and is all-in for it")
	assert.Equal(t, DefaultBigBlind, extra.CurrentBet, "the bring-in is still a full big blind")
	assert.Equal(t, DefaultBigBlind, extra.ToCall("p0"))

	require.ErrorContains(t, rules.ValidateAction(state, ActionRaiseTo{Amount: 99}),
		"minimum raise is 50", "a raise under a full blind on top of the bring-in is not one")
	require.NoError(t, rules.ValidateAction(state, ActionRaiseTo{Amount: 100}))
}

func TestValidateAction_RaiseIsCappedByTheLargestOpponentStack(t *testing.T) {
	t.Parallel()
	state, extra := tableWithChips(1000, 20, 300)
	rules := &Rules{}

	require.NoError(t, beginHand(state, extra, 0))
	require.Equal(t, 0, state.CurrentTurn)

	require.NoError(t, rules.ValidateAction(state, ActionRaiseTo{Amount: 300}))
	require.ErrorContains(t, rules.ValidateAction(state, ActionRaiseTo{Amount: 301}),
		"no opponent can call more than 300")
	require.NoError(t, rules.ValidateAction(state, ActionAllIn{}))
}

func standingIDs(engine *game.Engine) []string {
	standings := engine.Standings()
	ids := make([]string, len(standings))
	for i, s := range standings {
		ids[i] = s.Player.ID
	}
	return ids
}

func TestChipConservation_LogsThroughTheTableLogger(t *testing.T) {
	t.Parallel()
	sink := &gametest.LogSink{}
	engine := game.NewEngine(&Rules{}, []*game.Player{{ID: "p1"}, {ID: "p2"}},
		game.WithLogger(sink.Logger()))

	require.NoError(t, engine.Start())
	t.Cleanup(engine.Close)

	withExtra(t, engine, func(extra *State) { extra.Seats["p1"].Chips++ })
	err := engine.SubmitAction(engine.CurrentPlayerID(), ActionFold{})
	require.Error(t, err)
	assert.Equal(t, game.EndReasonRulesError, engine.EndReason(), "a broken pot ends the match")
	assert.True(t, engine.IsFinished())

	recs := sink.Records(t)
	require.Len(t, recs, 1)
	assert.Contains(t, recs[0]["error"], "poker chip conservation broken")
	assert.Equal(t, gametest.SinkLobby, recs[0]["lobby"])
}

func TestChipConservation_AZeroBaselineIsNotExempt(t *testing.T) {
	t.Parallel()
	extra := &State{Seats: seatsWithChips(map[string]uint{"a": 100, "b": 100})}

	require.ErrorIs(t, checkChipConservation(extra), errChipsBroken)
}

func TestChipConservation_APotNobodyWonEndsTheMatch(t *testing.T) {
	t.Parallel()
	extra := &State{Seats: seatsWithChips(map[string]uint{"a": 100, "b": 100}), Pool: 50, handStartChips: 250}

	require.ErrorIs(t, checkChipConservation(extra), errChipsInPot)
}
