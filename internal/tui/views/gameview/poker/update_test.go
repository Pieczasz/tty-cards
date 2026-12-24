package poker

import (
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	logic "github.com/Pieczasz/tty-cards/internal/game/poker"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"
	"github.com/Pieczasz/tty-cards/internal/tui/views/gameview"
	"github.com/Pieczasz/tty-cards/internal/tui/views/gameview/finale"

	tea "charm.land/bubbletea/v2"
	"github.com/Pieczasz/tty-cards/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func playKey(m *model, key string) tea.Cmd {
	_, cmd := m.Update(tuitest.Key(key))
	_, _ = m.Update(m.Listen()())
	return cmd
}

func TestStepRaise_ClampsWithinTheLegalBandAndNeverWraps(t *testing.T) {
	t.Parallel()
	_, m := startedTable(t)
	m.raising = true

	const wantMin, wantMax = uint(100), uint(1000)

	m.raiseAmount = 0
	m.stepRaise(-1)
	assert.GreaterOrEqual(t, m.raiseAmount, wantMin, "decreasing from zero must not wrap")
	assert.LessOrEqual(t, m.raiseAmount, wantMax)

	for range 50 {
		m.stepRaise(-1)
		require.GreaterOrEqual(t, m.raiseAmount, wantMin, "repeated decrease stays legal")
	}

	for range 200 {
		m.stepRaise(+1)
		require.LessOrEqual(t, m.raiseAmount, wantMax, "repeated increase never exceeds the stack")
	}
	assert.Equal(t, wantMax, m.raiseAmount, "increasing eventually reaches the stack")
}

func TestAddChip_StacksOntoTheOpenRaise(t *testing.T) {
	t.Parallel()
	_, m := startedTable(t)
	m.raising = true
	m.raiseAmount = m.raiseMin
	opening := m.raiseAmount

	m.addChip("3")
	assert.Equal(t, opening+25, m.raiseAmount)

	m.addChip("1")
	assert.Equal(t, opening+125, m.raiseAmount)

	for range 50 {
		m.addChip("1")
	}
	assert.Equal(t, m.raiseMax, m.raiseAmount, "chips stop at the top of the band")
}

func TestAddChip_IsANoOpWhenNotRaising(t *testing.T) {
	t.Parallel()
	_, m := startedTable(t)
	m.raising = false
	m.raiseAmount = 0

	m.addChip("1")

	assert.Zero(t, m.raiseAmount, "chips only move inside the raise prompt")
}

func TestConfirm_DealsTheNextHandInsteadOfLeaving(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		engine, m := startedTable(t)

		require.NoError(t, engine.SubmitAction(engine.CurrentPlayerID(), logic.ActionFold{}))
		m.syncState()
		require.True(t, m.handComplete)
		require.False(t, m.matchComplete, "one hand is not the whole match")

		heroDeals := m.canDeal()
		time.Sleep(finale.CarryOverGuard)
		assert.Nil(t, playKey(m, "enter"), "enter between hands never navigates away")
		if !heroDeals {
			assert.True(t, m.handComplete, "the hero cannot deal on another player's button")
			require.NoError(t, engine.SubmitAction(engine.CurrentPlayerID(), logic.ActionNextHand{}))
			m.syncState()
		}

		assert.False(t, m.handComplete, "the next hand is under way")
		assert.Equal(t, 2, m.handNumber)
	})
}

func TestSyncState_UncontestedPotKeepsOpponentCardsHidden(t *testing.T) {
	t.Parallel()
	engine, m := startedTable(t)

	require.NoError(t, engine.SubmitAction(engine.CurrentPlayerID(), logic.ActionFold{}))
	m.syncState()
	require.True(t, m.handComplete)

	for _, s := range m.seats {
		if s.IsHero {
			continue
		}
		assert.Empty(t, s.Hole, "%s never had to show", s.Name)
	}
}

func TestHandOverHint_SaysWhatEscCosts(t *testing.T) {
	t.Parallel()
	_, m := startedTable(t)
	m.handComplete = true
	m.matchComplete = false

	assert.Contains(t, hintText(m.handOverHints()), "forfeit")

	chips := m.heroSeat().Chips
	m.heroSeat().Chips = 0
	assert.Contains(t, hintText(m.handOverHints()), "leave and keep your place")
	m.heroSeat().Chips = chips

	m.matchComplete = true
	assert.NotContains(t, hintText(m.handOverHints()), "forfeit", "the match is over, esc costs nothing")
}

