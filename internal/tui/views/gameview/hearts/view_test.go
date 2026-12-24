package hearts

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	logic "github.com/Pieczasz/tty-cards/internal/game/hearts"
	"github.com/Pieczasz/tty-cards/internal/testutil"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"
	"github.com/Pieczasz/tty-cards/internal/tui/views/gameview"

	lg "charm.land/lipgloss/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestView_HandOverShowsScores(t *testing.T) {
	t.Parallel()
	m := &model{
		Global: router.GlobalContext{
			Theme:  styles.NewTheme(true),
			Width:  80,
			Height: 24,
		},
		Base: gameview.BaseState{Phase: game.Playing, Seats: []game.PlayerSnapshot{
			{ID: "1", Name: "alice"}, {ID: "2", Name: "bob"},
			{ID: "3", Name: "carol"}, {ID: "4", Name: "dave"},
		}},
		handPhase:        logic.PhaseHandOver,
		handNumber:       2,
		chargedPoints:    map[string]int{"1": 5, "2": 8, "3": 3, "4": 10},
		cumulativeScores: map[string]int{"1": 25, "2": 8, "3": 18, "4": 17},
	}

	out := m.View().Content
	require.NotEmpty(t, out)
	assert.Contains(t, out, "HAND 2 COMPLETE")
	assert.Contains(t, out, "alice")
	assert.Contains(t, out, "25")
}

func TestView_NextHandHintOnlyWhenOnTurn(t *testing.T) {
	t.Parallel()
	m := &model{
		Global:    router.GlobalContext{Theme: styles.NewTheme(true), Width: 80, Height: 24},
		Base:      gameview.BaseState{Phase: game.Playing, Seats: []game.PlayerSnapshot{{ID: "1", Name: "alice"}}, CurrentPlayerName: "bob"},
		handPhase: logic.PhaseHandOver, handNumber: 1,
	}

	assert.NotContains(t, tuitest.StripANSI(m.View().Content), "enter deal hand 2")
	assert.Contains(t, tuitest.StripANSI(m.View().Content), "waiting for bob to deal hand 2")

	m.Base.MyTurn = true
	assert.Contains(t, tuitest.StripANSI(m.View().Content), "enter deal hand 2")
}

func TestView_HeartsBrokenIndicator(t *testing.T) {
	t.Parallel()
	m := &model{
		Global:       router.GlobalContext{Theme: styles.NewTheme(true)},
		heartsBroken: true,
		trickCards:   map[string]deck.Card{},
	}
	assert.Contains(t, m.renderHeartsBrokenIndicator(), "broken")
	m.heartsBroken = false
	assert.Contains(t, m.renderHeartsBrokenIndicator(), "not yet broken")
}

func TestOpponentAt_RefusesATableThatIsNotFourHanded(t *testing.T) {
	t.Parallel()

	m := &model{
		Global: router.GlobalContext{Theme: styles.NewTheme(true), Width: 100, Height: 30},
		Bound:  game.Bind(&game.Engine{}, "1"),
		Base: gameview.BaseState{
			Phase: game.Playing,
			Seats: []game.PlayerSnapshot{
				{ID: "1", Name: "alice", HandSize: 13},
				{ID: "2", Name: "bob", HandSize: 13},
				{ID: "3", Name: "carol", HandSize: 13},
			},
			Opponents: []game.PlayerSnapshot{
				{ID: "2", Name: "bob", HandSize: 13},
				{ID: "3", Name: "carol", HandSize: 13},
			},
		},
		trickCards: map[string]deck.Card{},
	}

	for rel := range 3 {
		_, ok := m.opponentAt(rel)
		assert.Falsef(t, ok, "rel %d must not resolve on a three-handed table", rel)
	}

	out := m.View().Content
	assert.Contains(t, out, "bob")
	assert.Contains(t, out, "carol")
	assert.NotContains(t, out, "alice", "the hero is never drawn as an opponent")
}

