package hearts

import (
	"cmp"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/game/gametest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func fourPlayers(hands ...[]deck.Card) []*game.Player {
	out := make([]*game.Player, playerCount)
	for i := range playerCount {
		cards := []deck.Card{}
		if i < len(hands) {
			cards = hands[i]
		}
		out[i] = &game.Player{ID: fmt.Sprintf("p%d", i+1), Cards: cards}
	}
	return out
}

func createTestState(hands ...[]deck.Card) *game.State {
	rules := &Rules{}
	players := fourPlayers(hands...)
	state := game.NewState(rules, players, nil)
	extra := &State{
		Phase:            PhaseTrickPlay,
		TrickCards:       make(map[string]deck.Card, playerCount),
		HandPoints:       make(map[string]int, playerCount),
		CumulativeScores: make(map[string]int, playerCount),
		TargetScore:      targetScore,
	}
	for _, p := range players {
		extra.HandPoints[p.ID] = 0
		extra.CumulativeScores[p.ID] = 0
	}
	state.Extra = extra
	state.CurrentTurn = 0
	state.Phase = game.Playing
	return state
}

func TestRules_ValidateAction_Pass(t *testing.T) {
	t.Parallel()
	rules := &Rules{}
	hand := []deck.Card{
		{Rank: deck.Two, Suit: deck.Clubs},
		{Rank: deck.Three, Suit: deck.Clubs},
		{Rank: deck.Four, Suit: deck.Clubs},
		{Rank: deck.Five, Suit: deck.Clubs},
	}

	t.Run("accepts three owned cards", func(t *testing.T) {
		t.Parallel()
		state := createTestState(hand)
		gametest.Extra[*State](t, state).Phase = PhasePassing
		err := rules.ValidateAction(state, ActionPassCards{Cards: hand[:3]})
		require.NoError(t, err)
	})

	t.Run("rejects wrong count", func(t *testing.T) {
		t.Parallel()
		state := createTestState(hand)
		gametest.Extra[*State](t, state).Phase = PhasePassing
		err := rules.ValidateAction(state, ActionPassCards{Cards: hand[:2]})
		require.ErrorContains(t, err, "exactly 3")
	})

	t.Run("rejects duplicate", func(t *testing.T) {
		t.Parallel()
		state := createTestState(hand)
		gametest.Extra[*State](t, state).Phase = PhasePassing
		err := rules.ValidateAction(state, ActionPassCards{Cards: []deck.Card{hand[0], hand[0], hand[1]}})
		require.ErrorContains(t, err, "duplicate")
	})

	t.Run("rejects second pass", func(t *testing.T) {
		t.Parallel()
		state := createTestState(hand)
		extra := gametest.Extra[*State](t, state)
		extra.Phase = PhasePassing
		extra.PendingPasses = map[string][]deck.Card{"p1": hand[:3]}
		err := rules.ValidateAction(state, ActionPassCards{Cards: hand[:3]})
		require.ErrorContains(t, err, "already passed")
	})

	t.Run("rejects a card the seat does not hold", func(t *testing.T) {
		t.Parallel()
		state := createTestState(hand)
		gametest.Extra[*State](t, state).Phase = PhasePassing
		notHeld := deck.Card{Rank: deck.Ace, Suit: deck.Hearts}
		err := rules.ValidateAction(state, ActionPassCards{Cards: []deck.Card{hand[0], hand[1], notHeld}})
		require.ErrorContains(t, err, "you don't have that card")
	})

	t.Run("rejects playing a card the seat does not hold", func(t *testing.T) {
		t.Parallel()
		state := createTestState(hand)
		err := rules.ValidateAction(state, ActionPlayCard{Card: deck.Card{Rank: deck.Ace, Suit: deck.Hearts}})
		require.ErrorContains(t, err, "you don't have that card")
	})
}

func TestRules_ApplyAction_Pass_AppliesOnFourth(t *testing.T) {
	t.Parallel()
	rules := &Rules{}
	hands := make([][]deck.Card, 4)
	for i := range 4 {
		hands[i] = []deck.Card{
			{Rank: deck.Rank(i + 1), Suit: deck.Clubs},
			{Rank: deck.Rank(i + 1), Suit: deck.Diamonds},
			{Rank: deck.Rank(i + 1), Suit: deck.Hearts},
			{Rank: deck.Rank(i + 5), Suit: deck.Spades},
		}
	}
	hands[0][3] = twoOfClubs

	state := createTestState(hands...)
	extra := gametest.Extra[*State](t, state)
	extra.Phase = PhasePassing
	extra.PassDirection = PassLeft
	extra.PendingPasses = make(map[string][]deck.Card, 4)

	for seat := range 4 {
		state.CurrentTurn = seat
		pass := hands[seat][:3]
		require.NoError(t, rules.ValidateAction(state, ActionPassCards{Cards: pass}))
		require.NoError(t, rules.ApplyAction(state, ActionPassCards{Cards: pass}))
	}

	assert.Equal(t, PhaseTrickPlay, extra.Phase)
	assert.Nil(t, extra.PendingPasses)
	assert.Len(t, state.Players[0].Cards, 4)
	require.NotNil(t, state.OverrideNextTurn)
	assert.Equal(t, 0, *state.OverrideNextTurn)
	assert.True(t, slices.Contains(state.Players[0].Cards, twoOfClubs))
}

func TestRules_ValidateAction_Play(t *testing.T) {
	t.Parallel()
	rules := &Rules{}

	t.Run("must lead two of clubs on trick one", func(t *testing.T) {
		t.Parallel()
		state := createTestState([]deck.Card{
			twoOfClubs,
			{Rank: deck.Ace, Suit: deck.Spades},
		})
		err := rules.ValidateAction(state, ActionPlayCard{Card: deck.Card{Rank: deck.Ace, Suit: deck.Spades}})
		require.ErrorContains(t, err, "2 of clubs")
	})

	t.Run("must follow suit", func(t *testing.T) {
		t.Parallel()
		state := createTestState([]deck.Card{
			{Rank: deck.Ace, Suit: deck.Clubs},
			{Rank: deck.King, Suit: deck.Hearts},
		})
		extra := gametest.Extra[*State](t, state)
		extra.TricksPlayed = 1
		extra.LedSuit = deck.Clubs
		extra.TrickCards["p2"] = deck.Card{Rank: deck.Two, Suit: deck.Clubs}
		err := rules.ValidateAction(state, ActionPlayCard{Card: deck.Card{Rank: deck.King, Suit: deck.Hearts}})
		require.ErrorContains(t, err, "follow suit")
	})

	t.Run("hearts cannot be led before broken", func(t *testing.T) {
		t.Parallel()
		state := createTestState([]deck.Card{
			{Rank: deck.Ace, Suit: deck.Hearts},
			{Rank: deck.King, Suit: deck.Spades},
		})
		extra := gametest.Extra[*State](t, state)
		extra.TricksPlayed = 1
		err := rules.ValidateAction(state, ActionPlayCard{Card: deck.Card{Rank: deck.Ace, Suit: deck.Hearts}})
		require.ErrorContains(t, err, "not been broken")
	})

	t.Run("cannot play point card on trick one", func(t *testing.T) {
		t.Parallel()
		state := createTestState([]deck.Card{
			{Rank: deck.Ace, Suit: deck.Hearts},
			{Rank: deck.King, Suit: deck.Diamonds},
		})
		extra := gametest.Extra[*State](t, state)
		extra.LedSuit = deck.Clubs
		extra.TrickCards["p2"] = deck.Card{Rank: deck.Two, Suit: deck.Clubs}
		err := rules.ValidateAction(state, ActionPlayCard{Card: deck.Card{Rank: deck.Ace, Suit: deck.Hearts}})
		require.ErrorContains(t, err, "point card")
	})
}

func TestRules_ApplyAction_Play_BreaksHeartsAndTrickWinner(t *testing.T) {
	t.Parallel()
	rules := &Rules{}
	state := createTestState(
		[]deck.Card{{Rank: deck.Five, Suit: deck.Diamonds}},
		[]deck.Card{{Rank: deck.Ace, Suit: deck.Diamonds}},
		[]deck.Card{{Rank: deck.Three, Suit: deck.Hearts}},
		[]deck.Card{{Rank: deck.Two, Suit: deck.Diamonds}},
	)
	extra := gametest.Extra[*State](t, state)
	extra.TricksPlayed = 1

	plays := []struct {
		seat int
		card deck.Card
	}{
		{0, deck.Card{Rank: deck.Five, Suit: deck.Diamonds}},
		{1, deck.Card{Rank: deck.Ace, Suit: deck.Diamonds}},
		{2, deck.Card{Rank: deck.Three, Suit: deck.Hearts}},
		{3, deck.Card{Rank: deck.Two, Suit: deck.Diamonds}},
	}
	for _, play := range plays {
		state.CurrentTurn = play.seat
		require.NoError(t, rules.ApplyAction(state, ActionPlayCard{Card: play.card}))
	}

	assert.True(t, extra.HeartsBroken)
	assert.Equal(t, "p2", extra.LastTrickWinner)
	assert.Equal(t, 1, extra.HandPoints["p2"])
	require.NotNil(t, state.OverrideNextTurn)
	assert.Equal(t, 1, *state.OverrideNextTurn)
}

func TestRules_ApplyAction_Play_TrickWithoutHeartsLeavesThemUnbroken(t *testing.T) {
	t.Parallel()
	rules := &Rules{}
	state := createTestState(
		[]deck.Card{{Rank: deck.Five, Suit: deck.Diamonds}},
		[]deck.Card{{Rank: deck.Ace, Suit: deck.Diamonds}},
		[]deck.Card{{Rank: deck.Three, Suit: deck.Clubs}},
		[]deck.Card{{Rank: deck.Two, Suit: deck.Diamonds}},
	)
	extra := gametest.Extra[*State](t, state)
	extra.TricksPlayed = 1

	for seat, card := range []deck.Card{
		{Rank: deck.Five, Suit: deck.Diamonds},
		{Rank: deck.Ace, Suit: deck.Diamonds},
		{Rank: deck.Three, Suit: deck.Clubs},
		{Rank: deck.Two, Suit: deck.Diamonds},
	} {
		state.CurrentTurn = seat
		require.NoError(t, rules.ApplyAction(state, ActionPlayCard{Card: card}))
	}

	assert.False(t, extra.HeartsBroken, "no heart was played")
	assert.Zero(t, extra.HandPoints["p2"], "a heartless trick scores nothing")
}

func TestRules_ApplyAction_Play_LedSuitIsTheFirstCardNotTheLast(t *testing.T) {
	t.Parallel()
	rules := &Rules{}
	state := createTestState(
		[]deck.Card{{Rank: deck.Nine, Suit: deck.Clubs}},
		[]deck.Card{{Rank: deck.Ace, Suit: deck.Diamonds}},
		[]deck.Card{{Rank: deck.King, Suit: deck.Clubs}},
		[]deck.Card{{Rank: deck.Two, Suit: deck.Diamonds}},
	)
	extra := gametest.Extra[*State](t, state)
	extra.TricksPlayed = 1

	for seat, card := range []deck.Card{
		{Rank: deck.Nine, Suit: deck.Clubs},
		{Rank: deck.Ace, Suit: deck.Diamonds},
		{Rank: deck.King, Suit: deck.Clubs},
		{Rank: deck.Two, Suit: deck.Diamonds},
	} {
		state.CurrentTurn = seat
		require.NoError(t, rules.ApplyAction(state, ActionPlayCard{Card: card}))
	}

	assert.Equal(t, "p3", extra.LastTrickWinner, "the king of clubs beats the ace of diamonds")
	require.NotNil(t, state.OverrideNextTurn)
	assert.Equal(t, 2, *state.OverrideNextTurn, "the trick winner leads the next one")
}

func TestThreeMostDangerous(t *testing.T) {
	t.Parallel()
	qs := deck.Card{Rank: deck.Queen, Suit: deck.Spades}
	as := deck.Card{Rank: deck.Ace, Suit: deck.Spades}
	ks := deck.Card{Rank: deck.King, Suit: deck.Spades}
	ah := deck.Card{Rank: deck.Ace, Suit: deck.Hearts}
	th := deck.Card{Rank: deck.Ten, Suit: deck.Hearts}
	ac := deck.Card{Rank: deck.Ace, Suit: deck.Clubs}
	kd := deck.Card{Rank: deck.King, Suit: deck.Diamonds}
	kc := deck.Card{Rank: deck.King, Suit: deck.Clubs}
	low := deck.Card{Rank: deck.Two, Suit: deck.Clubs}

	tests := []struct {
		name string
		hand []deck.Card
		want []deck.Card
	}{
		{name: "the queen and her catchers first", hand: []deck.Card{low, ah, ks, ac, qs, as}, want: []deck.Card{qs, as, ks}},
		{name: "then the highest hearts", hand: []deck.Card{th, low, ac, ah, ks}, want: []deck.Card{ks, ah, th}},
		{name: "then the highest cards, ties on suit", hand: []deck.Card{low, kc, ac, kd}, want: []deck.Card{ac, kd, kc}},
		{name: "a short hand passes whatever it has", hand: []deck.Card{low, ks}, want: []deck.Card{low, ks}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, threeMostDangerous(tt.hand))
		})
	}
}