func TestLeaving_AnEliminatedPlayerKeepsTheirPlace(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		chips        uint
		allIn        bool
		handComplete bool
		wantKeeps    bool
	}{
		{name: "eliminated, watching a later hand", wantKeeps: true},
		{name: "just eliminated", allIn: true, handComplete: true, wantKeeps: true},
		{name: "all in with the hand still open", allIn: true},
		{name: "still has chips", chips: 500, handComplete: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, m := startedTable(t)
			hero := m.heroSeat()
			require.NotNil(t, hero)
			hero.Chips, hero.AllIn, m.handComplete = tt.chips, tt.allIn, tt.handComplete

			m.PlayedOut = m.heroPlayedOut()
			m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
			prompt, asking := m.LeaveConfirmScreen()

			require.True(t, asking)
			if tt.wantKeeps {
				assert.Contains(t, tuitest.StripANSI(prompt), "You keep your place")
				assert.NotContains(t, prompt, "forfeit")
			} else {
				assert.Contains(t, tuitest.StripANSI(prompt), "forfeit")
			}
		})
	}
}

func TestHandOverHint_NamesTheHandAboutToBeDealt(t *testing.T) {
	t.Parallel()
	_, m := startedTable(t)
	m.handComplete = true
	m.matchComplete = false
	m.handNumber = 1

	m.Base.MyTurn = true
	assert.Contains(t, hintText(m.handOverHints()), "deal hand 2", "the hero is on the button")

	m.Base.MyTurn = false
	m.Base.CurrentPlayerName = "bob"
	assert.Contains(t, hintText(m.handOverHints()), "hand 2", "and bob is when he is")
}

func TestHandOverHint_ShortensToWholeWords(t *testing.T) {
	t.Parallel()
	_, m := startedTable(t)
	m.handComplete = true

	for _, chips := range []uint{0, 500} {
		m.heroSeat().Chips = chips
		for width := styles.MinWidth; width <= 130; width++ {
			bar := tuitest.StripANSI(styles.NewTheme(true).KeyBar(width, m.handOverHints()...))
			assert.NotRegexp(t, `(?m),$`, bar, "%d chips at %d columns: %s", chips, width, bar)
		}
	}
}

func TestStepRaise_IsANoOpWhenNotRaising(t *testing.T) {
	t.Parallel()
	_, m := startedTable(t)
	m.raising = false
	m.raiseAmount = 0

	m.stepRaise(+1)
	m.stepRaise(-1)

	assert.Zero(t, m.raiseAmount, "no adjustment outside the raise prompt")
}

func TestIdleRemoved_MatchesOnlyOurOwnSeat(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		event game.Event
		want  bool
	}{
		{
			name:  "our own seat taken for idling",
			event: game.Event{Type: game.EventPlayerIdle, PlayerID: testutil.SeatID(1)},
			want:  true,
		},
		{
			name:  "another player idled out",
			event: game.Event{Type: game.EventPlayerIdle, PlayerID: testutil.SeatID(2)},
			want:  false,
		},
		{
			name:  "our own expired turn is not a removal",
			event: game.Event{Type: game.EventTurnTimedOut, PlayerID: testutil.SeatID(1)},
			want:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, m := startedTable(t)

			assert.Equal(t, tt.want, m.IdleRemoved(tt.event))
		})
	}
}

func ownFeed(t *testing.T, engine *game.Engine, m *model) <-chan game.Event {
	t.Helper()
	require.NoError(t, engine.SubmitAction(engine.CurrentPlayerID(), logic.ActionCall{}))
	msg, ok := m.Listen()().(gameview.EventMsg)
	require.True(t, ok, "the view's feed delivered nothing")
	return msg.Source
}

func TestUpdate_IdleRemovalSendsThePlayerHomeWithANotice(t *testing.T) {
	t.Parallel()
	engine, m := startedTable(t)

	_, cmd := m.Update(gameview.EventMsg{
		Type: game.EventPlayerIdle, PlayerID: testutil.SeatID(1),
		Source: ownFeed(t, engine, m),
	})

	require.NotNil(t, cmd)
	change, ok := cmd().(router.ChangeViewMsg)
	require.True(t, ok, "losing the seat ends the table, not the session")
	assert.Equal(t, router.RouteHome, change.ViewName)
	assert.Equal(t, "You missed three turns in a row and lost your seat.", change.Payload.Notice)
}