func TestOpponentAt_MapsTheThreeEdgesAtAFullTable(t *testing.T) {
	t.Parallel()

	m := &model{
		Bound: game.Bind(&game.Engine{}, "3"),
		Base: gameview.BaseState{
			Seats:     []game.PlayerSnapshot{{ID: "1"}, {ID: "2"}, {ID: "3"}, {ID: "4"}},
			Opponents: []game.PlayerSnapshot{{ID: "4"}, {ID: "1"}, {ID: "2"}},
		},
	}

	seen := make([]string, 0, 3)
	for rel := range 3 {
		o, ok := m.opponentAt(rel)
		require.Truef(t, ok, "rel %d", rel)
		seen = append(seen, o.ID)
	}
	assert.Equal(t, []string{"4", "1", "2"}, seen, "clockwise from the hero, hero excluded")

	zones := gameview.SplitZones(m.Base.Opponents)
	edges := []string{zones.Left[0].ID, zones.Top[0].ID, zones.Right[0].ID}
	assert.Equal(t, seen, edges, "each trick card sits in front of the seat the table draws")
}

func TestView_TheWholeTrickIsVisibleAtEverySize(t *testing.T) {
	t.Parallel()

	seats := []game.PlayerSnapshot{
		{ID: "1", Name: "alice", HandSize: 10},
		{ID: "2", Name: "bob", HandSize: 10},
		{ID: "3", Name: "carol", HandSize: 10},
		{ID: "4", Name: "dave", HandSize: 10},
	}
	trick := map[string]deck.Card{
		"1": {Rank: deck.Ace, Suit: deck.Spades},
		"2": {Rank: deck.King, Suit: deck.Hearts},
		"3": {Rank: deck.Queen, Suit: deck.Diamonds},
		"4": {Rank: deck.Jack, Suit: deck.Clubs},
	}

	for _, size := range []struct{ Width, Height int }{{64, 20}, {80, 24}, {100, 30}, {120, 40}} {
		t.Run(fmt.Sprintf("%dx%d", size.Width, size.Height), func(t *testing.T) {
			t.Parallel()

			m := &model{
				Global: router.GlobalContext{Theme: styles.NewTheme(true), Width: size.Width, Height: size.Height},
				Bound:  game.Bind(&game.Engine{}, "1"),
				Base: gameview.BaseState{
					Phase: game.Playing, Seats: seats, Opponents: seats[1:],
					Hand: []deck.Card{{Rank: deck.Two, Suit: deck.Clubs}},
				},
				trickCards: trick,
			}

			out := tuitest.StripANSI(m.View().Content)
			labels := map[deck.Rank]string{deck.Ace: "A", deck.King: "K", deck.Queen: "Q", deck.Jack: "J"}
			for id, card := range trick {
				assert.Containsf(t, out, labels[card.Rank],
					"the card played from seat %s is not on screen", id)
			}
		})
	}
}

func fourHanded(width, height int) *model {
	seats := []game.PlayerSnapshot{
		{ID: "1", Name: "alice", HandSize: 13},
		{ID: "2", Name: "bob", HandSize: 13},
		{ID: "3", Name: "carol", HandSize: 13},
		{ID: "4", Name: "dave", HandSize: 13},
	}
	hand := make([]deck.Card, 0, 13)
	for i := range 13 {
		hand = append(hand, deck.Card{Rank: deck.Rank(i + 1), Suit: deck.Hearts})
	}
	return &model{
		Global: router.GlobalContext{Theme: styles.NewTheme(true), Width: width, Height: height},
		Bound:  game.Bind(&game.Engine{}, "1"),
		Base: gameview.BaseState{
			Phase:             game.Playing,
			MyTurn:            true,
			Hand:              hand,
			Seats:             seats,
			Opponents:         seats[1:],
			CurrentPlayerName: "alice",
			CurrentPlayerID:   "1",
			TurnRemaining:     11 * time.Second,
		},
		handPhase:        logic.PhaseTrickPlay,
		trickCards:       map[string]deck.Card{"2": {Rank: deck.Queen, Suit: deck.Spades}},
		chargedPoints:    map[string]int{"1": 0, "2": 13, "3": 0, "4": 0},
		cumulativeScores: map[string]int{"1": 12, "2": 40, "3": 7, "4": 0},
		handNumber:       4,
		passDirection:    logic.PassLeft,
		passSelected:     map[deck.Card]struct{}{},
	}
}

