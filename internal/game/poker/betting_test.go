package poker

import (
	"testing"
	"time"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type seat struct {
	id     string
	chips  uint
	bet    uint
	acted  bool
	level  uint
	folded bool
	allIn  bool
}

func seatedRound(currentBet uint, seats ...seat) (*game.State, *State) {
	players := make([]*game.Player, 0, len(seats))
	extra := &State{
		CurrentBet: currentBet,
		BigBlind:   DefaultBigBlind,
		MinRaise:   DefaultBigBlind,
		Phase:      PhasePreFlop,
		Table:      make([]deck.Card, 0, BoardSize),
		Seats:      map[string]*Seat{},
	}
	for _, s := range seats {
		players = append(players, &game.Player{ID: s.id})
		extra.Seats[s.id] = &Seat{
			Chips:        s.chips,
			Bet:          s.bet,
			Acted:        s.acted,
			LastBetLevel: s.level,
			Folded:       s.folded,
			AllIn:        s.allIn,
		}
	}
	state := game.NewState(&Rules{}, players, deck.Standard())
	state.Extra = extra
	state.Phase = game.Playing
	return state, extra
}

func TestDealNextStreets_RunsOutTheBoardWhenBettingCannotContinue(t *testing.T) {
	t.Parallel()

	t.Run("two who can still bet stop at the flop", func(t *testing.T) {
		t.Parallel()
		state, extra := seatedRound(100,
			seat{id: "a", chips: 900, bet: 100, acted: true},
			seat{id: "b", chips: 900, bet: 100, acted: true},
			seat{id: "c", chips: 500, folded: true},
		)

		require.NoError(t, dealNextStreets(state, extra))

		assert.Equal(t, PhaseFlop, extra.Phase, "there is still betting to do")
		assert.Len(t, extra.Table, 3)
	})

	t.Run("one who can still bet runs the board out", func(t *testing.T) {
		t.Parallel()
		state, extra := seatedRound(100,
			seat{id: "a", chips: 900, bet: 100, acted: true},
			seat{id: "b", chips: 0, bet: 100, acted: true},
		)

		require.NoError(t, dealNextStreets(state, extra))

		assert.Equal(t, PhaseShowdown, extra.Phase, "a lone live player just sees the board")
		assert.Len(t, extra.Table, 5)
	})

	t.Run("the river always shows down", func(t *testing.T) {
		t.Parallel()
		state, extra := seatedRound(0,
			seat{id: "a", chips: 900, acted: true},
			seat{id: "b", chips: 900, acted: true},
		)
		extra.Phase = PhaseRiver

		require.NoError(t, dealNextStreets(state, extra))

		assert.Equal(t, PhaseShowdown, extra.Phase)
		assert.True(t, extra.ReachedShowdown)
	})
}

func TestValidateRaiseTo(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		currentBet uint
		minRaise   uint
		bet        uint
		chips      uint
		oppChips   uint
		oppBet     uint
		amount     uint
		wantErr    string
	}{
		{
			name:       "a full raise is allowed",
			currentBet: 100, minRaise: 100, chips: 1000, amount: 200,
		},
		{
			name:       "raising to exactly the current bet is not a raise",
			currentBet: 100, minRaise: 100, chips: 1000, amount: 100,
			wantErr: "above current bet",
		},
		{
			name:       "raising to exactly the minimum is allowed",
			currentBet: 100, minRaise: 50, chips: 1000, amount: 150,
		},
		{
			name:       "one chip under the minimum is refused",
			currentBet: 100, minRaise: 50, chips: 1000, amount: 149,
			wantErr: "minimum raise is 50",
		},
		{
			name:       "chips already in the pot count towards the raise",
			currentBet: 100, minRaise: 50, bet: 100, chips: 100, amount: 200,
		},
		{
			name:       "more than the stack is refused",
			currentBet: 100, minRaise: 50, chips: 100, amount: 201,
			wantErr: "not enough chips",
		},
		{
			name:       "raising the whole stack is allowed",
			currentBet: 100, minRaise: 50, chips: 200, amount: 200,
		},
		{
			name:       "an all-in below the minimum is still allowed",
			currentBet: 100, minRaise: 500, chips: 150, amount: 150,
		},
		{
			name:       "raising to exactly what the opponent can cover is allowed",
			currentBet: 100, minRaise: 50, chips: 1000, oppChips: 300, amount: 300,
		},
		{
			name:       "one chip past what the opponent can cover is refused",
			currentBet: 100, minRaise: 50, chips: 1000, oppChips: 300, amount: 301,
			wantErr: "no opponent can call more than 300",
		},
		{
			name:       "the opponent's own street bet counts towards what they can cover",
			currentBet: 100, minRaise: 50, chips: 1000, oppChips: 200, oppBet: 100, amount: 300,
		},
		{
			name:       "an opponent too short for a full raise can still be put all-in",
			currentBet: 0, minRaise: 50, chips: 1000, oppChips: 30, amount: 30,
		},
		{
			name:       "but not for less than their stack",
			currentBet: 0, minRaise: 50, chips: 1000, oppChips: 30, amount: 29,
			wantErr: "minimum raise is 30",
		},
		{
			name:       "nothing can be raised past an opponent who is already all-in for less",
			currentBet: 100, minRaise: 50, chips: 1000, oppChips: 0, oppBet: 100, amount: 150,
			wantErr: "no opponent can call more than 100",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			opp := seat{id: "b", chips: tt.oppChips, bet: tt.oppBet}
			if tt.oppChips == 0 && tt.oppBet == 0 {
				opp.chips = 1_000_000
			}
			state, extra := seatedRound(tt.currentBet, seat{id: "a", chips: tt.chips, bet: tt.bet}, opp)
			extra.MinRaise = tt.minRaise

			err := validateRaiseTo(state, extra, "a", tt.amount)

			if tt.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tt.wantErr)
		})
	}
}