func TestUpdate_ClockTickReschedulesOnlyWhilePlaying(t *testing.T) {
	t.Parallel()
	engine, m := startedTable(t)
	feed := ownFeed(t, engine, m)

	synctest.Test(t, func(t *testing.T) {
		_, cmd := m.Update(gameview.ClockTickMsg{Source: feed})
		require.NotNil(t, cmd, "a live hand keeps counting down")
		_, isTick := cmd().(gameview.ClockTickMsg)
		assert.True(t, isTick)
	})

	engine.RemovePlayer(testutil.SeatID(2))
	require.True(t, engine.IsFinished())

	_, cmd := m.Update(gameview.ClockTickMsg{Source: feed})
	require.True(t, m.FinaleShowing(), "the forfeit opens the finale")
	require.NotNil(t, cmd)
	_, isTick := cmd().(gameview.ClockTickMsg)
	assert.False(t, isTick, "a finished game must not keep ticking: only the finale's frames run")
}

func TestSyncState_CarriesTheTurnCountdown(t *testing.T) {
	t.Parallel()
	_, m := startedTable(t)

	assert.Positive(t, m.Base.TurnRemaining, "a started hand has a clock running")
	assert.LessOrEqual(t, m.Base.TurnRemaining, game.DefaultTurnTimeout)
}

func heroOnTurn(t *testing.T, engine *game.Engine, m *model) {
	t.Helper()
	if m.Base.MyTurn {
		return
	}
	require.NoError(t, engine.SubmitAction(engine.CurrentPlayerID(), logic.ActionCall{}))
	m.syncState()
	require.True(t, m.Base.MyTurn, "the hero has to be on turn for this test to mean anything")
}

func TestNew_HealthyTableReportsNoError(t *testing.T) {
	t.Parallel()
	engine, m := startedTable(t)

	require.NoError(t, m.ActionErr, "a successful subscription is not an error")
	assert.NotNil(t, ownFeed(t, engine, m), "and the feed is live")
}

func TestSyncState_MatchDoneTracksTheEnginePhase(t *testing.T) {
	t.Parallel()
	engine, m := startedTable(t)

	require.False(t, m.matchComplete, "the match has only just started")

	engine.WithState(func(state *game.State) { state.Phase = game.Finished })
	m.syncState()

	assert.True(t, m.matchComplete)

	engine.WithState(func(state *game.State) { state.Extra = nil })
	m.syncState()

	assert.True(t, m.matchComplete, "a finished engine is a finished match either way")
}

func TestCanAllInAndHeroBusted(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		myTurn       bool
		handComplete bool
		chips        uint
		wantAllIn    bool
		wantBusted   bool
	}{
		{name: "on turn with chips", myTurn: true, chips: 500, wantAllIn: true},
		{name: "not on turn", myTurn: false, chips: 500},
		{name: "hand already over", myTurn: true, handComplete: true, chips: 500},
		{name: "no chips left", myTurn: true, chips: 0, wantBusted: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, m := startedTable(t)

			hero := m.heroSeat()
			require.NotNil(t, hero)
			hero.Chips = tt.chips
			m.allInOK = tt.chips > 0
			m.Base.MyTurn = tt.myTurn
			m.handComplete = tt.handComplete

			assert.Equal(t, tt.wantAllIn, m.canAllIn(), "canAllIn")
			assert.Equal(t, tt.wantBusted, m.heroBusted(), "heroBusted")
		})
	}
}

func TestStepRaise_MovesByExactlyOneChip(t *testing.T) {
	t.Parallel()
	_, m := startedTable(t)
	m.raising = true
	step := smallestChip()
	m.raiseAmount = m.raiseMin + 10*step

	opening := m.raiseAmount
	m.stepRaise(-1)
	assert.Equal(t, opening-step, m.raiseAmount, "one chip down")

	m.stepRaise(+1)
	assert.Equal(t, opening, m.raiseAmount, "and back up")

	m.stepRaise(0)
	assert.Equal(t, opening+step, m.raiseAmount, "only a negative direction steps down")
}

