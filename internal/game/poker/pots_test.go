package poker

import (
	"cmp"
	"slices"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/game/gametest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAwardPots_NamesEveryPlayerItPaid(t *testing.T) {
	t.Parallel()

	t.Run("a folded player never wins", func(t *testing.T) {
		t.Parallel()
		state, extra := seatedRound(0,
			seat{id: "a", chips: 900, folded: true},
			seat{id: "b", chips: 900},
		)
		extra.Pots = []Pot{{Amount: 200, Eligible: []string{"b"}}}
		scores := map[string]int{"a": 9000, "b": 10}

		winners := awardPots(state, extra, contenders(state, extra), scores)

		require.Len(t, winners, 1)
		assert.Equal(t, "b", winners[0].ID, "the best hand at the table folded it")
	})

	t.Run("every tied player is named", func(t *testing.T) {
		t.Parallel()
		state, extra := seatedRound(0,
			seat{id: "a", chips: 900},
			seat{id: "b", chips: 900},
			seat{id: "c", chips: 900},
		)
		extra.Pots = []Pot{{Amount: 300, Eligible: []string{"a", "b", "c"}}}
		scores := map[string]int{"a": 500, "b": 500, "c": 10}

		winners := awardPots(state, extra, contenders(state, extra), scores)

		require.Len(t, winners, 2, "a split pot names all co-winners")
		assert.Equal(t, "b", winners[0].ID)
		assert.Equal(t, "a", winners[1].ID)
	})

	t.Run("an unclassifiable hand still wins", func(t *testing.T) {
		t.Parallel()
		state, extra := seatedRound(0,
			seat{id: "a", chips: 900},
			seat{id: "b", chips: 900},
		)
		extra.Pots = []Pot{{Amount: 200, Eligible: []string{"a", "b"}}}
		scores := map[string]int{"a": 0, "b": 0}

		assert.Len(t, awardPots(state, extra, contenders(state, extra), scores), 2)
	})

	t.Run("a side pot names its own winner", func(t *testing.T) {
		t.Parallel()
		state, extra := seatedRound(0,
			seat{id: "short", chips: 0, allIn: true},
			seat{id: "mid", chips: 0, allIn: true},
			seat{id: "big", chips: 0, allIn: true},
		)
		extra.Pots = []Pot{
			{Amount: 300, Eligible: []string{"big", "mid", "short"}},
			{Amount: 400, Eligible: []string{"big", "mid"}},
		}
		scores := map[string]int{"short": 9000, "mid": 500, "big": 10}

		winners := awardPots(state, extra, contenders(state, extra), scores)

		require.Len(t, winners, 2)
		assert.Equal(t, "short", winners[0].ID, "main pot first")
		assert.Equal(t, "mid", winners[1].ID, "the side pot went somewhere else")
		assert.Equal(t, uint(300), extra.Seats["short"].Chips)
		assert.Equal(t, uint(400), extra.Seats["mid"].Chips)
	})
}

func TestBuildSidePots_DeadMoney(t *testing.T) {
	t.Parallel()

	t.Run("a folded short stack pays into the pot it could not win", func(t *testing.T) {
		t.Parallel()
		state, extra := sidePotState(t, map[string]uint{"a": 100, "b": 100, "c": 30}, "c")

		pots := extra.buildSidePots(contenders(state, extra))

		assert.Equal(t, []Pot{{Amount: 230, Eligible: []string{"a", "b"}}}, pots,
			"c's dead 30 is in the one pot a and b contest")
	})

	t.Run("layers split by what each contributor could cover", func(t *testing.T) {
		t.Parallel()
		state, extra := sidePotState(t, map[string]uint{"short": 100, "a": 300, "b": 300})

		pots := extra.buildSidePots(contenders(state, extra))

		require.Len(t, pots, 2)
		assert.Equal(t, Pot{Amount: 300, Eligible: []string{"a", "b", "short"}}, pots[0])
		assert.Equal(t, Pot{Amount: 400, Eligible: []string{"a", "b"}}, pots[1])
		assert.Equal(t, uint(700), potTotal(pots), "no contributed chip may be lost")
	})
}

func TestRefundUncalled(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		contributed map[string]uint
		folded      []string
		wantRefund  map[string]uint
		wantAfter   map[string]uint
	}{
		{
			name:        "a folded over-bettor forfeits it",
			contributed: map[string]uint{"a": 100, "b": 100, "over": 1100},
			folded:      []string{"over"},
			wantRefund:  map[string]uint{},
			wantAfter:   map[string]uint{"a": 100, "b": 100, "over": 1100},
		},
		{
			name:        "the lone over-bettor gets the unmatched part back",
			contributed: map[string]uint{"a": 100, "b": 100, "over": 1100},
			wantRefund:  map[string]uint{"over": 1000},
			wantAfter:   map[string]uint{"a": 100, "b": 100, "over": 100},
		},
		{
			name:        "a bet two players matched is not uncalled",
			contributed: map[string]uint{"a": 100, "b": 1100, "c": 1100},
			wantRefund:  map[string]uint{},
			wantAfter:   map[string]uint{"a": 100, "b": 1100, "c": 1100},
		},
		{
			name:        "an even table refunds nobody",
			contributed: map[string]uint{"a": 50, "b": 50},
			wantRefund:  map[string]uint{},
			wantAfter:   map[string]uint{"a": 50, "b": 50},
		},
		{
			name:        "only the amount above the second largest comes back",
			contributed: map[string]uint{"a": 20, "b": 70, "c": 90},
			wantRefund:  map[string]uint{"c": 20},
			wantAfter:   map[string]uint{"a": 20, "b": 70, "c": 70},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, extra := sidePotState(t, tt.contributed, tt.folded...)
			poolBefore := extra.Pool

			extra.refundUncalled()

			var refunded uint
			for id := range tt.contributed {
				assert.Equal(t, tt.wantRefund[id], extra.Seats[id].Chips, "refund to %s", id)
				refunded += tt.wantRefund[id]
			}
			assert.Equal(t, tt.wantAfter, contributions(extra), "contributions after the refund")

			assert.Equal(t, poolBefore-refunded, extra.Pool, "the refund leaves the pool")
		})
	}
}