func TestApplyAction_AllInCommitsTheWholeStack(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		bet     uint
		chips   uint
		wantBet uint
	}{
		{name: "nothing committed yet", bet: 0, chips: 400, wantBet: 400},
		{name: "already bet more than is left", bet: 100, chips: 40, wantBet: 140},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			state, extra := seatedRound(0, seat{id: "a", chips: tt.chips, bet: tt.bet})
			extra.MinRaise = DefaultBigBlind
			state.CurrentTurn = 0

			require.NoError(t, applyBet(state, extra, ActionAllIn{}))

			assert.Zero(t, extra.Seats["a"].Chips, "all-in leaves no chips behind")
			assert.Equal(t, tt.wantBet, extra.Seats["a"].Bet)
			assert.True(t, extra.Seats["a"].AllIn)
		})
	}
}

func TestCommitTo_MovesExactlyWhatIsOwed(t *testing.T) {
	t.Parallel()

	t.Run("with chips to spare", func(t *testing.T) {
		t.Parallel()
		_, extra := seatedRound(200, seat{id: "a", chips: 500, bet: 50})

		extra.commitTo(extra.Seats["a"], 200)

		assert.Equal(t, uint(200), extra.Seats["a"].Bet, "the bet lands on the amount owed")
		assert.Equal(t, uint(350), extra.Seats["a"].Chips, "only the difference leaves the stack")
		assert.Equal(t, uint(150), extra.Seats["a"].Contributed)
		assert.False(t, extra.Seats["a"].AllIn)
	})

	t.Run("a short stack calls for what it has", func(t *testing.T) {
		t.Parallel()
		_, extra := seatedRound(500, seat{id: "a", chips: 100, bet: 50})

		extra.commitTo(extra.Seats["a"], 500)

		assert.Equal(t, uint(150), extra.Seats["a"].Bet)
		assert.Zero(t, extra.Seats["a"].Chips)
		assert.True(t, extra.Seats["a"].AllIn)
	})
}

func TestApplyBetIncrease_Boundaries(t *testing.T) {
	t.Parallel()

	t.Run("exactly the minimum raise reopens the round", func(t *testing.T) {
		t.Parallel()
		state, extra := seatedRound(100,
			seat{id: "a", chips: 900, bet: 200},
			seat{id: "b", chips: 900, bet: 100, acted: true},
		)
		extra.MinRaise = 100

		applyBetIncrease(state, extra, state.Players[0].ID, 200)

		assert.Equal(t, uint(200), extra.CurrentBet)
		assert.Equal(t, uint(100), extra.MinRaise, "a raise of exactly the minimum is a full raise")
		assert.False(t, extra.Seats["b"].Acted, "so it reopens the round")
	})

	t.Run("an increase to what is already owed changes nothing", func(t *testing.T) {
		t.Parallel()
		state, extra := seatedRound(100,
			seat{id: "a", chips: 900, bet: 100},
			seat{id: "b", chips: 900, bet: 100, acted: true},
		)
		extra.MinRaise = 0

		applyBetIncrease(state, extra, state.Players[0].ID, 100)

		assert.Equal(t, uint(100), extra.CurrentBet)
		assert.True(t, extra.Seats["b"].Acted, "nobody gets to act again over a non-raise")
	})
}