func TestSubmit(t *testing.T) {
	t.Parallel()

	t.Run("an accepted action is applied and clears the error line", func(t *testing.T) {
		t.Parallel()
		engine, m := startedTable(t)
		heroOnTurn(t, engine, m)

		m.ActionErr = assert.AnError
		m.raising = true

		action := game.Action(logic.ActionCheck{})
		if m.toCall > 0 {
			action = logic.ActionCall{}
		}
		m.submit(action)

		require.NoError(t, m.ActionErr, "a successful move clears the previous complaint")
		assert.False(t, m.raising, "and closes the raise prompt")
	})

	t.Run("a rejected action is reported and changes nothing", func(t *testing.T) {
		t.Parallel()
		engine, m := startedTable(t)
		heroOnTurn(t, engine, m)

		street := m.street
		m.submit(logic.ActionRaiseTo{Amount: 1})

		require.Error(t, m.ActionErr, "the player has to be told why nothing happened")
		assert.Equal(t, street, m.street, "and the table has not moved")

		_ = playKey(m, "c")
		require.NoError(t, m.ActionErr, "a refused move does not hold up the next one")
		assert.False(t, m.Base.MyTurn && m.street == street, "the call or check went through")
	})

	t.Run("acting out of turn never reaches the engine", func(t *testing.T) {
		t.Parallel()
		_, m := startedTable(t)
		m.Base.MyTurn = false
		m.ActionErr = nil

		m.submit(logic.ActionFold{})

		require.NoError(t, m.ActionErr, "there is nothing to report, the key is simply not ours")
		assert.False(t, m.handComplete, "and the hand is untouched")
	})
}

func TestBuildSeats_TurnMarkerNamesOneLiveSeat(t *testing.T) {
	t.Parallel()
	engine, m := startedTable(t)

	onTurn := make([]string, 0, 1)
	for _, s := range m.seats {
		if s.IsTurn {
			onTurn = append(onTurn, s.PlayerID)
		}
	}
	require.Len(t, onTurn, 1, "one seat, and only one, is on turn")
	assert.Equal(t, engine.CurrentPlayerID(), onTurn[0])

	require.NoError(t, engine.SubmitAction(engine.CurrentPlayerID(), logic.ActionFold{}))
	m.syncState()
	require.True(t, m.handComplete)

	for _, s := range m.seats {
		assert.Falsef(t, s.IsTurn, "%s cannot be on turn between hands", s.Name)
	}
}

func TestView_CountdownIsDrawnOnTheSeatOnTurn(t *testing.T) {
	t.Parallel()
	_, m := startedTable(t)

	rendered := tuitest.StripANSI(m.View().Content)

	clock := tuitest.StripANSI(gameview.RenderTurnClock(m.Global.Palette(), m.Base.TurnRemaining, m.Base.MyTurn))
	require.NotEmpty(t, clock, "a started hand has a clock running")
	assert.Equal(t, 1, strings.Count(rendered, clock),
		"the countdown is drawn exactly once, on the seat that owes an action")
}

func TestView_NoCountdownBetweenHands(t *testing.T) {
	t.Parallel()
	engine, m := startedTable(t)
	require.NoError(t, engine.SubmitAction(engine.CurrentPlayerID(), logic.ActionFold{}))
	m.syncState()
	require.True(t, m.handComplete)

	for _, s := range m.seats {
		assert.Falsef(t, s.IsTurn, "%s cannot be on turn between hands", s.Name)
	}
}

func TestRenderHandOver_AChoppedPotNamesBothWinners(t *testing.T) {
	t.Parallel()
	engine, m := startedTable(t)
	m.Global.Width, m.Global.Height = 120, 50

	spade := func(r deck.Rank) deck.Card { return deck.Card{Rank: r, Suit: deck.Spades} }
	burn := deck.Card{Rank: deck.Four, Suit: deck.Diamonds}
	engine.WithState(func(state *game.State) {
		state.Players[0].Cards = []deck.Card{{Rank: deck.Two, Suit: deck.Hearts}, {Rank: deck.Three, Suit: deck.Hearts}}
		state.Players[1].Cards = []deck.Card{{Rank: deck.Two, Suit: deck.Clubs}, {Rank: deck.Three, Suit: deck.Clubs}}
		state.Deck = deck.New([]deck.Card{
			spade(deck.Ten), burn, spade(deck.Jack), burn, spade(deck.Queen), spade(deck.King), spade(deck.Ace), burn,
		})
	})
	require.NoError(t, engine.SubmitAction(engine.CurrentPlayerID(), logic.ActionAllIn{}))
	require.NoError(t, engine.SubmitAction(engine.CurrentPlayerID(), logic.ActionCall{}))
	m.syncState()

	out := tuitest.StripANSI(m.View().Content)

	assert.Contains(t, out, "split the pot (2000) with a straight flush")
	assert.Contains(t, out, "alice")
	assert.Contains(t, out, "bob")
	assert.NotContains(t, out, "wins the hand", "a chop is not one player's win")
}

