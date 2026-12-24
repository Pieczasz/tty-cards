package poker

import (
	"fmt"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/game/gametest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"
)

func startHeadsUp(t gametest.TB) *game.Engine {
	t.Helper()
	return startTable(t, 2)
}

func TestOnGameStart_HeadsUpBlinds(t *testing.T) {
	t.Parallel()
	engine := startHeadsUp(t)
	sb := engine.CurrentPlayerID()
	withExtra(t, engine, func(extra *State) {
		assert.Equal(t, PhasePreFlop, extra.Phase)
		assert.Equal(t, DefaultSmallBlind+DefaultBigBlind, extra.Pool)
		assert.Equal(t, DefaultBigBlind, extra.CurrentBet)
		assert.Equal(t, DefaultStack-DefaultSmallBlind, extra.Seats[sb].Chips)
	})
}

func TestBetting_FoldWinsHand(t *testing.T) {
	t.Parallel()
	engine := startHeadsUp(t)
	actor := engine.CurrentPlayerID()
	other := "p1"
	if actor == "p1" {
		other = "p2"
	}

	require.NoError(t, engine.SubmitAction(actor, ActionFold{}))
	assert.False(t, engine.IsFinished(), "one hand does not end a match")
	withExtra(t, engine, func(extra *State) {
		assert.True(t, extra.HandComplete())
		assert.Equal(t, uint(0), extra.Pool)
		assert.Greater(t, extra.Seats[other].Chips, DefaultStack)
	})

	dealer := engine.CurrentPlayerID()
	require.NoError(t, engine.SubmitAction(dealer, ActionNextHand{}))
	withExtra(t, engine, func(extra *State) {
		assert.False(t, extra.HandComplete())
		assert.Equal(t, 2, extra.HandNumber)
		assert.Equal(t, PhasePreFlop, extra.Phase)
	})
}

func TestBetting_CheckThroughFlop(t *testing.T) {
	t.Parallel()
	rules := &Rules{}
	players := []*game.Player{{ID: "a"}, {ID: "b"}, {ID: "c"}}
	engine := game.NewEngine(rules, players)
	require.NoError(t, engine.Start())

	for i := 0; i < 20 && !engine.IsFinished(); i++ {
		if readExtra(t, engine, func(e *State) Phase { return e.Phase }) != PhasePreFlop {
			break
		}
		id := engine.CurrentPlayerID()
		require.NoError(t, engine.SubmitAction(id, checkOrCall(t, engine, id)), "action %d by %s", i, id)
	}

	withExtra(t, engine, func(extra *State) {
		assert.Equal(t, PhaseFlop, extra.Phase)
		assert.Len(t, extra.Table, 3)
	})
}

func checkOrCall(t gametest.TB, engine *game.Engine, id string) game.Action {
	t.Helper()
	if readExtra(t, engine, func(e *State) uint { return e.ToCall(id) }) == 0 {
		return ActionCheck{}
	}
	return ActionCall{}
}

func otherThan(current string) string {
	for _, id := range []string{"a", "b", "c"} {
		if id != current {
			return id
		}
	}
	return ""
}

func actCurrent(t *testing.T, engine *game.Engine) {
	t.Helper()
	id := engine.CurrentPlayerID()
	require.NoError(t, engine.SubmitAction(id, checkOrCall(t, engine, id)))
}