func TestRules_CheckWinCondition_AndStandings(t *testing.T) {
	t.Parallel()
	rules := &Rules{}
	state := createTestState()
	extra := gametest.Extra[*State](t, state)

	assert.False(t, rules.CheckWinCondition(state))
	extra.MatchComplete = true
	assert.True(t, rules.CheckWinCondition(state))

	extra.CumulativeScores["p1"] = 40
	extra.CumulativeScores["p2"] = 10
	extra.CumulativeScores["p3"] = 10
	extra.CumulativeScores["p4"] = 80
	standings := rules.Standings(state)
	require.Len(t, standings, 4)
	assert.Equal(t, "p2", standings[0].Player.ID)
	assert.Equal(t, "p3", standings[1].Player.ID)
	assert.Equal(t, "p1", standings[2].Player.ID)
	assert.Equal(t, "p4", standings[3].Player.ID)
}

func TestRules_TimeoutAction(t *testing.T) {
	t.Parallel()
	rules := &Rules{}

	t.Run("passing returns three cards", func(t *testing.T) {
		t.Parallel()
		hand := []deck.Card{
			{Rank: deck.Ace, Suit: deck.Spades},
			{Rank: deck.Two, Suit: deck.Clubs},
			{Rank: deck.Three, Suit: deck.Diamonds},
			{Rank: deck.King, Suit: deck.Hearts},
		}
		state := createTestState(hand)
		gametest.Extra[*State](t, state).Phase = PhasePassing
		act := rules.TimeoutAction(state)
		pass, ok := act.(ActionPassCards)
		require.True(t, ok)
		assert.Len(t, pass.Cards, 3)
		require.NoError(t, rules.ValidateAction(state, act))
	})

	t.Run("hand over returns next hand", func(t *testing.T) {
		t.Parallel()
		state := createTestState()
		gametest.Extra[*State](t, state).Phase = PhaseHandOver
		act := rules.TimeoutAction(state)
		assert.Equal(t, ActionNextHand{}, act)
		require.NoError(t, rules.ValidateAction(state, act))
	})

	t.Run("match complete returns nil", func(t *testing.T) {
		t.Parallel()
		state := createTestState()
		extra := gametest.Extra[*State](t, state)
		extra.Phase = PhaseHandOver
		extra.MatchComplete = true
		assert.Nil(t, rules.TimeoutAction(state))
	})
}