func TestAwardPots(t *testing.T) {
	t.Parallel()

	t.Run("a tie splits the pot", func(t *testing.T) {
		t.Parallel()
		state, extra := sidePotState(t, map[string]uint{"a": 100, "b": 100, "c": 100})
		extra.Pots = []Pot{{Amount: 300, Eligible: []string{"a", "b", "c"}}}

		awardPots(state, extra, contenders(state, extra), map[string]int{"a": 500, "b": 500, "c": 10})

		assert.Equal(t, uint(150), extra.Seats["a"].Chips)
		assert.Equal(t, uint(150), extra.Seats["b"].Chips)
		assert.Zero(t, extra.Seats["c"].Chips, "a losing hand is paid nothing")
	})

	t.Run("the best hand takes it outright", func(t *testing.T) {
		t.Parallel()
		state, extra := sidePotState(t, map[string]uint{"a": 100, "b": 100})
		extra.Pots = []Pot{{Amount: 200, Eligible: []string{"a", "b"}}}

		awardPots(state, extra, contenders(state, extra), map[string]int{"a": 10, "b": 500})

		assert.Zero(t, extra.Seats["a"].Chips)
		assert.Equal(t, uint(200), extra.Seats["b"].Chips)
	})

	t.Run("hands nobody can classify are still paid", func(t *testing.T) {
		t.Parallel()
		state, extra := sidePotState(t, map[string]uint{"a": 100, "b": 100})
		extra.Pots = []Pot{{Amount: 200, Eligible: []string{"a", "b"}}}

		awardPots(state, extra, contenders(state, extra), map[string]int{"a": 0, "b": 0})

		assert.Equal(t, uint(200), extra.Seats["a"].Chips+extra.Seats["b"].Chips,
			"a pot must never be left unawarded")
	})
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