func TestValidateAction_NoRaiseWhenBettingIsNotReopened(t *testing.T) {
	t.Parallel()
	rules := &Rules{}

	notReopened := func() (*game.State, *State) {
		state, extra := seatedRound(250,
			seat{id: "a", chips: 800, bet: 200, acted: true, level: 200},
			seat{id: "b", chips: 0, bet: 250, acted: true, level: 250, allIn: true},
			seat{id: "c", chips: 800, bet: 200, acted: true, level: 200},
		)
		extra.MinRaise = 150
		state.CurrentTurn = 0
		return state, extra
	}

	t.Run("a raise is refused", func(t *testing.T) {
		t.Parallel()
		state, _ := notReopened()

		err := rules.ValidateAction(state, ActionRaiseTo{Amount: 400})

		require.ErrorContains(t, err, "betting is not reopened")
	})

	t.Run("a shove is refused, because a shove above the bet is a raise", func(t *testing.T) {
		t.Parallel()
		state, _ := notReopened()

		err := rules.ValidateAction(state, ActionAllIn{})

		require.ErrorContains(t, err, "betting is not reopened")
	})

	t.Run("calling and folding stay open", func(t *testing.T) {
		t.Parallel()
		state, _ := notReopened()

		require.NoError(t, rules.ValidateAction(state, ActionCall{}))
		require.NoError(t, rules.ValidateAction(state, ActionFold{}))
	})

	t.Run("a shove that only calls is still allowed", func(t *testing.T) {
		t.Parallel()
		state, extra := notReopened()
		extra.Seats["a"].Chips = 30

		require.NoError(t, rules.ValidateAction(state, ActionAllIn{}))
	})

	t.Run("a full raise reopens the round for everyone it passed", func(t *testing.T) {
		t.Parallel()
		state, extra := notReopened()
		extra.Seats["a"].Acted = false

		require.NoError(t, rules.ValidateAction(state, ActionRaiseTo{Amount: 400}))
		require.NoError(t, rules.ValidateAction(state, ActionAllIn{}))
	})
}

func TestApplyAction_NextHandReportsABadDeal(t *testing.T) {
	t.Parallel()
	state, extra := tableWithChips(1000, 0)
	extra.HandNumber = 1

	err := (&Rules{}).ApplyAction(state, ActionNextHand{})

	require.ErrorContains(t, err, "not enough funded players")
}

func TestBeginHand_SeatZeroCanBeUnderTheGun(t *testing.T) {
	t.Parallel()
	state, extra := tableWithChips(1000, 1000)

	require.NoError(t, beginHand(state, extra, 0))

	assert.Equal(t, PhasePreFlop, extra.Phase, "the hand starts with betting, not a board")
	assert.Empty(t, extra.Table)
	assert.Equal(t, 0, state.CurrentTurn, "the button is under the gun heads-up")
}

func TestRules_TurnTimeout_DealGetsALongerClock(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		mutate func(*State)
		want   time.Duration
	}{
		{name: "a betting turn keeps the engine's clock", mutate: func(*State) {}},
		{
			name:   "between hands the dealer gets a minute",
			mutate: func(e *State) { e.Phase = PhaseShowdown },
			want:   game.NextHandTurnDuration,
		},
		{
			name:   "a finished match needs no deal clock",
			mutate: func(e *State) { e.Phase, e.MatchComplete = PhaseShowdown, true },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			state, extra := seatedRound(0, seat{id: "a", chips: 900}, seat{id: "b", chips: 900})
			tt.mutate(extra)

			assert.Equal(t, tt.want, (&Rules{}).TurnDuration(state))
		})
	}
}

func TestValidateAction_ShortAllInsThatAddUpToAFullRaiseReopen(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		cChips   uint
		wantOpen bool
	}{
		{name: "150 then 220 is 120 over the 100 a bet, more than a full raise", cChips: 220, wantOpen: true},
		{name: "150 then 200 is 100 over the 100 a bet, exactly a full raise", cChips: 200, wantOpen: true},
		{name: "150 then 199 is 99 over the 100 a bet, still short", cChips: 199, wantOpen: false},
		{name: "150 called for 150 is 50 over the 100 a bet, still short", cChips: 150, wantOpen: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rules := &Rules{}
			state, extra := seatedRound(0,
				seat{id: "a", chips: 1000},
				seat{id: "b", chips: 150},
				seat{id: "c", chips: tt.cChips},
				seat{id: "d", chips: 1000},
			)
			act := func(seat int, action game.Action) {
				state.CurrentTurn = seat
				require.NoError(t, rules.ValidateAction(state, action))
				require.NoError(t, rules.ApplyAction(state, action))
			}

			act(0, ActionRaiseTo{Amount: 100})
			act(1, ActionAllIn{})
			act(2, ActionAllIn{})
			act(3, ActionCall{})
			state.CurrentTurn = 0

			err := rules.ValidateAction(state, ActionRaiseTo{Amount: extra.CurrentBet + extra.MinRaise})
			if tt.wantOpen {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, "betting is not reopened")
		})
	}
}