func TestRules_FinishedTrickStaysOnTheTableUntilTheNextLead(t *testing.T) {
	t.Parallel()
	rules := &Rules{}
	state := createTestState(
		[]deck.Card{{Rank: deck.Five, Suit: deck.Clubs}},
		[]deck.Card{{Rank: deck.Three, Suit: deck.Clubs}},
		[]deck.Card{{Rank: deck.King, Suit: deck.Clubs}, {Rank: deck.Nine, Suit: deck.Diamonds}},
		[]deck.Card{{Rank: deck.Two, Suit: deck.Clubs}},
	)
	extra := gametest.Extra[*State](t, state)
	extra.TricksPlayed = 1

	for seat, p := range state.Players {
		state.CurrentTurn = seat
		card := p.Cards[0]
		require.NoError(t, rules.ValidateAction(state, ActionPlayCard{Card: card}))
		require.NoError(t, rules.ApplyAction(state, ActionPlayCard{Card: card}))
	}

	require.Equal(t, "p3", extra.LastTrickWinner)
	assert.True(t, extra.TrickComplete)
	assert.Len(t, extra.TrickCards, playerCount, "all four cards are still up for the broadcast")
	assert.Equal(t, deck.Clubs, extra.LedSuit, "and the suit that was led still reads correctly")

	next := deck.Card{Rank: deck.Nine, Suit: deck.Diamonds}
	require.NoError(t, rules.ValidateAction(state, ActionPlayCard{Card: next}))
	rules.ApplyAction(state, ActionPlayCard{Card: next})

	assert.False(t, extra.TrickComplete)
	assert.Equal(t, map[string]deck.Card{"p3": next}, extra.TrickCards, "the table was swept for the new trick")
	assert.Equal(t, deck.Diamonds, extra.LedSuit)
}

