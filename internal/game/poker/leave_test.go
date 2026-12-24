package poker

import (
	"testing"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/game/gametest"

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

func TestAfterPlayerRemoved_LeavesTheCursorOnARealSeat(t *testing.T) {
	t.Parallel()

	for _, victim := range []string{"a", "b", "c"} {
		t.Run("removing "+victim, func(t *testing.T) {
			t.Parallel()
			engine := game.NewEngine(&Rules{},
				[]*game.Player{{ID: "a"}, {ID: "b"}, {ID: "c"}})

			t.Cleanup(engine.Close)
			require.NoError(t, engine.Start())

			engine.RemovePlayer(victim)

			engine.WithState(func(s *game.State) {
				assert.GreaterOrEqual(t, s.CurrentTurn, 0)
				assert.Less(t, s.CurrentTurn, len(s.Players))
			})
		})
	}
}

func TestLeave_NonCurrentPlayerKeepsTurn(t *testing.T) {
	t.Parallel()
	rules := &Rules{}
	players := []*game.Player{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	engine := game.NewEngine(rules, players)
	require.NoError(t, engine.Start())

	current := engine.CurrentPlayerID()
	engine.RemovePlayer(otherThan(current))

	require.False(t, engine.IsFinished(), "two players remain")
	assert.Equal(t, current, engine.CurrentPlayerID(), "the non-leaver's turn must not be stolen by a stale index")

	withExtra(t, engine, func(extra *State) {
		assert.GreaterOrEqual(t, extra.DealerIndex, 0)
		assert.Less(t, extra.DealerIndex, 2)
	})
	actCurrent(t, engine)
}

func TestLeave_CurrentPlayerPassesTurnToValidActor(t *testing.T) {
	t.Parallel()
	rules := &Rules{}
	players := []*game.Player{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	engine := game.NewEngine(rules, players)
	require.NoError(t, engine.Start())

	current := engine.CurrentPlayerID()
	engine.RemovePlayer(current)

	require.False(t, engine.IsFinished(), "two players remain")
	next := engine.CurrentPlayerID()
	assert.NotEqual(t, current, next)
	assert.Contains(t, []string{"a", "b", "c"}, next)
	actCurrent(t, engine)
}

func TestLeave_FoldsAndAwardsPot(t *testing.T) {
	t.Parallel()
	engine := startHeadsUp(t)
	leaver := engine.CurrentPlayerID()
	other := "p1"
	if leaver == "p1" {
		other = "p2"
	}

	engine.RemovePlayer(leaver)
	assert.True(t, engine.IsFinished())
	withExtra(t, engine, func(extra *State) {
		assert.True(t, extra.HandComplete())
		assert.Equal(t, uint(0), extra.Pool)
		assert.Greater(t, extra.Seats[other].Chips, DefaultStack)
	})
}

func TestLeave_AnAllInLeaverKeepsTheHandOpen(t *testing.T) {
	t.Parallel()
	engine := startHeadsUp(t)
	shover := engine.CurrentPlayerID()
	require.NoError(t, engine.SubmitAction(shover, ActionAllIn{}))
	caller := engine.CurrentPlayerID()
	require.NotEqual(t, shover, caller)

	engine.RemovePlayer(shover)

	require.False(t, engine.IsFinished(), "the shove is still live")
	assert.Equal(t, caller, engine.CurrentPlayerID(), "and the caller decides on it")
}

func TestLeave_MultiwayContinues(t *testing.T) {
	t.Parallel()
	rules := &Rules{}
	players := []*game.Player{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	engine := game.NewEngine(rules, players)
	require.NoError(t, engine.Start())

	engine.RemovePlayer("b")
	assert.False(t, engine.IsFinished())
	engine.WithState(func(s *game.State) {
		assert.True(t, gametest.Extra[*State](t, s).Seats["b"].Folded)
		assert.Len(t, s.Players, 2)
	})
}

func TestLeave_AllInPlayerStaysInThePot(t *testing.T) {
	t.Parallel()
	engine := startTable(t, 3)
	t.Cleanup(engine.Close)

	shover := engine.CurrentPlayerID()
	engine.WithState(func(s *game.State) {
		extra := gametest.Extra[*State](t, s)
		extra.Seats[shover].Chips = 100
		extra.handStartChips = extra.chipsInPlay()
	})

	require.NoError(t, engine.SubmitAction(shover, ActionAllIn{}))
	for range 2 {
		require.NoError(t, engine.SubmitAction(engine.CurrentPlayerID(), ActionCall{}))
	}

	withExtra(t, engine, func(extra *State) {
		require.True(t, extra.Seats[shover].AllIn)
		require.False(t, extra.HandComplete(), "two players with chips behind keep the hand alive")
	})

	engine.RemovePlayer(shover)
	assert.False(t, readExtra(t, engine, func(e *State) bool { return e.Seats[shover].Folded }),
		"an all-in player has nothing left to fold")

	for range 20 {
		if engine.IsFinished() || readExtra(t, engine, (*State).HandComplete) {
			break
		}
		actCurrent(t, engine)
	}

	withExtra(t, engine, func(extra *State) {
		require.True(t, extra.HandComplete())
		require.NotEmpty(t, extra.Pots)
		assert.Contains(t, extra.Pots[0].Eligible, shover,
			"the all-in leaver still contests the pot they paid for")
	})
}

func TestLeave_HeadsUpAllInDoesNotForfeit(t *testing.T) {
	t.Parallel()
	engine := startHeadsUp(t)
	t.Cleanup(engine.Close)

	shover := engine.CurrentPlayerID()
	engine.WithState(func(s *game.State) {
		extra := gametest.Extra[*State](t, s)
		extra.Seats[shover].Chips = 100
		extra.handStartChips = extra.chipsInPlay()
	})
	require.NoError(t, engine.SubmitAction(shover, ActionAllIn{}))
	engine.RemovePlayer(shover)

	require.False(t, engine.IsFinished(), "the last seat still decides call/fold")
	require.NoError(t, engine.SubmitAction(engine.CurrentPlayerID(), ActionCall{}))

	withExtra(t, engine, func(extra *State) {
		require.True(t, extra.HandComplete())
		require.NotEmpty(t, extra.Pots)
		assert.Contains(t, extra.Pots[0].Eligible, shover)
		assert.Zero(t, extra.Pool, "every chip left the pool")
	})
}

func TestLeave_TheButtonStillAddressesARealSeat(t *testing.T) {
	t.Parallel()

	for _, which := range []string{"button", "small blind", "big blind"} {
		t.Run("the "+which+" leaves mid-hand", func(t *testing.T) {
			t.Parallel()
			engine := startTable(t, 4)
			t.Cleanup(engine.Close)

			var victim string
			engine.WithState(func(s *game.State) {
				dealt := gametest.Extra[*State](t, s).dealt
				victim = map[string]string{
					"button": dealt.dealer, "small blind": dealt.smallBlind, "big blind": dealt.bigBlind,
				}[which]
			})

			engine.RemovePlayer(victim)

			engine.WithState(func(s *game.State) {
				n, button := len(s.Players), gametest.Extra[*State](t, s).DealerIndex
				assert.GreaterOrEqual(t, button, 0)
				assert.Less(t, button, n)
				assert.GreaterOrEqual(t, s.CurrentTurn, 0)
				assert.Less(t, s.CurrentTurn, n)
			})
		})
	}
}

func TestLeave_BetweenHandsReParksTheDealer(t *testing.T) {
	t.Parallel()
	engine := startTable(t, 3)
	t.Cleanup(engine.Close)

	for !readExtra(t, engine, (*State).HandComplete) {
		id := engine.CurrentPlayerID()
		require.NoError(t, engine.SubmitAction(id, ActionFold{}))
	}
	chipsBefore := readExtra(t, engine, (*State).chipsInPlay)

	engine.RemovePlayer(engine.CurrentPlayerID())

	require.False(t, engine.IsFinished(), "two funded seats still have a match to play")
	withExtra(t, engine, func(extra *State) {
		assert.Zero(t, extra.Pool, "the pot was already paid")
		assert.Equal(t, chipsBefore, extra.chipsInPlay(), "a leave between hands moves no chips")
	})
	require.NoError(t, engine.SubmitAction(engine.CurrentPlayerID(), ActionNextHand{}),
		"the re-parked dealer can still deal")
}

func TestLeave_TheOnlyPlayerWithChipsBehindStillPaysTheAllIns(t *testing.T) {
	t.Parallel()
	players := []*game.Player{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	state := game.NewState(&Rules{}, players, deck.Standard())
	state.Phase = game.Playing
	extra := &State{
		Phase: PhaseFlop,
		Table: []deck.Card{
			card(deck.Two, deck.Clubs), card(deck.Five, deck.Diamonds), card(deck.Seven, deck.Hearts),
		},
		Seats: map[string]*Seat{
			"a": {Contributed: 300, AllIn: true, Acted: true},
			"b": {Contributed: 300, AllIn: true, Acted: true},
			"c": {Chips: 400, Contributed: 300, Acted: true},
		},
		Pool: 900,
	}
	extra.handStartChips = extra.chipsInPlay()
	state.Extra = extra
	state.Deck.Shuffle()
	rules := &Rules{}

	rules.OnPlayerLeave(state, "c")
	state.Players = state.Players[:2]
	state.LeftPlayers = []*game.Player{players[2]}
	outcome, err := rules.AfterPlayerRemoved(state, 2)

	require.NoError(t, err)
	assert.Equal(t, game.LeaveSettled, outcome, "a closed hand holds nobody")
	assert.True(t, extra.HandComplete())
	assert.Len(t, extra.Table, BoardSize, "the board ran out for the two all-ins")
	assert.Zero(t, extra.Pool)
	assert.Equal(t, uint(900), extra.Seats["a"].Chips+extra.Seats["b"].Chips,
		"the departed player's called chips stay in the pot")
	assert.Equal(t, uint(400), extra.Seats["c"].Chips, "leaving forfeits the pot, not the stack behind it")
}

func TestLeave_TheLastSeatAbleToBetIsNotAskedToCheckAgainstAllIns(t *testing.T) {
	t.Parallel()
	players := []*game.Player{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	state := game.NewState(&Rules{}, players, deck.Standard())
	state.Phase = game.Playing
	extra := &State{
		Phase: PhaseFlop,
		Table: []deck.Card{
			card(deck.Two, deck.Clubs), card(deck.Five, deck.Diamonds), card(deck.Seven, deck.Hearts),
		},
		Seats: map[string]*Seat{
			"a": {Contributed: 300, AllIn: true},
			"b": {Chips: 400, Contributed: 300},
			"c": {Chips: 400, Contributed: 300},
		},
		Pool: 900,
	}
	extra.handStartChips = extra.chipsInPlay()
	state.Extra = extra
	state.Deck.Shuffle()
	state.CurrentTurn = 1
	rules := &Rules{}

	rules.OnPlayerLeave(state, "c")
	state.Players = state.Players[:2]
	state.LeftPlayers = []*game.Player{players[2]}
	outcome, err := rules.AfterPlayerRemoved(state, 2)

	require.NoError(t, err)
	assert.Equal(t, game.LeaveSettled, outcome)
	assert.True(t, extra.HandComplete(), "b has nobody left to bet against")
	assert.Len(t, extra.Table, BoardSize)
	assert.Equal(t, uint(1300), extra.Seats["a"].Chips+extra.Seats["b"].Chips)
}

func TestLeave_LastSeatedPaysAllInLeavers(t *testing.T) {
	t.Parallel()
	engine := startHeadsUp(t)
	t.Cleanup(engine.Close)

	shover := engine.CurrentPlayerID()
	engine.WithState(func(s *game.State) {
		extra := gametest.Extra[*State](t, s)
		extra.Seats[shover].Chips = 100
		extra.handStartChips = extra.chipsInPlay()
	})
	require.NoError(t, engine.SubmitAction(shover, ActionAllIn{}))
	engine.RemovePlayer(shover)

	remaining := engine.CurrentPlayerID()
	require.NotEmpty(t, remaining)
	engine.RemovePlayer(remaining)

	withExtra(t, engine, func(extra *State) {
		assert.Zero(t, extra.Pool, "all-in leaver must be paid before the empty table ends")
		assert.True(t, extra.HandComplete())
		assert.NotZero(t, extra.Seats[shover].Chips+extra.Seats[remaining].Chips,
			"somebody was paid the pot")
	})
}

func TestLeave_ForfeitsTheLeaversUncalledChips(t *testing.T) {
	t.Parallel()

	t.Run("the big blind leaves facing the small blind", func(t *testing.T) {
		t.Parallel()
		engine := startHeadsUp(t)
		sb := engine.CurrentPlayerID()
		bb := headsUpOpponent(sb)

		engine.RemovePlayer(bb)

		withExtra(t, engine, func(extra *State) {
			assert.Equal(t, DefaultStack+DefaultBigBlind, extra.Seats[sb].Chips, "the whole blind is won")
			assert.Equal(t, DefaultStack-DefaultBigBlind, extra.Seats[bb].Chips, "the leaver keeps nothing of it")
		})
	})

	t.Run("the raiser leaves before the big blind acts", func(t *testing.T) {
		t.Parallel()
		engine := startHeadsUp(t)
		sb := engine.CurrentPlayerID()
		bb := headsUpOpponent(sb)
		require.NoError(t, engine.SubmitAction(sb, ActionRaiseTo{Amount: 500}))

		engine.RemovePlayer(sb)

		withExtra(t, engine, func(extra *State) {
			assert.Equal(t, DefaultStack+500, extra.Seats[bb].Chips, "the raise is won, not refunded")
			assert.Equal(t, DefaultStack-500, extra.Seats[sb].Chips)
		})
	})
}