func heroCheckedTo(t *testing.T, engine *game.Engine, m *model) {
	t.Helper()
	for range 6 {
		if m.Base.MyTurn && m.toCall == 0 {
			return
		}
		id := engine.CurrentPlayerID()
		if engine.SubmitAction(id, logic.ActionCheck{}) != nil {
			require.NoError(t, engine.SubmitAction(id, logic.ActionCall{}))
		}
		m.syncState()
	}
	t.Fatal("the hero was never checked to")
}

func TestFold_IsNeitherOfferedNorAcceptedWhenCheckingIsFree(t *testing.T) {
	t.Parallel()
	engine, m := startedTable(t)
	heroCheckedTo(t, engine, m)

	bar := tuitest.StripANSI(m.renderActionBar())
	assert.Contains(t, bar, "c check")
	assert.NotContains(t, bar, "f fold")

	_, _ = m.Update(tuitest.Key("f"))

	assert.True(t, m.Base.MyTurn, "the hero still has the check to make")
	assert.False(t, m.heroSeat().Folded)
	assert.False(t, m.handComplete)
}

func TestAllIn_AsksOnceBeforeTheStackGoesIn(t *testing.T) {
	t.Parallel()
	_, m := tableOnTurn(t, 3)
	stack := m.heroSeat().Chips

	_, _ = m.Update(tuitest.Key("a"))

	assert.Contains(t, tuitest.StripANSI(m.renderActionBar()), fmt.Sprintf("All in for %d?", stack))
	assert.Equal(t, stack, m.heroSeat().Chips, "nothing is committed until the hero answers")

	_, _ = m.Update(tuitest.Key("f"))

	assert.NotContains(t, m.renderActionBar(), "All in for")
	assert.Equal(t, stack, m.heroSeat().Chips)
	assert.False(t, m.heroSeat().Folded, "the key that takes the question back plays nothing")
	require.True(t, m.Base.MyTurn)

	_, _ = m.Update(tuitest.Key("a"))
	_ = playKey(m, "y")

	assert.Zero(t, m.heroSeat().Chips)
	assert.True(t, m.heroSeat().AllIn)
}

func TestAllIn_EscTakesTheQuestionBackWithoutAskingToLeave(t *testing.T) {
	t.Parallel()
	_, m := tableOnTurn(t, 3)

	_, _ = m.Update(tuitest.Key("a"))
	_, cmd := m.Update(tuitest.Key("esc"))

	assert.Nil(t, cmd)
	assert.Nil(t, m.pendingAllIn)
	assert.NotContains(t, m.View().Content, "Leave and forfeit this game?")
}

func TestSyncState_DropsTheAllInQuestionWhenTheTurnIsLost(t *testing.T) {
	t.Parallel()
	engine, m := tableOnTurn(t, 3)

	_, _ = m.Update(tuitest.Key("a"))
	require.NoError(t, engine.SubmitAction(m.HeroID(), logic.ActionFold{}))
	m.syncState()

	assert.Nil(t, m.pendingAllIn)
}

func TestSyncState_DropsAPromptThatBelongsToAnotherDecision(t *testing.T) {
	t.Parallel()
	for name, movedOn := range map[string]func(*model){
		"another street": func(m *model) { m.street = "River" },
		"another hand":   func(m *model) { m.handNumber-- },
		"the hand ended": func(m *model) { m.handComplete = !m.handComplete },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, m := tableOnTurn(t, 3)
			_, _ = m.Update(tuitest.Key("a"))
			m.syncState()
			require.NotNil(t, m.pendingAllIn, "a refresh within the decision must not close the prompt")

			m.raising = true
			movedOn(m)
			m.syncState()

			require.True(t, m.Base.MyTurn)
			assert.Nil(t, m.pendingAllIn)
			assert.False(t, m.raising)
		})
	}
}