func TestRules_OnPlayerLeave_EndsMatch(t *testing.T) {
	t.Parallel()
	rules := &Rules{}
	state := createTestState()
	rules.OnPlayerLeave(state, "p2")
	assert.True(t, gametest.Extra[*State](t, state).MatchComplete)
	assert.True(t, rules.CheckWinCondition(state))

	outcome, err := rules.AfterPlayerRemoved(state, 1)

	require.NoError(t, err)
	assert.Equal(t, game.LeaveInterruptsMatch, outcome, "the match ended on a leave, not on the score")
}

func TestRules_LeaveEndsTheMatchAsInterrupted(t *testing.T) {
	t.Parallel()
	players := []*game.Player{{ID: "p1"}, {ID: "p2"}, {ID: "p3"}, {ID: "p4"}}
	engine := game.NewEngine(&Rules{}, players)
	require.NoError(t, engine.Start())
	t.Cleanup(engine.Close)
	events, err := engine.Subscribe()
	require.NoError(t, err)

	engine.RemovePlayer("p2")

	require.True(t, engine.IsFinished())
	reason := game.EndReasonUnknown
	for len(events) > 0 {
		if ev := <-events; ev.Type == game.EventGameEnded {
			reason = ev.Reason
		}
	}
	assert.Equal(t, game.EndReasonInterrupted, reason)
}