func TestBetting_AllInShortStackSidePotAward(t *testing.T) {
	t.Parallel()
	rules := &Rules{}
	players := []*game.Player{
		{ID: "short", Cards: []deck.Card{{Rank: deck.Ace, Suit: deck.Spades}, {Rank: deck.Ace, Suit: deck.Hearts}}},
		{ID: "mid", Cards: []deck.Card{{Rank: deck.King, Suit: deck.Spades}, {Rank: deck.King, Suit: deck.Hearts}}},
		{ID: "big", Cards: []deck.Card{{Rank: deck.Two, Suit: deck.Clubs}, {Rank: deck.Three, Suit: deck.Clubs}}},
	}
	state := game.NewState(rules, players, deck.Standard())
	state.Deck.Shuffle()
	state.Phase = game.Playing
	state.CurrentTurn = 0

	extra := &State{
		DealerIndex: 2,
		CurrentBet:  0,
		MinRaise:    50,
		SmallBlind:  25,
		BigBlind:    50,
		Phase:       PhaseRiver,
		Table: []deck.Card{
			{Rank: deck.Ace, Suit: deck.Diamonds},
			{Rank: deck.King, Suit: deck.Diamonds},
			{Rank: deck.Seven, Suit: deck.Spades},
			{Rank: deck.Four, Suit: deck.Hearts},
			{Rank: deck.Nine, Suit: deck.Clubs},
		},
		Seats: seatsWithChips(map[string]uint{"short": 100, "mid": 500, "big": 500}),
	}
	extra.handStartChips = extra.chipsInPlay()
	state.Extra = extra

	state.CurrentTurn = 0
	require.NoError(t, rules.ApplyAction(state, ActionAllIn{}))

	state.CurrentTurn = *state.OverrideNextTurn
	require.NoError(t, rules.ValidateAction(state, ActionRaiseTo{Amount: 300}))
	require.NoError(t, rules.ApplyAction(state, ActionRaiseTo{Amount: 300}))

	state.CurrentTurn = *state.OverrideNextTurn
	require.NoError(t, rules.ValidateAction(state, ActionCall{}))
	require.NoError(t, rules.ApplyAction(state, ActionCall{}))

	assert.True(t, extra.HandComplete())
	assert.Equal(t, uint(0), extra.Pool)
	assert.Equal(t, uint(300), extra.Seats["short"].Chips)
	assert.Equal(t, uint(600), extra.Seats["mid"].Chips)
	assert.Equal(t, uint(200), extra.Seats["big"].Chips)
	assert.Equal(t, uint(1100), extra.Seats["short"].Chips+extra.Seats["mid"].Chips+extra.Seats["big"].Chips)
}

func TestRaiseTo_UsesCommittedBet(t *testing.T) {
	t.Parallel()
	state := createTestState()
	extra := gametest.Extra[*State](t, state)
	extra.Seats["p1"].Chips = 40
	extra.CurrentBet = 0
	(&Rules{}).ApplyAction(state, ActionRaiseTo{Amount: 100})
	assert.Equal(t, uint(40), extra.CurrentBet)
	assert.Equal(t, uint(40), extra.Seats["p1"].Bet)
	assert.Equal(t, uint(0), extra.Seats["p1"].Chips)
}

func TestSmoke_PassiveHands(t *testing.T) {
	t.Parallel()
	for _, n := range []int{2, 6} {
		t.Run(fmt.Sprintf("%d-max", n), func(t *testing.T) {
			t.Parallel()
			rules := &Rules{}
			players := make([]*game.Player, n)
			for i := range players {
				players[i] = &game.Player{ID: fmt.Sprintf("p%d", i)}
			}
			engine := game.NewEngine(rules, players)
			require.NoError(t, engine.Start())
			for i := 0; i < 100*HandsPerMatch && !engine.IsFinished(); i++ {
				id := engine.CurrentPlayerID()
				var act game.Action = ActionNextHand{}
				if !readExtra(t, engine, (*State).HandComplete) {
					act = checkOrCall(t, engine, id)
				}
				require.NoError(t, engine.SubmitAction(id, act))
			}
			assert.True(t, engine.IsFinished())
			withExtra(t, engine, func(extra *State) {
				assert.Equal(t, HandsPerMatch, extra.HandNumber, "a passive match runs the full distance")
				assert.Len(t, extra.Table, BoardSize)
				assert.Equal(t, DefaultStack*uint(n), extra.chipsInPlay())
			})
		})
	}
}

func startTable(t gametest.TB, n int) *game.Engine {
	t.Helper()
	players := make([]*game.Player, 0, n)
	for i := range n {
		players = append(players, &game.Player{ID: fmt.Sprintf("p%d", i+1)})
	}
	engine := game.NewEngine(&Rules{}, players)
	require.NoError(t, engine.Start())
	return engine
}