func TestView_EveryScreenFitsTheTerminal(t *testing.T) {
	t.Parallel()

	screens := map[string]func(*model){
		"trick play": func(*model) {},
		"the pass phase": func(m *model) {
			m.handPhase = logic.PhasePassing
			m.passSelected = map[deck.Card]struct{}{m.Base.Hand[0]: {}, m.Base.Hand[3]: {}}
		},
		"the hand summary": func(m *model) { m.handPhase = logic.PhaseHandOver },
		"the match over": func(m *model) {
			m.matchComplete = true
			m.Base.Phase = game.Finished
			m.Base.WinnerName = "carol"
		},
		"a moon shot with the last trick": func(m *model) {
			m.handPhase = logic.PhaseHandOver
			m.Base.Seats[1].Name = "b_sixteen_letter"
			m.moonShooter, m.trickTaker = "2", "2"
			m.trickCards = map[string]deck.Card{
				"1": {Rank: deck.Ten, Suit: deck.Spades}, "2": {Rank: deck.Queen, Suit: deck.Spades},
				"3": {Rank: deck.Two, Suit: deck.Hearts}, "4": {Rank: deck.Ace, Suit: deck.Diamonds},
			}
		},
		"a seat lost mid-hand": func(m *model) {
			m.Base.Seats = m.Base.Seats[:3]
			m.Base.Opponents = m.Base.Seats[1:]
		},
	}

	for _, size := range tuitest.FitSizes {
		for name, setup := range screens {
			sub := fmt.Sprintf("%dx%d_%s", size.Width, size.Height, strings.ReplaceAll(name, " ", "_"))
			t.Run(sub, func(t *testing.T) {
				t.Parallel()
				m := fourHanded(size.Width, size.Height)
				setup(m)

				out := m.View().Content
				assert.LessOrEqual(t, lg.Width(out), size.Width)
				assert.LessOrEqual(t, lg.Height(out), size.Height)
			})
		}
	}
}

func TestKeyHints_FollowTheStage(t *testing.T) {
	t.Parallel()

	m := fourHanded(100, 40)
	assert.Equal(t, keyHintsPlay, m.keyHints())

	m.handPhase = logic.PhasePassing
	assert.Equal(t, keyHintsPass, m.keyHints())
}

func TestView_OffTurnHintsOfferNoPlayKeys(t *testing.T) {
	t.Parallel()

	for _, phase := range []logic.Phase{logic.PhasePassing, logic.PhaseTrickPlay} {
		m := fourHanded(80, 40)
		m.handPhase = phase
		m.Base.MyTurn = false

		out := tuitest.StripANSI(m.View().Content)
		assert.NotContains(t, out, "space pick", "phase %v", phase)
		assert.NotContains(t, out, "enter ", "phase %v", phase)
		assert.Contains(t, out, "←/→ select", "phase %v: the cursor still moves", phase)
	}
}

func TestRenderPassDirection_ShowsOnlyDuringThePass(t *testing.T) {
	t.Parallel()

	m := fourHanded(100, 40)
	assert.Empty(t, m.renderPassDirection(), "trick play has no pass direction")

	m.handPhase = logic.PhasePassing
	assert.Contains(t, m.renderPassDirection(), "Pass: ")
}

func TestRenderTrickSlot_DrawsAPlaceholderForASeatYetToPlay(t *testing.T) {
	t.Parallel()
	m := fourHanded(100, 40)

	for _, mini := range []bool{false, true} {
		t.Run(fmt.Sprintf("mini=%v", mini), func(t *testing.T) {
			t.Parallel()
			assert.NotEmpty(t, m.renderTrickSlot("2", mini), "bob has played")
			assert.NotEmpty(t, m.renderTrickSlot("3", mini), "carol has not, but keeps her slot")
			assert.NotEmpty(t, m.renderTrickSlot("", mini), "and so does a seat that is not there")
		})
	}
}

func TestScoreboard_ShowsEverySeatsHandAndTotal(t *testing.T) {
	t.Parallel()

	m := fourHanded(120, 50)
	m.handPhase = logic.PhaseHandOver

	out := m.View().Content
	for _, name := range []string{"alice", "bob", "carol", "dave"} {
		assert.Contains(t, out, name)
	}
	assert.Contains(t, out, "HAND 4 COMPLETE")

	m.matchComplete = true
	m.Base.WinnerName = "bob"
	assert.Contains(t, m.View().Content, "MATCH COMPLETE - bob wins")
}