func TestSmoke_FullHandConservesTheDeck(t *testing.T) {
	t.Parallel()
	engine := game.NewEngine(&Rules{}, fourPlayers())
	require.NoError(t, engine.Start())
	t.Cleanup(engine.Close)

	for {
		var phase Phase
		engine.WithState(func(s *game.State) {
			phase = gametest.Extra[*State](t, s).Phase
		})
		if phase != PhasePassing {
			break
		}
		id := engine.CurrentPlayerID()
		var cards []deck.Card
		engine.WithState(func(s *game.State) {
			for _, p := range s.Players {
				if p.ID == id {
					cards = threeMostDangerous(p.Cards)
					break
				}
			}
		})
		require.NoError(t, engine.SubmitAction(id, ActionPassCards{Cards: cards}))
	}

	for range cardsPerHand {
		for range playerCount {
			id := engine.CurrentPlayerID()
			var act game.Action
			engine.WithState(func(s *game.State) {
				extra := gametest.Extra[*State](t, s)
				p := s.Players[s.CurrentTurn]
				card, ok := firstLegalCard(extra, p)
				require.True(t, ok, "seat %s must have a legal card", id)
				act = ActionPlayCard{Card: card}
			})
			require.NoError(t, engine.SubmitAction(id, act))
		}
	}

	engine.WithState(func(s *game.State) {
		extra := gametest.Extra[*State](t, s)
		assert.Equal(t, PhaseHandOver, extra.Phase)
		assert.Equal(t, cardsPerHand, extra.TricksPlayed)
		total := 0
		for _, pts := range extra.HandPoints {
			total += pts
		}
		assert.Equal(t, PointsPerHand, total)
		inHands := 0
		for _, p := range s.Players {
			inHands += len(p.Cards)
		}
		assert.Zero(t, inHands)
	})
}

func TestDeliverPasses_DeliversInEveryDirection(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		dir  PassDirection
		want [playerCount]int
	}{
		{name: "left", dir: PassLeft, want: [playerCount]int{3, 0, 1, 2}},
		{name: "right", dir: PassRight, want: [playerCount]int{1, 2, 3, 0}},
		{name: "across", dir: PassAcross, want: [playerCount]int{2, 3, 0, 1}},
		{name: "hold", dir: PassNone, want: [playerCount]int{0, 1, 2, 3}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			state := createTestState()
			extra := gametest.Extra[*State](t, state)
			extra.PassDirection = tt.dir
			extra.PendingPasses = make(map[string][]deck.Card, playerCount)
			for seat, p := range state.Players {
				p.Cards = nil
				extra.PendingPasses[p.ID] = []deck.Card{
					{Rank: deck.Rank(seat + 2), Suit: deck.Clubs},
				}
			}

			deliverPasses(state, extra)

			for seat, p := range state.Players {
				require.Len(t, p.Cards, 1, "seat %d", seat)
				assert.Equal(t, deck.Rank(tt.want[seat]+2), p.Cards[0].Rank,
					"seat %d should receive from seat %d", seat, tt.want[seat])
			}
		})
	}
}

func TestMatch_MoonFromRealTrickPlay(t *testing.T) {
	t.Parallel()
	rules := &Rules{}

	suitOf := func(s deck.Suit) []deck.Card {
		cards := make([]deck.Card, 0, cardsPerHand)
		for r := deck.Two; r <= deck.King; r++ {
			cards = append(cards, deck.Card{Rank: r, Suit: s})
		}
		return append(cards, deck.Card{Rank: deck.Ace, Suit: s})
	}
	state := createTestState(
		suitOf(deck.Clubs), suitOf(deck.Spades), suitOf(deck.Hearts), suitOf(deck.Diamonds),
	)
	extra := gametest.Extra[*State](t, state)
	extra.TargetScore = PointsPerHand

	for trick := range cardsPerHand {
		for seat := range playerCount {
			state.CurrentTurn = seat
			p := state.Players[seat]
			card, ok := firstLegalCard(extra, p)
			require.True(t, ok, "trick %d seat %d has no legal card", trick, seat)
			require.NoError(t, rules.ValidateAction(state, ActionPlayCard{Card: card}))
			require.NoError(t, rules.ApplyAction(state, ActionPlayCard{Card: card}))
		}
		require.Equal(t, "p1", extra.LastTrickWinner, "trick %d", trick)
	}

	assert.Equal(t, PointsPerHand, extra.HandPoints["p1"], "every point landed in p1's tricks")
	assert.Equal(t, 0, extra.CumulativeScores["p1"], "the shooter takes nothing")
	for _, id := range []string{"p2", "p3", "p4"} {
		assert.Equal(t, PointsPerHand, extra.CumulativeScores[id], id)
	}
	assert.True(t, extra.MatchComplete, "the moon pushed the other three over the target")
	assert.True(t, rules.CheckWinCondition(state))
}