func candidateActions(raiseTo uint) []game.Action {
	return []game.Action{
		ActionCheck{},
		ActionCall{},
		ActionRaiseTo{Amount: raiseTo},
		ActionAllIn{},
		ActionFold{},
	}
}

type handLedger map[string]uint

func (l handLedger) observe(extra *State) {
	for id, seat := range extra.Seats {
		l[id] = seat.Chips + seat.Contributed
	}
}

func (l handLedger) carryStacksIntoNextHand(settled *State) {
	for id, seat := range settled.Seats {
		l[id] = seat.Chips
	}
}

func requireSeatOnTurnHasADecision(t gametest.TB, e *game.Engine) {
	t.Helper()
	e.WithState(func(s *game.State) {
		extra := game.ExtraOf[State](s)
		onTurn := s.Players[s.CurrentTurn]
		require.Greater(t, largestCallableBet(s, extra, onTurn.ID), extra.Seats[onTurn.ID].Bet,
			"%s is on turn with every opponent already covered", onTurn.ID)
	})
}

func (l handLedger) checkNoUnmatchedLoss(t gametest.TB, extra *State) {
	t.Helper()
	for id, before := range l {
		seat := extra.Seats[id]
		after := seat.Chips
		if seat.Folded {
			require.Equal(t, before-seat.Contributed, after, "%s folded and forfeits what they put in", id)
			continue
		}
		if after >= before {
			continue
		}
		var matched uint
		for other, seat := range extra.Seats {
			if other != id {
				matched += min(seat.Contributed, extra.Seats[id].Contributed)
			}
		}
		require.LessOrEqual(t, before-after, matched,
			"%s is down %d chips but opponents only matched %d of them", id, before-after, matched)
	}
}

func seatedIDs(t gametest.TB, e *game.Engine) []string {
	t.Helper()
	var ids []string
	e.WithState(func(s *game.State) {
		for _, p := range s.Players {
			ids = append(ids, p.ID)
		}
	})
	return ids
}

func checkSettledHand(rt *rapid.T, ledger handLedger, extra *State, want uint) {
	require.Zero(rt, extra.Pool, "a completed hand must leave nothing in the pool")
	require.Equal(rt, want, extra.chipsInPlay(), "payouts must return exactly what was collected")
	ledger.checkNoUnmatchedLoss(rt, extra)
}

//nolint:paralleltest // seeds the process-wide crypto/rand
func TestChipsAreConservedAcrossRandomHands(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		gametest.SeedDeals(t, rt)
		n := rapid.IntRange(2, 6).Draw(rt, "players")
		engine := startTable(rt, n)
		defer engine.Close()
		want := uint(n) * DefaultStack
		ledger := handLedger{}

		require.Equal(rt, want, readExtra(rt, engine, (*State).chipsInPlay), "blinds must not create or destroy chips")

		for step := range 400 {
			if engine.IsFinished() {
				break
			}
			id := engine.CurrentPlayerID()
			var handDone bool
			var minRaiseTo uint
			withExtra(rt, engine, func(extra *State) {
				if handDone = extra.HandComplete(); handDone {
					checkSettledHand(rt, ledger, extra, want)
					ledger.carryStacksIntoNextHand(extra)
					return
				}
				ledger.observe(extra)
				minRaiseTo = extra.CurrentBet + extra.MinRaise
			})

			if handDone {
				require.NoError(rt, engine.SubmitAction(id, ActionNextHand{}), "dealing the next hand")
				require.Equal(rt, want, readExtra(rt, engine, (*State).chipsInPlay), "the next hand's blinds must not mint chips")
				continue
			}

			requireSeatOnTurnHasADecision(rt, engine)

			if seats := seatedIDs(rt, engine); len(seats) > 2 &&
				rapid.IntRange(0, 24).Draw(rt, fmt.Sprintf("leave%d", step)) == 0 {
				engine.RemovePlayer(seats[rapid.IntRange(0, len(seats)-1).Draw(rt, fmt.Sprintf("who%d", step))])
				require.Equal(rt, want, readExtra(rt, engine, (*State).chipsInPlay), "a leave must not move chips off the table")
				continue
			}

			raiseTo := minRaiseTo + uint(rapid.IntRange(0, 200).Draw(rt, fmt.Sprintf("raise%d", step)))
			order := rapid.IntRange(0, 4).Draw(rt, fmt.Sprintf("pick%d", step))

			actions := candidateActions(raiseTo)
			var top uint
			engine.WithState(func(s *game.State) { _, top, _ = RaiseBounds(s, id) })
			actions = append(actions, ActionRaiseTo{Amount: top})
			acted := false
			for i := range actions {
				act := actions[(order+i)%len(actions)]
				if err := engine.SubmitAction(id, act); err == nil {
					acted = true
					break
				}
			}
			require.True(rt, acted, "the seat on turn at step %d has no legal action", step)

			require.Equal(rt, want, readExtra(rt, engine, (*State).chipsInPlay),
				"chips changed after step %d (%d players)", step, n)
		}

		withExtra(rt, engine, func(final *State) {
			if final.HandComplete() {
				checkSettledHand(rt, ledger, final, want)
			}
		})
	})
}