func TestRaiseBounds(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name           string
		currentBet     uint
		hero, opp      seat
		wantLo, wantHi uint
		wantOK         bool
	}{
		{
			name: "a full raise up to the stack", currentBet: 50,
			hero: seat{id: "a", chips: 1000}, opp: seat{id: "b", chips: 1000},
			wantLo: 100, wantHi: 1000, wantOK: true,
		},
		{
			name: "capped by what the opponent can call", currentBet: 0,
			hero: seat{id: "a", chips: 1000}, opp: seat{id: "b", chips: 30},
			wantLo: 30, wantHi: 30, wantOK: true,
		},
		{
			name: "an opponent all-in for the bet leaves nothing to raise", currentBet: 50,
			hero: seat{id: "a", chips: 1000}, opp: seat{id: "b", bet: 50, allIn: true},
		},
		{
			name: "betting not reopened", currentBet: 70,
			hero: seat{id: "a", chips: 1000, bet: 50, acted: true, level: 50}, opp: seat{id: "b", chips: 1000},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			state, _ := seatedRound(tt.currentBet, tt.hero, tt.opp)
			state.CurrentTurn = 0

			lo, hi, ok := RaiseBounds(state, "a")

			require.Equal(t, tt.wantOK, ok)
			if !ok {
				return
			}
			assert.Equal(t, tt.wantLo, lo)
			assert.Equal(t, tt.wantHi, hi)
			rules := &Rules{}
			require.NoError(t, rules.ValidateAction(state, ActionRaiseTo{Amount: lo}))
			require.NoError(t, rules.ValidateAction(state, ActionRaiseTo{Amount: hi}))
			require.Error(t, rules.ValidateAction(state, ActionRaiseTo{Amount: lo - 1}))
			require.Error(t, rules.ValidateAction(state, ActionRaiseTo{Amount: hi + 1}))
		})
	}
}

func TestRaiseBounds_NoSuchSeat(t *testing.T) {
	t.Parallel()
	state, _ := seatedRound(0, seat{id: "a", chips: 1000}, seat{id: "b", chips: 1000})

	_, _, ok := RaiseBounds(state, "gone")
	assert.False(t, ok, "a player who is not seated")

	state.Extra = "not poker"
	_, _, ok = RaiseBounds(state, "a")
	assert.False(t, ok, "a state that is not poker")
}

func TestAllInOK(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		currentBet uint
		hero       seat
		want       bool
	}{
		{name: "a fresh decision", currentBet: 50, hero: seat{id: "a", chips: 1000}, want: true},
		{
			name: "a raise the betting is not reopened for", currentBet: 70,
			hero: seat{id: "a", chips: 1000, bet: 50, acted: true, level: 50},
		},
		{
			name: "a short stack that only calls", currentBet: 700,
			hero: seat{id: "a", chips: 100, bet: 50, acted: true, level: 50}, want: true,
		},
		{name: "no chips", currentBet: 50, hero: seat{id: "a", bet: 50, allIn: true}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			state, _ := seatedRound(tt.currentBet, tt.hero, seat{id: "b", chips: 1000})
			state.CurrentTurn = 0

			assert.Equal(t, tt.want, AllInOK(state, "a"))
			assert.Equal(t, tt.want, (&Rules{}).ValidateAction(state, ActionAllIn{}) == nil, "agrees with ValidateAction")
		})
	}
}

func TestAllInOK_NoHandToShoveInto(t *testing.T) {
	t.Parallel()
	state, extra := seatedRound(0, seat{id: "a", chips: 1000}, seat{id: "b", chips: 1000})

	assert.False(t, AllInOK(state, "gone"), "a player who is not seated")
	extra.Phase = PhaseShowdown
	assert.False(t, AllInOK(state, "a"), "a finished hand")
	state.Extra = "not poker"
	assert.False(t, AllInOK(state, "a"), "a state that is not poker")
}