func TestRules_ValidateAction_FirstTrickExemptions(t *testing.T) {
	t.Parallel()
	rules := &Rules{}

	t.Run("a hand of nothing but hearts may lead one", func(t *testing.T) {
		t.Parallel()
		state := createTestState([]deck.Card{
			{Rank: deck.Ace, Suit: deck.Hearts},
			{Rank: deck.Three, Suit: deck.Hearts},
		})
		gametest.Extra[*State](t, state).TricksPlayed = 1

		require.NoError(t, rules.ValidateAction(state,
			ActionPlayCard{Card: deck.Card{Rank: deck.Ace, Suit: deck.Hearts}}))
	})

	t.Run("a hand of nothing but points may dump one on trick 1", func(t *testing.T) {
		t.Parallel()
		state := createTestState([]deck.Card{
			{Rank: deck.Ace, Suit: deck.Hearts},
			queenOfSpades,
		})
		extra := gametest.Extra[*State](t, state)
		extra.LedSuit = deck.Clubs
		extra.TrickCards["p2"] = twoOfClubs

		require.NoError(t, rules.ValidateAction(state,
			ActionPlayCard{Card: deck.Card{Rank: deck.Ace, Suit: deck.Hearts}}))
		require.NoError(t, rules.ValidateAction(state, ActionPlayCard{Card: queenOfSpades}))
	})
}

func TestRules_TimeoutAction_TrickPlay(t *testing.T) {
	t.Parallel()
	rules := &Rules{}

	t.Run("plays the first legal card", func(t *testing.T) {
		t.Parallel()
		state := createTestState([]deck.Card{
			{Rank: deck.King, Suit: deck.Hearts},
			{Rank: deck.Nine, Suit: deck.Diamonds},
		})
		extra := gametest.Extra[*State](t, state)
		extra.LedSuit = deck.Clubs
		extra.TrickCards["p2"] = twoOfClubs

		act := rules.TimeoutAction(state)
		play, ok := act.(ActionPlayCard)
		require.True(t, ok, "got %T", act)
		assert.Equal(t, deck.Card{Rank: deck.Nine, Suit: deck.Diamonds}, play.Card)
		require.NoError(t, rules.ValidateAction(state, act), "the safe move must be legal")
	})

	t.Run("must follow suit when it can", func(t *testing.T) {
		t.Parallel()
		state := createTestState([]deck.Card{
			{Rank: deck.Nine, Suit: deck.Diamonds},
			{Rank: deck.Four, Suit: deck.Clubs},
		})
		extra := gametest.Extra[*State](t, state)
		extra.TricksPlayed = 1
		extra.LedSuit = deck.Clubs
		extra.TrickCards["p2"] = twoOfClubs

		act := rules.TimeoutAction(state)
		require.NoError(t, rules.ValidateAction(state, act))
		assert.Equal(t, ActionPlayCard{Card: deck.Card{Rank: deck.Four, Suit: deck.Clubs}}, act)
	})

	t.Run("an empty hand has no move", func(t *testing.T) {
		t.Parallel()
		state := createTestState()
		assert.Nil(t, rules.TimeoutAction(state))
	})
}

func TestRules_BeginHand_HoldHandSeatsTheTwoOfClubs(t *testing.T) {
	t.Parallel()
	state := createTestState()
	extra := gametest.Extra[*State](t, state)
	extra.HandNumber = 3

	require.NoError(t, beginHand(state, extra, 2))

	require.Equal(t, PassNone, extra.PassDirection)
	assert.Equal(t, PhaseTrickPlay, extra.Phase, "nothing to pass, so trick play starts at once")
	assert.Nil(t, extra.PendingPasses)
	require.NotNil(t, state.OverrideNextTurn)
	assert.Equal(t, findTwoOfClubs(state), *state.OverrideNextTurn)
	assert.Contains(t, state.Players[state.CurrentTurn].Cards, twoOfClubs)
}

func TestRules_ApplyAction_QueenOfSpadesDoesNotBreakHearts(t *testing.T) {
	t.Parallel()
	state := createTestState([]deck.Card{queenOfSpades})
	extra := gametest.Extra[*State](t, state)
	extra.TricksPlayed = 1
	extra.LedSuit = deck.Spades
	extra.TrickCards["p2"] = deck.Card{Rank: deck.Two, Suit: deck.Spades}

	(&Rules{}).ApplyAction(state, ActionPlayCard{Card: queenOfSpades})

	assert.False(t, extra.HeartsBroken, "the queen is a point card, not a heart")
}

func TestRules_Standings_TiedSeatsShareAPlace(t *testing.T) {
	t.Parallel()
	engine := game.NewEngine(&Rules{}, fourPlayers())
	require.NoError(t, engine.Start())
	t.Cleanup(engine.Close)

	var standings []game.Placement
	engine.WithState(func(s *game.State) {
		extra := gametest.Extra[*State](t, s)
		extra.CumulativeScores = map[string]int{"p1": 10, "p2": 10, "p3": 5, "p4": 20}
		standings = s.Rules.Standings(s)
	})

	require.Len(t, standings, playerCount)
	assert.Equal(t, "p3", standings[0].Player.ID, "the fewest points wins hearts")
	assert.Equal(t, []int{1, 2, 2, 4}, gametest.Places(standings), "equal totals are one place, not two")
}