func TestAllInPreflop_RunsOutBoardAndPays(t *testing.T) {
	t.Parallel()
	engine := startTable(t, 3)
	t.Cleanup(engine.Close)
	want := 3 * DefaultStack

	for range 10 {
		if engine.IsFinished() || readExtra(t, engine, (*State).HandComplete) {
			break
		}
		require.NoError(t, engine.SubmitAction(engine.CurrentPlayerID(), ActionAllIn{}))
	}

	withExtra(t, engine, func(extra *State) {
		require.True(t, extra.HandComplete(), "all-in table must resolve without further action")
		assert.Equal(t, PhaseShowdown, extra.Phase)
		assert.Len(t, extra.Table, BoardSize, "board runs out to the river when nobody can act")
		assert.NotEmpty(t, extra.Winners)
		assert.Equal(t, want, extra.chipsInPlay())
		assert.Zero(t, extra.Pool)
	})
}

func TestUnequalAllIns_ShortStackCannotWinSidePot(t *testing.T) {
	t.Parallel()
	engine := startTable(t, 3)
	t.Cleanup(engine.Close)

	engine.WithState(func(s *game.State) {
		extra := gametest.Extra[*State](t, s)
		extra.Seats[s.Players[0].ID].Chips = 100
		extra.Seats[s.Players[1].ID].Chips = 500
		extra.Seats[s.Players[2].ID].Chips = 900
		extra.handStartChips = extra.chipsInPlay()
	})
	before := readExtra(t, engine, (*State).chipsInPlay)

	for range 10 {
		if engine.IsFinished() || readExtra(t, engine, (*State).HandComplete) {
			break
		}
		require.NoError(t, engine.SubmitAction(engine.CurrentPlayerID(), ActionAllIn{}))
	}

	withExtra(t, engine, func(extra *State) {
		require.True(t, extra.HandComplete())
		assert.Equal(t, before, extra.chipsInPlay(), "side-pot split must conserve chips")
		for _, pot := range extra.Pots {
			assert.NotEmpty(t, pot.Eligible, "a pot with no eligible player would strand chips")
		}
	})
}

func TestDealNextStreets_RunsOutTheBoardFromAnyStreet(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		from    Phase
		onBoard int
	}{
		{name: "from preflop", from: PhasePreFlop, onBoard: 0},
		{name: "from the flop", from: PhaseFlop, onBoard: 3},
		{name: "from the turn", from: PhaseTurn, onBoard: 4},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			state, extra := seatedRound(0,
				seat{id: "a", chips: 0, allIn: true},
				seat{id: "b", chips: 0, allIn: true},
			)
			extra.Phase = tt.from
			extra.Seats["a"].Contributed, extra.Seats["b"].Contributed = 500, 500
			extra.Pool = 1000
			state.Deck.Shuffle()
			for range tt.onBoard {
				c, ok := state.Deck.Draw()
				require.True(t, ok)
				extra.Table = append(extra.Table, c)
			}

			require.NoError(t, dealNextStreets(state, extra))

			assert.Equal(t, PhaseShowdown, extra.Phase)
			assert.Len(t, extra.Table, BoardSize, "the board always finishes at five cards")
			assert.True(t, extra.HandComplete())
			assert.Equal(t, uint(1000), extra.Seats["a"].Chips+extra.Seats["b"].Chips,
				"every contributed chip is paid out")
			assert.Zero(t, extra.Pool)
		})
	}
}

