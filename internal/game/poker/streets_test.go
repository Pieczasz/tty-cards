package poker

import (
	"cmp"
	"fmt"
	"slices"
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

func TestBuildSidePots_LayeredWithDeadMoney(t *testing.T) {
	t.Parallel()
	rules := &Rules{}
	players := []*game.Player{{ID: "p1"}, {ID: "p2"}, {ID: "p3"}, {ID: "p4"}}
	state := game.NewState(rules, players, deck.Standard())
	extra := &State{
		Seats: map[string]*Seat{
			"p1": {Contributed: 100},
			"p2": {Contributed: 200},
			"p3": {Contributed: 300},
			"p4": {Contributed: 50, Folded: true},
		},
	}
	state.Extra = extra

	pots := extra.buildSidePots(contenders(state, extra))

	require.Len(t, pots, 3, "the folded p4's 50 closes no pot of its own")
	assert.Equal(t, Pot{Amount: 350, Eligible: []string{"p1", "p2", "p3"}}, pots[0])
	assert.Equal(t, Pot{Amount: 200, Eligible: []string{"p2", "p3"}}, pots[1])
	assert.Equal(t, Pot{Amount: 100, Eligible: []string{"p3"}}, pots[2])

	var potTotal, contribTotal uint
	for _, p := range pots {
		potTotal += p.Amount
	}
	for _, seat := range extra.Seats {
		contribTotal += seat.Contributed
	}
	assert.Equal(t, contribTotal, potTotal, "chips conserved across pots")
}

func TestRunShowdown_AChoppedPotPaysOneOddChipHoweverManyFoldedOnTheWay(t *testing.T) {
	t.Parallel()
	players := []*game.Player{{ID: "btn"}, {ID: "sb"}, {ID: "bb"}, {ID: "p1"}, {ID: "p2"}}
	state := game.NewState(&Rules{}, players, nil)
	state.Phase = game.Playing
	players[2].Cards = []deck.Card{card(deck.Two, deck.Hearts), card(deck.Three, deck.Hearts)}
	players[3].Cards = []deck.Card{card(deck.Two, deck.Clubs), card(deck.Three, deck.Clubs)}
	extra := &State{
		Phase: PhaseRiver,
		Table: []deck.Card{
			card(deck.Ace, deck.Spades), card(deck.King, deck.Spades), card(deck.Queen, deck.Spades),
			card(deck.Jack, deck.Spades), card(deck.Ten, deck.Spades),
		},
		Seats: map[string]*Seat{
			"btn": {Chips: 900, Contributed: 100, Folded: true},
			"sb":  {Chips: 975, Contributed: 25, Folded: true},
			"bb":  {Chips: 750, Contributed: 250},
			"p1":  {Chips: 750, Contributed: 250},
			"p2":  {Chips: 825, Contributed: 175, Folded: true},
		},
		Pool: 800,
	}
	state.Extra = extra

	runShowdown(state, extra)

	assert.Equal(t, []Pot{{Amount: 800, Eligible: []string{"bb", "p1"}}}, extra.Pots)
	assert.Equal(t, uint(1150), extra.Seats["bb"].Chips, "an 800 pot chopped two ways is 400 each")
	assert.Equal(t, uint(1150), extra.Seats["p1"].Chips, "an 800 pot chopped two ways is 400 each")
}

func TestBuildSidePots_UncalledOvershoveReturned(t *testing.T) {
	t.Parallel()
	rules := &Rules{}
	players := []*game.Player{{ID: "p1"}, {ID: "p2"}}
	state := game.NewState(rules, players, deck.Standard())
	extra := &State{
		Seats: map[string]*Seat{"p1": {Contributed: 300}, "p2": {Contributed: 100}},
	}
	state.Extra = extra

	pots := extra.buildSidePots(contenders(state, extra))

	require.Len(t, pots, 2)
	assert.Equal(t, Pot{Amount: 200, Eligible: []string{"p1", "p2"}}, pots[0])
	assert.Equal(t, Pot{Amount: 200, Eligible: []string{"p1"}}, pots[1])
}

func TestNextToAct_SkipsFolded(t *testing.T) {
	t.Parallel()
	state := createTestState()
	extra := gametest.Extra[*State](t, state)
	extra.Seats["p2"].Folded = true
	extra.Seats["p1"].Acted = true
	extra.CurrentBet = 0
	next := nextToAct(state, extra, 0)
	assert.Equal(t, 2, next)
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

func TestStandings_ChopStableByID(t *testing.T) {
	t.Parallel()
	state := createTestState()
	extra := gametest.Extra[*State](t, state)
	extra.Table = []deck.Card{
		{Rank: deck.Ace, Suit: deck.Spades},
		{Rank: deck.King, Suit: deck.Spades},
		{Rank: deck.Queen, Suit: deck.Spades},
		{Rank: deck.Jack, Suit: deck.Spades},
		{Rank: deck.Nine, Suit: deck.Hearts},
	}
	state.Players[0].Cards = []deck.Card{{Rank: deck.Two, Suit: deck.Clubs}, {Rank: deck.Three, Suit: deck.Clubs}}
	state.Players[1].Cards = []deck.Card{{Rank: deck.Four, Suit: deck.Clubs}, {Rank: deck.Five, Suit: deck.Clubs}}
	state.Players[2].Cards = []deck.Card{{Rank: deck.Six, Suit: deck.Clubs}, {Rank: deck.Seven, Suit: deck.Clubs}}
	extra.Seats["p1"].Chips = 1000
	extra.Seats["p2"].Chips = 1000
	extra.Seats["p3"].Chips = 1000

	standings := (&Rules{}).Standings(state)
	assert.Equal(t, []string{"p1", "p2", "p3"}, []string{standings[0].Player.ID, standings[1].Player.ID, standings[2].Player.ID})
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

func TestChipsAreConservedAcrossRandomHands(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(rt *rapid.T) {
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

func sidePotState(t gametest.TB, contributed map[string]uint, folded ...string) (*game.State, *State) {
	t.Helper()
	players := make([]*game.Player, 0, len(contributed))
	for id := range contributed {
		players = append(players, &game.Player{ID: id})
	}
	slices.SortFunc(players, func(a, b *game.Player) int { return cmp.Compare(a.ID, b.ID) })

	extra := &State{Seats: make(map[string]*Seat, len(contributed))}
	for id, c := range contributed {
		extra.Seats[id] = &Seat{Contributed: c}
		extra.Pool += c
	}
	for _, id := range folded {
		extra.Seats[id].Folded = true
	}

	state := game.NewState(&Rules{}, players, deck.Standard())
	state.Extra = extra
	return state, extra
}

func potTotal(pots []Pot) uint {
	var total uint
	for _, p := range pots {
		total += p.Amount
	}
	return total
}

func TestBuildSidePots_DeadMoneyCarriesIntoTheLastPot(t *testing.T) {
	t.Parallel()
	state, extra := sidePotState(t,
		map[string]uint{"a": 100, "b": 100, "c": 300, "d": 300}, "c", "d")

	pots := extra.buildSidePots(contenders(state, extra))

	require.Len(t, pots, 1, "only the level a and b reached can be contested")
	assert.Equal(t, []string{"a", "b"}, pots[0].Eligible)
	assert.Equal(t, uint(800), pots[0].Amount, "the dead 400 carries into the live pot")
	assert.Equal(t, uint(800), potTotal(pots), "no contributed chip may be lost")
}

func TestBuildSidePots_DepartedContributorIsNotEligible(t *testing.T) {
	t.Parallel()
	state, extra := sidePotState(t, map[string]uint{"stayed": 100, "left": 100})

	state.Players = slices.DeleteFunc(state.Players, func(p *game.Player) bool { return p.ID == "left" })

	pots := extra.buildSidePots(contenders(state, extra))

	require.Len(t, pots, 1)
	assert.Equal(t, []string{"stayed"}, pots[0].Eligible, "a departed player cannot win")
	assert.Equal(t, uint(200), pots[0].Amount, "their chips stay in the pot")
}

func TestAwardPots_OddChipRemainderIsDistributed(t *testing.T) {
	t.Parallel()
	state, extra := sidePotState(t, map[string]uint{"a": 34, "b": 33, "c": 33})
	extra.Pots = []Pot{{Amount: 100, Eligible: []string{"a", "b", "c"}}}
	scores := map[string]int{"a": 500, "b": 500, "c": 500}

	awardPots(state, extra, contenders(state, extra), scores)

	total := extra.Seats["a"].Chips + extra.Seats["b"].Chips + extra.Seats["c"].Chips
	assert.Equal(t, uint(100), total, "100 chopped three ways must still total 100")
	assert.Zero(t, extra.Pool)
}

func TestRunShowdown_NamesTheWinnersItPaid(t *testing.T) {
	t.Parallel()
	players := []*game.Player{
		{ID: "p0", Cards: []deck.Card{{Rank: deck.Ace, Suit: deck.Spades}, {Rank: deck.Ace, Suit: deck.Hearts}}},
		{ID: "p1", Cards: []deck.Card{{Rank: deck.King, Suit: deck.Spades}, {Rank: deck.King, Suit: deck.Hearts}}},
		{ID: "p2", Cards: []deck.Card{{Rank: deck.Two, Suit: deck.Clubs}, {Rank: deck.Three, Suit: deck.Clubs}}},
	}
	state := game.NewState(&Rules{}, players, deck.Standard())
	extra := &State{
		Phase: PhaseRiver,
		Table: []deck.Card{
			{Rank: deck.Ace, Suit: deck.Diamonds},
			{Rank: deck.King, Suit: deck.Diamonds},
			{Rank: deck.Seven, Suit: deck.Spades},
			{Rank: deck.Four, Suit: deck.Hearts},
			{Rank: deck.Nine, Suit: deck.Clubs},
		},
		Seats: map[string]*Seat{
			"p0": {Contributed: 100, AllIn: true},
			"p1": {Contributed: 500, AllIn: true},
			"p2": {Contributed: 500, AllIn: true},
		},
	}
	state.Extra = extra
	before := stacks(extra)

	runShowdown(state, extra)

	var paid, named []string
	for id, seat := range extra.Seats {
		if seat.Chips > before[id] {
			paid = append(paid, id)
		}
	}
	for _, p := range extra.Winners {
		named = append(named, p.ID)
	}
	assert.ElementsMatch(t, paid, named, "the hand must name exactly the players it paid")
	assert.Contains(t, named, "p1", "p1 took the side pot, so p1 won part of this hand")
	assert.Equal(t, uint(300), extra.Seats["p0"].Chips, "the best hand only paid into the main pot")
	assert.Equal(t, uint(800), extra.Seats["p1"].Chips)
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

func TestAwardUncontested_ReturnsWhatNobodyMatched(t *testing.T) {
	t.Parallel()
	button := &game.Player{ID: "button"}
	extra := &State{
		Seats: map[string]*Seat{"button": {Contributed: 10}, "bb": {Chips: 950, Contributed: 50}},
		Pool:  60,
	}

	extra.awardUncontested(button)

	assert.Equal(t, uint(20), extra.Seats["button"].Chips, "wins only the 10 it was matched for, plus its own")
	assert.Equal(t, uint(990), extra.Seats["bb"].Chips, "the uncalled 40 comes back")
	assert.Zero(t, extra.Pool, "the pool is emptied")
}

func TestAwardUncontested_NoRefundWhenWinnerRiskedMost(t *testing.T) {
	t.Parallel()
	bettor := &game.Player{ID: "bettor"}
	extra := &State{
		Seats: map[string]*Seat{"bettor": {Contributed: 500}, "folder": {Contributed: 100}},
		Pool:  600,
	}

	extra.awardUncontested(bettor)

	assert.Equal(t, uint(600), extra.Seats["bettor"].Chips)
	assert.Zero(t, extra.Seats["folder"].Chips)
	assert.Zero(t, extra.Pool)
}

func TestStandings_DrawsShareAPlace(t *testing.T) {
	t.Parallel()

	t.Run("a board that plays is a three-way draw", func(t *testing.T) {
		t.Parallel()
		state := createTestState()
		extra := gametest.Extra[*State](t, state)
		extra.Table = []deck.Card{
			{Rank: deck.Ace, Suit: deck.Spades}, {Rank: deck.King, Suit: deck.Spades},
			{Rank: deck.Queen, Suit: deck.Spades}, {Rank: deck.Jack, Suit: deck.Spades},
			{Rank: deck.Nine, Suit: deck.Hearts},
		}
		state.Players[0].Cards = []deck.Card{{Rank: deck.Two, Suit: deck.Clubs}, {Rank: deck.Three, Suit: deck.Clubs}}
		state.Players[1].Cards = []deck.Card{{Rank: deck.Four, Suit: deck.Clubs}, {Rank: deck.Five, Suit: deck.Clubs}}
		state.Players[2].Cards = []deck.Card{{Rank: deck.Six, Suit: deck.Clubs}, {Rank: deck.Seven, Suit: deck.Clubs}}
		for _, id := range []string{"p1", "p2", "p3"} {
			extra.Seats[id].Chips = 1000
		}

		s1, s2, s3 := placeOf(t, state, "p1"), placeOf(t, state, "p2"), placeOf(t, state, "p3")
		assert.Equal(t, s1, s2)
		assert.Equal(t, s2, s3, "identical stacks and identical hands are one place")
	})

	t.Run("busting on the same hand is a draw, on different hands is not", func(t *testing.T) {
		t.Parallel()
		state := createTestState()
		extra := gametest.Extra[*State](t, state)
		extra.Seats = map[string]*Seat{
			"p1": {Chips: 3000},
			"p2": {BustedAtHand: 4},
			"p3": {BustedAtHand: 4},
		}

		assert.Equal(t, placeOf(t, state, "p2"), placeOf(t, state, "p3"),
			"both went out on hand 4 - chips alone would call this a tie, and so should we")
		assert.NotEqual(t, placeOf(t, state, "p1"), placeOf(t, state, "p2"))

		extra.Seats["p3"].BustedAtHand = 7
		assert.NotEqual(t, placeOf(t, state, "p2"), placeOf(t, state, "p3"),
			"p3 lasted three hands longer: equal chips, but not a draw")
	})
}

func TestRunShowdown_ADepartedOverBettorForfeitsTheUncalledBet(t *testing.T) {
	t.Parallel()
	shortStacks := []*game.Player{
		{ID: "a", Cards: []deck.Card{card(deck.Ace, deck.Hearts), card(deck.Ace, deck.Diamonds)}},
		{ID: "d", Cards: []deck.Card{card(deck.King, deck.Hearts), card(deck.King, deck.Diamonds)}},
		{ID: "c"},
	}
	state := game.NewState(&Rules{}, shortStacks, deck.Standard())
	state.LeftPlayers = []*game.Player{{ID: "b"}}
	extra := &State{
		Phase: PhaseRiver,
		Table: []deck.Card{
			card(deck.Two, deck.Clubs), card(deck.Five, deck.Diamonds), card(deck.Seven, deck.Hearts),
			card(deck.Nine, deck.Spades), card(deck.Jack, deck.Diamonds),
		},
		Seats: map[string]*Seat{
			"a": {Contributed: 100, AllIn: true},
			"b": {Contributed: 1100, Folded: true},
			"c": {Folded: true},
			"d": {Contributed: 100, AllIn: true},
		},
		Pool: 1300,
	}
	state.Extra = extra

	runShowdown(state, extra)

	assert.Zero(t, extra.Seats["b"].Chips, "the leaver gets none of the 1000 nobody called")
	assert.Equal(t, uint(1300), extra.Seats["a"].Chips, "aces take the pot, dead money included")
	assert.Zero(t, extra.Seats["d"].Chips)
	assert.Zero(t, extra.Pool, "every chip left the pool")
	assert.Equal(t, uint(1300), potTotal(extra.Pots), "the dead money rides with the live pot")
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

func TestAwardUncontested_DeadMoneyGoesToTheWinner(t *testing.T) {
	t.Parallel()
	winner := &game.Player{ID: "w"}
	extra := &State{
		Seats: map[string]*Seat{"w": {Contributed: 100}, "a": {Contributed: 500}, "c": {Contributed: 300}},
		Pool:  900,
	}

	extra.awardUncontested(winner)

	assert.Equal(t, uint(200), extra.Seats["a"].Chips, "only the unmatched top of A's bet comes back")
	assert.Zero(t, extra.Seats["c"].Chips, "C's folded 300 is dead money")
	assert.Equal(t, uint(700), extra.Seats["w"].Chips)
	assert.Zero(t, extra.Pool)
}

func TestStandings_EqualStacksShareAPlaceWhateverHappenedInTheLastHand(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		showdown bool
		leave    bool
		fold     bool
	}{
		{name: "two leavers at 1000", showdown: true, leave: true},
		{name: "a hand won face-down", showdown: false},
		{name: "a showdown one of them had the better cards in", showdown: true},
		{name: "one of them folded the last hand", fold: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			state := createTestState()
			extra := gametest.Extra[*State](t, state)
			extra.Table = []deck.Card{
				{Rank: deck.Ace, Suit: deck.Hearts}, {Rank: deck.Nine, Suit: deck.Diamonds},
				{Rank: deck.Seven, Suit: deck.Spades}, {Rank: deck.Five, Suit: deck.Clubs},
				{Rank: deck.Eight, Suit: deck.Hearts},
			}
			extra.ReachedShowdown = tt.showdown
			extra.Seats["p3"].Folded = tt.fold
			extra.Seats["p1"].Chips = 500
			if tt.leave {
				state.LeftPlayers = state.Players[1:]
				state.Players = state.Players[:1]
			}

			assert.Equal(t, placeOf(t, state, "p2"), placeOf(t, state, "p3"))
			assert.NotEqual(t, placeOf(t, state, "p1"), placeOf(t, state, "p2"), "p1 is 500 chips behind")
		})
	}
}

func placeOf(t *testing.T, state *game.State, id string) int {
	t.Helper()
	for _, s := range (&Rules{}).Standings(state) {
		if s.Player.ID == id {
			return s.Place
		}
	}
	t.Fatalf("%s is not ranked", id)
	return 0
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

func TestRunShowdown_OddChipGoesToTheFirstWinnerLeftOfTheButton(t *testing.T) {
	t.Parallel()
	low := func(a, b deck.Suit) []deck.Card {
		return []deck.Card{{Rank: deck.Two, Suit: a}, {Rank: deck.Three, Suit: b}}
	}
	tests := []struct {
		name   string
		dealer int
		leaver bool
		odd    string
	}{
		{name: "the seat after the button", dealer: 1, odd: "p2"},
		{name: "the button wraps round to seat zero", dealer: 2, odd: "p0"},
		{name: "a seated winner before an all-in leaver", dealer: 0, leaver: true, odd: "p2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			players := []*game.Player{
				{ID: "p0", Cards: low(deck.Clubs, deck.Diamonds)},
				{ID: "p1", Cards: low(deck.Hearts, deck.Spades)},
				{ID: "p2", Cards: low(deck.Diamonds, deck.Clubs)},
			}
			state := game.NewState(&Rules{}, players, deck.Standard())
			extra := &State{
				Phase:       PhaseRiver,
				DealerIndex: tt.dealer,
				Pool:        101,
				Table: []deck.Card{
					{Rank: deck.Ten, Suit: deck.Spades},
					{Rank: deck.Jack, Suit: deck.Hearts},
					{Rank: deck.Queen, Suit: deck.Diamonds},
					{Rank: deck.King, Suit: deck.Clubs},
					{Rank: deck.Ace, Suit: deck.Spades},
				},
				Seats: map[string]*Seat{
					"p0": {Contributed: 50},
					"p1": {Contributed: 1, Folded: true},
					"p2": {Contributed: 50},
				},
			}
			if tt.leaver {
				extra.Seats["p0"] = &Seat{Folded: true}
				extra.Seats["a"] = &Seat{Contributed: 50, AllIn: true}
				state.LeftPlayers = []*game.Player{{ID: "a", Cards: []deck.Card{
					{Rank: deck.Four, Suit: deck.Hearts}, {Rank: deck.Five, Suit: deck.Hearts},
				}}}
			}
			state.Extra = extra

			runShowdown(state, extra)

			assert.Equal(t, uint(51), extra.Seats[tt.odd].Chips, "the odd chip")
			assert.Zero(t, extra.Pool)
		})
	}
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