func TestRules_Standings_CountTheLiveHandExactlyOnce(t *testing.T) {
	t.Parallel()
	engine := game.NewEngine(&Rules{}, fourPlayers())
	require.NoError(t, engine.Start())
	t.Cleanup(engine.Close)

	engine.WithState(func(s *game.State) {
		extra := gametest.Extra[*State](t, s)
		extra.CumulativeScores = map[string]int{"p1": 0, "p2": 0, "p3": 0, "p4": 0}
		extra.HandPoints = map[string]int{"p1": 0, "p2": 0, "p3": 0, "p4": 25}
		extra.Phase = PhaseTrickPlay

		assert.Equal(t, 25, standingScore(extra, s.Players[3]), "mid-hand, the live hand counts")
		assert.Equal(t, 0, standingScore(extra, s.Players[0]))

		extra.CumulativeScores["p4"] = 25
		extra.Phase = PhaseHandOver
		assert.Equal(t, 25, standingScore(extra, s.Players[3]), "scored once, not twice")
	})
}

func TestRules_TableSize(t *testing.T) {
	t.Parallel()
	assert.Equal(t, 4, MinPlayers, "hearts is a four-handed game either way")
	assert.Equal(t, 4, MaxPlayers)
}

func TestRules_TurnDuration(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		phase Phase
		want  time.Duration
	}{
		{name: "passing gets 45 seconds", phase: PhasePassing, want: 45 * time.Second},
		{name: "the hand-over prompt gets a minute", phase: PhaseHandOver, want: time.Minute},
		{name: "trick play keeps the engine default", phase: PhaseTrickPlay},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			state := createTestState()
			gametest.Extra[*State](t, state).Phase = tt.phase
			assert.Equal(t, tt.want, (&Rules{}).TurnDuration(state))
		})
	}
}

func TestStandings_MidHandLeaveCountsTheLiveHand(t *testing.T) {
	t.Parallel()
	players := []*game.Player{{ID: "p1"}, {ID: "p2"}, {ID: "p3"}, {ID: "p4"}}
	engine := game.NewEngine(&Rules{}, players)
	require.NoError(t, engine.Start())
	t.Cleanup(engine.Close)

	engine.WithState(func(s *game.State) {
		extra := gametest.Extra[*State](t, s)
		extra.Phase = PhaseTrickPlay
		extra.CumulativeScores = map[string]int{"p1": 10, "p2": 0, "p3": 10, "p4": 10}
		extra.HandPoints = map[string]int{"p1": 0, "p2": 5, "p3": 13, "p4": 1}
	})

	engine.RemovePlayer("p2")

	var standings []game.Placement
	engine.WithState(func(s *game.State) { standings = s.Rules.Standings(s) })
	require.Len(t, standings, 4)
	ids := make([]string, len(standings))
	for i, s := range standings {
		ids[i] = s.Player.ID
	}
	assert.Equal(t, []string{"p1", "p4", "p3", "p2"}, ids,
		"lowest live total first, and the leaver last whatever they scored")
	assert.Equal(t, []int{1, 2, 3, 4}, gametest.Places(standings),
		"p2 left on 5 points and must not tie anyone still at the table")
}

func TestRules_ValidateAction_StageGates(t *testing.T) {
	t.Parallel()
	rules := &Rules{}

	tests := []struct {
		name    string
		phase   Phase
		action  game.Action
		wantErr string
	}{
		{
			name: "a play during the pass phase", phase: PhasePassing,
			action: ActionPlayCard{}, wantErr: "must pass cards during passing phase",
		},
		{
			name: "a pass during trick play", phase: PhaseTrickPlay,
			action:  ActionPassCards{Cards: make([]deck.Card, CardsToPass)},
			wantErr: "must play a card during trick play",
		},
		{
			name: "any move once the hand is over", phase: PhaseHandOver,
			action: ActionPlayCard{}, wantErr: "hand is over",
		},
		{
			name: "the next hand while this one is live", phase: PhaseTrickPlay,
			action: ActionNextHand{}, wantErr: "the hand is still being played",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			state := createTestState()
			gametest.Extra[*State](t, state).Phase = tt.phase
			assert.ErrorContains(t, rules.ValidateAction(state, tt.action), tt.wantErr)
		})
	}

	t.Run("another game's move in every phase", func(t *testing.T) {
		t.Parallel()
		for _, phase := range []Phase{PhasePassing, PhaseTrickPlay, PhaseHandOver} {
			state := createTestState()
			gametest.Extra[*State](t, state).Phase = phase
			require.ErrorIs(t, rules.ValidateAction(state, gametest.ForeignAction{}), game.ErrUnknownAction, phase)
			require.ErrorIs(t, rules.ApplyAction(state, gametest.ForeignAction{}), game.ErrUnknownAction, phase)
		}
	})

	t.Run("the next hand once the match is over", func(t *testing.T) {
		t.Parallel()
		state := createTestState()
		extra := gametest.Extra[*State](t, state)
		extra.Phase = PhaseHandOver
		extra.MatchComplete = true
		assert.ErrorContains(t, rules.ValidateAction(state, ActionNextHand{}), "the match is over")
	})
}