func TestView_ShowsTheLastRejectedActionAndStillFits(t *testing.T) {
	t.Parallel()

	m := fourHanded(styles.MinWidth, styles.MinHeight)
	m.ActionErr = errNeedThreeCards

	out := m.View().Content
	assert.Contains(t, out, "exactly 3 cards")
	assert.LessOrEqual(t, lg.Height(out), styles.MinHeight)
}

func TestView_WaitingScreen(t *testing.T) {
	t.Parallel()

	m := fourHanded(80, 24)
	m.Base.Phase = game.Waiting
	assert.Contains(t, m.View().Content, "Waiting for the game to start")
}

func TestView_AMatchCutShortByALeaveSaysSo(t *testing.T) {
	t.Parallel()
	engine, m := startedTable(t)

	engine.RemovePlayer(testutil.SeatID(4))
	m.syncState()
	out := tuitest.StripANSI(m.View().Content)

	assert.Contains(t, out, "MATCH ENDED EARLY - dave left the table")
	assert.NotContains(t, out, "wins", "an interrupted match named a winner")
}

func TestView_ARulesErrorShowsTheScoreboard(t *testing.T) {
	t.Parallel()
	m := fourHanded(80, 24)
	m.Base.Phase = game.Finished
	m.Base.EndReason = game.EndReasonRulesError

	out := tuitest.StripANSI(m.View().Content)
	assert.NotContains(t, out, "Winner:")
	assert.Contains(t, out, "table error")
	assert.Contains(t, out, "40", "bob's total")
	assert.Contains(t, out, "enter back to lobby")
}

func TestView_ThePassHintFollowsTheSelection(t *testing.T) {
	t.Parallel()

	for _, size := range tuitest.FitSizes {
		m := fourHanded(size.Width, size.Height)
		m.handPhase = logic.PhasePassing
		at := fmt.Sprintf("%dx%d", size.Width, size.Height)

		m.Update(tuitest.Key("enter"))
		require.ErrorIs(t, m.ActionErr, errNeedThreeCards, at)

		for i, want := range []string{"1/3 picked", "2/3 picked", "enter pass 3"} {
			m.Selected = i
			m.Update(tuitest.Key("space"))
			out := tuitest.StripANSI(m.View().Content)
			assert.Contains(t, out, want, "%s after %d cards", at, i+1)
			assert.NotContains(t, out, "pick exactly", "%s: the refusal outlived the selection it was about", at)
			assert.LessOrEqual(t, lg.Height(out), size.Height, at)
		}
	}
}

func TestView_ACompactHandShowsTheCursorOnAStagedCard(t *testing.T) {
	t.Parallel()

	for _, size := range []tuitest.Size{{Width: 64, Height: 20}, {Width: 80, Height: 24}} {
		m := fourHanded(size.Width, size.Height)
		m.handPhase = logic.PhasePassing
		m.passSelected = map[deck.Card]struct{}{m.Base.Hand[2]: {}, m.Base.Hand[3]: {}}
		m.Selected = 2

		out := tuitest.StripANSI(m.View().Content)
		assert.Contains(t, out, ">3♥*", "%dx%d: the cursor is lost on a staged card", size.Width, size.Height)
		assert.Contains(t, out, " 4♥*", "%dx%d", size.Width, size.Height)
	}
}

func TestView_ChoosingThePassNeverPushesTheHandOffTheEdge(t *testing.T) {
	t.Parallel()
	_, m := tableOnTurn(t)
	require.Equal(t, logic.PhasePassing, m.handPhase)
	m.Global.Height = 40
	for _, c := range m.Base.Hand[:logic.CardsToPass] {
		m.passSelected[c] = struct{}{}
	}

	for width := styles.MinWidth; width <= 160; width++ {
		m.Global.Width = width
		hand := m.renderPlayerSection()
		assert.LessOrEqual(t, styles.Width(hand), width, "at %d columns:\n%s", width, tuitest.StripANSI(hand))
	}
}