func TestSettleFailure_EndsTheMatch(t *testing.T) {
	t.Parallel()

	brokenTable := func() (*game.State, *State) {
		state, extra := seatedRound(100,
			seat{id: "a", chips: 900, bet: 100, acted: true},
			seat{id: "b", chips: 900, bet: 100, acted: true},
		)
		extra.Seats["a"].Contributed, extra.Seats["b"].Contributed = 100, 100
		extra.Pool = 200

		state.Deck = deck.New(nil)
		return state, extra
	}

	t.Run("after a betting action", func(t *testing.T) {
		t.Parallel()
		state, extra := brokenTable()

		require.ErrorContains(t, continueHand(state, extra, state.CurrentTurn), "deck empty")
		assert.False(t, extra.HandComplete(), "no showdown paid the pot, so the hand is not closed")
	})

	t.Run("after a player leaves", func(t *testing.T) {
		t.Parallel()
		state, extra := brokenTable()

		_, err := (&Rules{}).AfterPlayerRemoved(state, 0)

		require.ErrorContains(t, err, "deck empty", "a leave reports a deal failure the same way ApplyAction does")
		assert.False(t, extra.HandComplete())
	})
}

func TestDealNextStreets_ClearsAnAllInLeaverBet(t *testing.T) {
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
	engine.RemovePlayer(shover)

	engine.WithState(func(s *game.State) {
		extra := gametest.Extra[*State](t, s)
		require.False(t, extra.HandComplete())
		require.Equal(t, PhaseFlop, extra.Phase)
		assert.Zero(t, extra.Seats[shover].Bet, "leaver street bet must clear with the street")

		actor := s.Players[s.CurrentTurn]
		other := ""
		for _, p := range s.Players {
			if p.ID != actor.ID {
				other = p.ID
				break
			}
		}
		require.NotEmpty(t, other)
		callable := largestCallableBet(s, extra, actor.ID)
		assert.Equal(t, extra.Seats[other].Chips, callable,
			"callable cap is the live opponent's stack, not a stale leaver bet")
		assert.Equal(t, ActionCheck{}, (&Rules{}).TimeoutAction(s),
			"a free check must not become a fold because of a leaver's stale bet")
	})
}

func TestRecordBustouts_StampsAllInLeavers(t *testing.T) {
	t.Parallel()
	state := game.NewState(&Rules{}, []*game.Player{{ID: "live"}, {ID: "left"}}, nil)
	extra := &State{
		HandNumber: 3,
		Seats: map[string]*Seat{
			"live": {Chips: 100},
			"left": {Chips: 0, AllIn: true},
		},
	}
	state.Extra = extra
	state.LeftPlayers = []*game.Player{{ID: "left"}}
	state.Players = []*game.Player{{ID: "live"}}

	recordBustouts(state, extra)

	assert.Equal(t, 3, extra.Seats["left"].BustedAtHand)
	assert.Zero(t, extra.Seats["live"].BustedAtHand)
}

func headsUpOpponent(id string) string {
	if id == "p1" {
		return "p2"
	}
	return "p1"
}

func TestMinRaise_StartsOverOnEveryStreet(t *testing.T) {
	t.Parallel()
	engine := startHeadsUp(t)
	require.NoError(t, engine.SubmitAction(engine.CurrentPlayerID(), ActionRaiseTo{Amount: 300}))
	require.NoError(t, engine.SubmitAction(engine.CurrentPlayerID(), ActionCall{}))

	engine.WithState(func(state *game.State) {
		require.Equal(t, PhaseFlop, gametest.Extra[*State](t, state).Phase)
		lowest, _, ok := RaiseBounds(state, state.Players[state.CurrentTurn].ID)
		require.True(t, ok)
		assert.Equal(t, DefaultBigBlind, lowest, "the pre-flop raise still sets the smallest bet on the flop")
	})
}