func TestPassDirection_String(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "left", PassLeft.String())
	assert.Equal(t, "right", PassRight.String())
	assert.Equal(t, "across", PassAcross.String())
	assert.Equal(t, "hold", PassNone.String())
	assert.Equal(t, "unknown", PassDirection(9).String())
}

func TestRules_OnGameStart_RefusesAnyTableButFour(t *testing.T) {
	t.Parallel()
	state := game.NewState(&Rules{}, fourPlayers()[:3], nil)

	require.ErrorContains(t, (&Rules{}).OnGameStart(state), "exactly 4 players")
	assert.Nil(t, state.Extra, "a refused table keeps no half-built state")
}

func sortedBySuitThenAceHighRank(hand []deck.Card) bool {
	return slices.IsSortedFunc(hand, func(a, b deck.Card) int {
		return cmp.Or(cmp.Compare(a.Suit, b.Suit), cmp.Compare(deck.RankValue(a.Rank), deck.RankValue(b.Rank)))
	})
}

func TestHands_AreSortedAfterTheDealAndAfterThePass(t *testing.T) {
	t.Parallel()
	rules := &Rules{}
	state := game.NewState(rules, fourPlayers(), nil)
	require.NoError(t, rules.OnGameStart(state))
	extra := gametest.Extra[*State](t, state)
	require.Equal(t, PhasePassing, extra.Phase)

	for _, p := range state.Players {
		require.True(t, sortedBySuitThenAceHighRank(p.Cards), "dealt to %s: %v", p.ID, p.Cards)
	}

	for range playerCount {
		state.CurrentTurn = *state.OverrideNextTurn
		hero := state.Players[state.CurrentTurn]
		require.NoError(t, rules.ApplyAction(state, ActionPassCards{Cards: slices.Clone(hero.Cards[:CardsToPass])}))
	}

	require.Equal(t, PhaseTrickPlay, extra.Phase)
	for _, p := range state.Players {
		require.Len(t, p.Cards, cardsPerHand)
		assert.True(t, sortedBySuitThenAceHighRank(p.Cards), "after the pass, %s: %v", p.ID, p.Cards)
	}
}

func TestScoreHand_RecordsTheMoonShooterUntilTheNextHand(t *testing.T) {
	t.Parallel()
	state := createTestState()
	extra := gametest.Extra[*State](t, state)
	extra.HandPoints["p3"] = PointsPerHand

	scoreHand(state, extra)

	assert.Equal(t, "p3", extra.MoonShooter)
	assert.Equal(t, map[string]int{"p1": PointsPerHand, "p2": PointsPerHand, "p3": 0, "p4": PointsPerHand},
		extra.ChargedPoints())

	require.NoError(t, beginHand(state, extra, 0))
	assert.Empty(t, extra.MoonShooter)
}

func TestScoreHand_AnOrdinaryHandChargesWhatEachSeatTook(t *testing.T) {
	t.Parallel()
	state := createTestState()
	extra := gametest.Extra[*State](t, state)
	extra.HandPoints = map[string]int{"p1": 13, "p2": 0, "p3": 6, "p4": 7}

	scoreHand(state, extra)

	assert.Empty(t, extra.MoonShooter)
	assert.Equal(t, map[string]int{"p1": 13, "p2": 0, "p3": 6, "p4": 7}, extra.ChargedPoints())
}

func TestTrickTaker_NamesTheWinnerOnlyWhileTheWonTrickIsOnTheTable(t *testing.T) {
	t.Parallel()
	extra := &State{LastTrickWinner: "p2", TrickComplete: true}
	assert.Equal(t, "p2", extra.TrickTaker())

	extra.TrickComplete = false
	assert.Empty(t, extra.TrickTaker())
}

func TestApplyPass_KeepsItsOwnCopyOfTheCards(t *testing.T) {
	t.Parallel()
	rules := &Rules{}
	state := game.NewState(rules, fourPlayers(), deck.Standard())
	require.NoError(t, rules.OnGameStart(state))
	passer := state.Players[state.CurrentTurn]
	passed := threeMostDangerous(passer.Cards)
	want := passed[0]

	require.NoError(t, rules.ApplyAction(state, ActionPassCards{Cards: passed}))
	passed[0] = deck.Card{Rank: deck.Two, Suit: deck.Clubs}

	assert.Equal(t, want, gametest.Extra[*State](t, state).PendingPasses[passer.ID][0],
		"the caller rewrote a card another seat is about to get")
}