func TestAllIn_EveryWayToShoveAsksTheSameQuestionFirst(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		setup func(t *testing.T, engine *game.Engine, m *model)
		keys  []string
	}{
		{name: "a", keys: []string{"a"}},
		{name: "raising to the whole stack", keys: []string{"r", "1", "1", "1", "1", "1", "1", "1", "1", "1", "1", "enter"}},
		{
			name: "calling with the whole stack",
			setup: func(t *testing.T, engine *game.Engine, m *model) {
				t.Helper()
				engine.WithState(func(state *game.State) { extra(t, state).Seats[m.HeroID()].Chips = 15 })
				m.syncState()
			},
			keys: []string{"c"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			engine, m := tableOnTurn(t, 3)
			if tt.setup != nil {
				tt.setup(t, engine, m)
			}
			stack := m.heroSeat().Chips

			for _, key := range tt.keys {
				_, _ = m.Update(tuitest.Key(key))
			}

			assert.Contains(t, tuitest.StripANSI(m.renderActionBar()), fmt.Sprintf("All in for %d?", stack))
			assert.Equal(t, stack, m.heroSeat().Chips, "nothing is committed until the hero answers")

			_ = playKey(m, "y")

			assert.Zero(t, m.heroSeat().Chips)
			assert.True(t, m.heroSeat().AllIn)
		})
	}
}

func TestAllIn_ARaiseShortOfTheStackGoesInWithoutAsking(t *testing.T) {
	t.Parallel()
	_, m := tableOnTurn(t, 3)

	_, _ = m.Update(tuitest.Key("r"))
	_ = playKey(m, "enter")

	assert.Nil(t, m.pendingAllIn)
	assert.Equal(t, uint(100), m.heroSeat().Bet)
	assert.False(t, m.Base.MyTurn)
}

func TestView_AHeadsUpLeaverIsNamedAndRanked(t *testing.T) {
	t.Parallel()
	engine, m := startedTable(t)
	var bob string
	engine.WithState(func(state *game.State) { bob = otherSeat(t, state, m.HeroID()).ID })

	engine.RemovePlayer(bob)
	m.Global.Width, m.Global.Height = styles.MinWidth, styles.MinHeight
	m.syncState()

	out := tuitest.StripANSI(m.View().Content)
	assert.Contains(t, out, "MATCH COMPLETE - alice wins")
	assert.Contains(t, out, "bob left the table")
	assert.Regexp(t, `1\. alice .*\n.*2\. bob .*left`, out)
}

func TestSyncState_ShowsTheSidePotOnceTheRoundCloses(t *testing.T) {
	t.Parallel()
	engine, m := tableOnTurn(t, 3)
	engine.WithState(func(state *game.State) {
		e := extra(t, state)
		e.Seats[m.HeroID()].Chips -= 600
		e.Seats[otherSeat(t, state, m.HeroID()).ID].Chips += 600
	})
	require.NoError(t, engine.SubmitAction(m.HeroID(), logic.ActionAllIn{}))
	for _, action := range []game.Action{
		logic.ActionCall{}, logic.ActionCall{}, logic.ActionRaiseTo{Amount: 100}, logic.ActionCall{},
	} {
		require.NoError(t, engine.SubmitAction(engine.CurrentPlayerID(), action))
	}
	m.syncState()

	assert.Equal(t, []uint{1200, 200}, m.pots)
	assert.Contains(t, tuitest.StripANSI(m.renderCenter(true)), "main 1200 · side 200")
}

func TestRaisePrompt_AKeyItDoesNotOfferPlaysNoMove(t *testing.T) {
	t.Parallel()
	for _, key := range []string{"c", "f"} {
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			engine, m := startedTable(t)
			engine.WithState(func(s *game.State) { s.CurrentTurn = 0 })
			m.syncState()
			_, _ = m.Update(tuitest.Key("r"))
			require.True(t, m.raising)
			onTurn := engine.CurrentPlayerID()

			_, _ = m.Update(tuitest.Key(key))

			assert.True(t, m.raising)
			assert.Equal(t, onTurn, engine.CurrentPlayerID(), "the key played a move")
			engine.WithState(func(s *game.State) { assert.False(t, extra(t, s).HandComplete(), "the key folded") })
		})
	}
}

func TestAllIn_ACapitalYIsAYes(t *testing.T) {
	t.Parallel()
	_, m := tableOnTurn(t, 3)

	_, _ = m.Update(tuitest.Key("a"))
	_ = playKey(m, "Y")

	assert.True(t, m.heroSeat().AllIn)
}

func TestBeginRaise_PressedAgainKeepsTheAmount(t *testing.T) {
	t.Parallel()
	_, m := tableOnTurn(t, 3)
	for _, key := range []string{"r", "1", "2"} {
		_, _ = m.Update(tuitest.Key(key))
	}
	built := m.raiseAmount
	require.Greater(t, built, m.raiseMin)

	_, _ = m.Update(tuitest.Key("r"))

	assert.True(t, m.raising)
	assert.Equal(t, built, m.raiseAmount)
}
