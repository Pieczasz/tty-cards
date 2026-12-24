package ginrummy

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	logic "github.com/Pieczasz/tty-cards/internal/game/ginrummy"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"
	"github.com/Pieczasz/tty-cards/internal/tui/views"
	"github.com/Pieczasz/tty-cards/internal/tui/views/gameview"

	lg "charm.land/lipgloss/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestView_ActionBarHints(t *testing.T) {
	t.Parallel()
	m := &model{
		Global: router.GlobalContext{
			Theme:  styles.NewTheme(true),
			Width:  80,
			Height: 40,
		},
		Base: gameview.BaseState{
			Phase:  game.Playing,
			MyTurn: true,
			Hand:   []deck.Card{{Rank: deck.Ace, Suit: deck.Spades}},
			Seats:  aliceAndBob,
		},
		handPhase:  logic.PhaseAwaitingDraw,
		handNumber: 1,
	}

	out := m.View().Content
	require.NotEmpty(t, out)
	assert.Contains(t, out, "draw stock")

	m.handPhase = logic.PhaseAwaitingDiscard
	out = m.View().Content
	assert.Contains(t, out, "knock")
}

func TestView_HandOverWallBanner(t *testing.T) {
	t.Parallel()
	m := &model{
		Global: router.GlobalContext{
			Theme:  styles.NewTheme(true),
			Width:  80,
			Height: 24,
		},
		Base:             gameview.BaseState{Phase: game.Playing, Seats: aliceAndBob},
		handPhase:        logic.PhaseHandOver,
		handNumber:       2,
		lastHandResult:   &logic.HandResult{Outcome: logic.OutcomeWall},
		cumulativeScores: map[string]int{"1": 10, "2": 5},
	}

	out := m.View().Content
	require.NotEmpty(t, out)
	assert.Contains(t, out, "HAND 2 COMPLETE")
	assert.Contains(t, out, "WALL")
}

func TestView_HandOverWallNamesItsCause(t *testing.T) {
	t.Parallel()

	for _, cause := range []string{"stock exhausted", "turn limit"} {
		t.Run(cause, func(t *testing.T) {
			t.Parallel()
			m := viewAt(80, 24)
			m.handPhase = logic.PhaseHandOver
			m.lastHandResult = &logic.HandResult{Outcome: logic.OutcomeWall, WallCause: cause}

			out := tuitest.StripANSI(m.View().Content)
			assert.Contains(t, out, "WALL - "+cause+", no score")
		})
	}
}

func TestView_InterruptedMatchDoesNotNameAWinner(t *testing.T) {
	t.Parallel()
	m := &model{
		Global: router.GlobalContext{Theme: styles.NewTheme(true), Width: 80, Height: 24},
		Base: gameview.BaseState{
			Phase: game.Finished, EndReason: game.EndReasonInterrupted, WinnerName: "alice",
			Seats: aliceAndBob[:1], Leavers: aliceAndBob[1:],
		},
		handPhase:        logic.PhaseHandOver,
		handNumber:       2,
		matchComplete:    true,
		cumulativeScores: map[string]int{"1": 0, "2": 0},
	}

	out := tuitest.StripANSI(m.View().Content)
	assert.Contains(t, out, "MATCH ENDED EARLY - bob left the table")
	assert.NotContains(t, out, "wins")
}

var aliceAndBob = []game.PlayerSnapshot{{ID: "1", Name: "alice"}, {ID: "2", Name: "bob"}}

func handOf(n int) []deck.Card {
	suits := []deck.Suit{deck.Spades, deck.Hearts, deck.Diamonds, deck.Clubs}
	hand := make([]deck.Card, 0, n)
	for i := range n {
		hand = append(hand, deck.Card{Rank: deck.Rank(i%13 + 1), Suit: suits[i%len(suits)]})
	}
	return hand
}

func viewAt(width, height int) *model {
	opponent := game.PlayerSnapshot{ID: "2", Name: "bob", HandSize: 10}
	return &model{
		Global: router.GlobalContext{Theme: styles.NewTheme(true), Width: width, Height: height},
		Base: gameview.BaseState{
			Phase:             game.Playing,
			MyTurn:            true,
			Hand:              handOf(11),
			TopDiscard:        deck.Card{Rank: deck.Seven, Suit: deck.Clubs},
			Seats:             []game.PlayerSnapshot{{ID: "1", Name: "alice", HandSize: 11}, opponent},
			Opponents:         []game.PlayerSnapshot{opponent},
			DeckSize:          20,
			CurrentPlayerName: "alice",
			CurrentPlayerID:   "1",
			TurnRemaining:     9 * time.Second,
		},
		handPhase:        logic.PhaseAwaitingDiscard,
		handNumber:       3,
		cumulativeScores: map[string]int{"1": 40, "2": 22},
	}
}

func TestView_FitsTheTerminal(t *testing.T) {
	t.Parallel()

	screens := map[string]func(*model){
		"the table":        func(*model) {},
		"awaiting a draw":  func(m *model) { m.handPhase = logic.PhaseAwaitingDraw },
		"the hand summary": func(m *model) { m.handPhase = logic.PhaseHandOver; m.lastHandResult = knockResult() },
		"a gin":            func(m *model) { m.handPhase = logic.PhaseHandOver; m.lastHandResult = ginResult() },
		"the match over": func(m *model) {
			m.matchComplete = true
			m.Base.Phase = game.Finished
			m.Base.WinnerName = "alice"
			m.lastHandResult = knockResult()
		},
		"a forfeit": func(m *model) {
			m.Base.Phase = game.Finished
			m.Base.EndReason = game.EndReasonForfeit
			m.Base.WinnerName = "alice"
			m.Base.Seats = m.Base.Seats[:1]
			m.Base.Leavers = []game.PlayerSnapshot{{ID: "2", Name: "bob"}}
		},
		"the hand limit": func(m *model) {
			m.matchComplete = true
			m.endedOnHandLimit = true
			m.Base.Phase = game.Finished
			m.Base.WinnerName = "a_sixteen_letter"
			m.Base.Seats[0].Name = "a_sixteen_letter"
			m.Base.Seats[1].Name = "b_sixteen_letter"
			m.lastHandResult = knockResult()
		},
	}

	for _, size := range tuitest.FitSizes {
		for name, setup := range screens {
			t.Run(fmt.Sprintf("%dx%d_%s", size.Width, size.Height, strings.ReplaceAll(name, " ", "_")), func(t *testing.T) {
				t.Parallel()
				m := viewAt(size.Width, size.Height)
				setup(m)

				out := m.View().Content
				assert.LessOrEqual(t, lg.Width(out), size.Width)
				assert.LessOrEqual(t, lg.Height(out), size.Height)
			})
		}
	}
}

func knockResult() *logic.HandResult {
	return &logic.HandResult{
		Outcome: logic.OutcomeKnock,
		KnockerMelds: [][]deck.Card{
			{{Rank: deck.Four, Suit: deck.Spades}, {Rank: deck.Four, Suit: deck.Hearts}, {Rank: deck.Four, Suit: deck.Clubs}},
			{{Rank: deck.Five, Suit: deck.Hearts}, {Rank: deck.Six, Suit: deck.Hearts}, {Rank: deck.Seven, Suit: deck.Hearts}},
		},
		KnockerDeadwood:        []deck.Card{{Rank: deck.Ace, Suit: deck.Diamonds}, {Rank: deck.Four, Suit: deck.Diamonds}},
		KnockerDeadwoodPoints:  5,
		DefenderDeadwood:       []deck.Card{{Rank: deck.King, Suit: deck.Clubs}, {Rank: deck.Nine, Suit: deck.Spades}},
		DefenderDeadwoodPoints: 19,
		LaidOffCards:           []deck.Card{{Rank: deck.Eight, Suit: deck.Hearts}},
		ScoreDelta:             14,
		Knocker:                "1",
		Defender:               "2",
		Winner:                 "1",
	}
}

func ginResult() *logic.HandResult {
	r := knockResult()
	r.Outcome = logic.OutcomeGin
	r.LaidOffCards = nil
	r.KnockerDeadwood, r.KnockerDeadwoodPoints = nil, 0
	return r
}

func TestView_HandOverDrawsTheKnockersDeadwoodAndNamesEveryGroup(t *testing.T) {
	t.Parallel()

	sizes := append([]tuitest.Size{{Width: 160, Height: 50}, {Width: 100, Height: 30}}, tuitest.FitSizes...)
	for _, size := range sizes {
		for _, heroID := range []string{"1", "2"} {
			t.Run(fmt.Sprintf("%dx%d_seat_%s", size.Width, size.Height, heroID), func(t *testing.T) {
				t.Parallel()
				m := viewAt(size.Width, size.Height)
				m.Base.CurrentPlayerID = heroID
				m.handPhase = logic.PhaseHandOver
				m.lastHandResult = knockResult()

				out := tuitest.StripANSI(m.View().Content)
				assert.NotContains(t, out, "opponent", "a label must not depend on who is looking")
				assert.NotContains(t, out, "knocker melds")
				assert.Contains(t, out, "alice's melds")
				assert.Contains(t, out, "bob's deadwood after layoffs")
				assert.Contains(t, out, "laid off by bob")
				drawnSmall := strings.Contains(out, "[ 4♦]") && strings.Contains(out, "[ A♦]")
				assert.True(t, drawnSmall || strings.Contains(out, "│ deadwood"), "the knocker's deadwood is drawn:\n%s", out)
				assert.LessOrEqual(t, lg.Width(out), size.Width)
				assert.LessOrEqual(t, lg.Height(out), size.Height)
			})
		}
	}
}

func TestView_AGinNamesTheDefendersDeadwoodWithoutLayoffs(t *testing.T) {
	t.Parallel()
	m := viewAt(160, 50)
	m.handPhase = logic.PhaseHandOver
	m.lastHandResult = ginResult()

	out := tuitest.StripANSI(m.View().Content)
	assert.Contains(t, out, "alice's melds")
	assert.NotContains(t, out, "alice's melds and deadwood", "gin leaves no deadwood to draw")
	assert.Contains(t, out, "bob's deadwood")
	assert.NotContains(t, out, "after layoffs", "nothing is laid off on a gin")
}

func TestRenderOutcome_NamesEveryOutcome(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		result *logic.HandResult
		want   string
	}{
		{name: "a knock", result: knockResult(), want: "KNOCK"},
		{name: "a gin", result: ginResult(), want: "GIN!"},
		{name: "an undercut", result: func() *logic.HandResult {
			r := knockResult()
			r.Outcome = logic.OutcomeUndercut
			return r
		}(), want: "UNDERCUT"},
		{name: "a wall", result: &logic.HandResult{Outcome: logic.OutcomeWall}, want: "WALL"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m := viewAt(120, 50)
			m.lastHandResult = tc.result
			assert.Contains(t, m.renderOutcome(), tc.want)
		})
	}

	t.Run("no result yet draws nothing", func(t *testing.T) {
		t.Parallel()
		m := viewAt(120, 50)
		assert.Empty(t, m.renderOutcome())
	})
}

func TestRenderMeldGroups_LabelsSetsAndRuns(t *testing.T) {
	t.Parallel()
	m := viewAt(120, 50)

	out := m.renderMeldGroups("alice's melds", knockResult().KnockerMelds, m.faceCards)
	assert.Contains(t, out, "SET")
	assert.Contains(t, out, "RUN")

	assert.Contains(t, m.renderMeldGroups("alice's melds", nil, m.faceCards), "alice's melds: -",
		"an empty group says so rather than leaving a gap")
}

func TestRenderCardRow_SaysWhenThereIsNothingToShow(t *testing.T) {
	t.Parallel()
	m := viewAt(120, 50)

	assert.Contains(t, m.renderCardRow("laid off", nil, true, m.faceCards), "laid off: -")
	assert.NotEmpty(t, m.renderCardRow("laid off", []deck.Card{{Rank: deck.Ace, Suit: deck.Spades}}, true, m.faceCards))
}

func TestKeyHints_FollowTheHandPhase(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name  string
		phase logic.Phase
		want  string
	}{
		{name: "awaiting a draw", phase: logic.PhaseAwaitingDraw, want: "draw stock"},
		{name: "awaiting a discard", phase: logic.PhaseAwaitingDiscard, want: "knock"},
		{name: "the hand is over", phase: logic.PhaseHandOver, want: "esc leave"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m := viewAt(100, 40)
			m.handPhase = tc.phase
			assert.Contains(t, ansi.Strip(m.Global.Palette().KeyBar(0, m.keyHints()...)), tc.want)
		})
	}
}

func TestView_OffTurnHintsOfferNoPlayKeys(t *testing.T) {
	t.Parallel()

	for _, phase := range []logic.Phase{logic.PhaseAwaitingDraw, logic.PhaseAwaitingDiscard} {
		m := viewAt(80, 40)
		m.handPhase = phase
		m.Base.MyTurn = false

		out := tuitest.StripANSI(m.View().Content)
		for _, key := range []string{"draw stock", "take discard", "enter discard", "knock"} {
			assert.NotContains(t, out, key, "phase %v", phase)
		}
		assert.Contains(t, out, "←/→ select", "phase %v: the cursor still moves", phase)
	}
}

func TestRenderScoreLine_NamesBothSeatsAndTheirTotals(t *testing.T) {
	t.Parallel()
	m := viewAt(100, 40)

	line := m.renderScoreLine()
	assert.Contains(t, line, "alice")
	assert.Contains(t, line, "40")
	assert.Contains(t, line, "bob")
	assert.Contains(t, line, "22")
	assert.Contains(t, line, "hand 3")
}

func TestView_ShowsTheLastRejectedActionAndStillFits(t *testing.T) {
	t.Parallel()

	m := viewAt(styles.MinWidth, styles.MinHeight)
	m.ActionErr = errors.New("you have to draw before you discard")

	out := m.View().Content
	assert.Contains(t, out, "draw before")
	assert.LessOrEqual(t, lg.Height(out), styles.MinHeight)
}

func TestView_WaitingScreen(t *testing.T) {
	t.Parallel()

	m := viewAt(80, 24)
	m.Base.Phase = game.Waiting
	assert.Contains(t, m.View().Content, "Waiting for the game to start")
}

func TestView_NextHandHintOnlyWhenOnTurn(t *testing.T) {
	t.Parallel()
	m := viewAt(80, 24)
	m.handPhase = logic.PhaseHandOver
	m.Base.MyTurn, m.Base.CurrentPlayerName = false, "bob"

	assert.NotContains(t, tuitest.StripANSI(m.View().Content), "enter deal hand 4")
	assert.Contains(t, tuitest.StripANSI(m.View().Content), "waiting for bob to deal hand 4")

	m.Base.MyTurn = true
	assert.Contains(t, tuitest.StripANSI(m.View().Content), "enter deal hand 4")
}

func TestView_ForfeitShowsTheScoreboard(t *testing.T) {
	t.Parallel()
	m := viewAt(80, 24)
	m.Base.Phase = game.Finished
	m.Base.WinnerName = "alice"
	m.handPhase = logic.PhaseAwaitingDiscard
	m.matchComplete = false

	out := tuitest.StripANSI(m.View().Content)
	assert.Contains(t, out, "MATCH COMPLETE - alice wins")
	assert.Contains(t, out, "40")
}

func TestView_ForfeitAfterAHandDropsTheHandsCards(t *testing.T) {
	t.Parallel()
	for _, size := range []struct{ w, h int }{{80, 24}, {80, 40}, {160, 50}} {
		t.Run(fmt.Sprintf("%dx%d", size.w, size.h), func(t *testing.T) {
			t.Parallel()
			m := viewAt(size.w, size.h)
			m.handPhase = logic.PhaseHandOver
			m.lastHandResult = knockResult()
			m.Base.Phase = game.Finished
			m.Base.EndReason = game.EndReasonForfeit
			m.Base.WinnerName = "alice"
			m.Base.Seats = m.Base.Seats[:1]
			m.Base.Leavers = []game.PlayerSnapshot{{ID: "2", Name: "bob"}}

			out := tuitest.StripANSI(m.View().Content)
			assert.Contains(t, out, "bob left the table")
			for _, label := range []string{"knocker melds", "opponent deadwood", "laid off"} {
				assert.NotContains(t, out, label)
			}
			assert.Contains(t, out, "alice")
			assert.Contains(t, out, "40")
		})
	}
}

func TestView_ARulesErrorSaysTheTableFailed(t *testing.T) {
	t.Parallel()
	m := viewAt(80, 24)
	m.Base.Phase = game.Finished
	m.Base.EndReason = game.EndReasonRulesError

	out := tuitest.StripANSI(m.View().Content)
	assert.Contains(t, out, "table error")
	assert.NotContains(t, out, "MATCH COMPLETE")
}

func TestView_HandOverKeepsTheHeadlineAtEverySize(t *testing.T) {
	t.Parallel()

	for _, size := range tuitest.FitSizes {
		t.Run(fmt.Sprintf("%dx%d", size.Width, size.Height), func(t *testing.T) {
			t.Parallel()
			m := viewAt(size.Width, size.Height)
			m.handPhase = logic.PhaseHandOver
			m.lastHandResult = knockResult()

			out := tuitest.StripANSI(m.View().Content)
			assert.Contains(t, out, "HAND 3 COMPLETE")
			assert.Contains(t, out, "KNOCK")
			assert.Contains(t, out, "alice +14")
			assert.Contains(t, out, "enter deal hand 4")
		})
	}
}

func TestView_HandOverKeepsTheCardsOnABiggerTerminal(t *testing.T) {
	t.Parallel()

	sevenDeadwood := knockResult()
	sevenDeadwood.DefenderDeadwood = handOf(7)
	results := map[string]*logic.HandResult{"a knock": knockResult(), "seven deadwood": sevenDeadwood}

	sizes := []struct{ w, h int }{{79, 39}, {100, 30}, {80, 40}, {100, 45}, {120, 40}, {160, 50}, {200, 60}}
	for _, size := range sizes {
		for name, result := range results {
			t.Run(fmt.Sprintf("%dx%d_%s", size.w, size.h, strings.ReplaceAll(name, " ", "_")), func(t *testing.T) {
				t.Parallel()
				m := viewAt(size.w, size.h)
				m.handPhase = logic.PhaseHandOver
				m.lastHandResult = result

				out := tuitest.StripANSI(m.View().Content)
				for _, label := range []string{"alice's melds and deadwood", "bob's deadwood after layoffs", "laid off by bob"} {
					assert.Contains(t, out, label)
				}
				assert.LessOrEqual(t, lg.Width(out), size.w)
				assert.LessOrEqual(t, lg.Height(out), size.h)
			})
		}
	}
}

func TestView_KeyHintsFitOneLineAtTheMinimumSize(t *testing.T) {
	t.Parallel()

	for _, phase := range []logic.Phase{logic.PhaseAwaitingDraw, logic.PhaseAwaitingDiscard} {
		m := viewAt(styles.MinWidth, styles.MinHeight)
		m.handPhase = phase

		hints := m.keyHints()
		assert.Equal(t, 1, styles.KeyBarRows(styles.MinWidth, hints...), "phase %v", phase)
		out := tuitest.StripANSI(m.View().Content)
		assert.Contains(t, out, ansi.Strip(m.Global.Palette().KeyBar(styles.MinWidth, hints...)),
			"phase %v: the key line is drawn whole on one row", phase)
	}
}

func TestRenderOutcome_SaysWhoKnockedAndWhatEachSeatWasLeftWith(t *testing.T) {
	t.Parallel()

	undercut := knockResult()
	undercut.Outcome = logic.OutcomeUndercut
	undercut.Knocker, undercut.Defender, undercut.Winner = "2", "1", "1"
	undercut.KnockerDeadwoodPoints, undercut.DefenderDeadwoodPoints = 9, 5

	for name, tc := range map[string]struct {
		result *logic.HandResult
		want   string
	}{
		"a knock":     {result: knockResult(), want: "alice knocked on 5 · bob held 19"},
		"an undercut": {result: undercut, want: "bob knocked on 9 · alice held 5"},
		"a gin":       {result: ginResult(), want: "alice went gin · bob held 19"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			m := viewAt(styles.MinWidth, styles.MinHeight)
			m.handPhase = logic.PhaseHandOver
			m.lastHandResult = tc.result

			assert.Contains(t, tuitest.StripANSI(m.View().Content), tc.want)
		})
	}

	t.Run("a wall has no knocker", func(t *testing.T) {
		t.Parallel()
		m := viewAt(styles.MinWidth, styles.MinHeight)
		m.lastHandResult = &logic.HandResult{Outcome: logic.OutcomeWall, WallCause: "turn limit"}

		assert.NotContains(t, tuitest.StripANSI(m.renderOutcome()), "knocked")
	})
}

func TestView_AMatchStoppedByTheHandLimitSaysSo(t *testing.T) {
	t.Parallel()
	m := viewAt(styles.MinWidth, styles.MinHeight)
	m.handPhase = logic.PhaseHandOver
	m.handNumber = 50
	m.matchComplete = true
	m.Base.Phase = game.Finished
	m.lastHandResult = &logic.HandResult{Outcome: logic.OutcomeWall, WallCause: "stock exhausted"}

	assert.NotContains(t, tuitest.StripANSI(m.View().Content), "hand limit")

	m.endedOnHandLimit = true
	assert.Contains(t, tuitest.StripANSI(m.View().Content), "hand limit reached after 50 hands")
}

func TestView_ShowsTheHerosDeadwood(t *testing.T) {
	t.Parallel()
	c := func(rank deck.Rank, suit deck.Suit) deck.Card { return deck.Card{Rank: rank, Suit: suit} }
	threeMeldsAndAFour := []deck.Card{
		c(deck.Ace, deck.Spades), c(deck.Two, deck.Spades), c(deck.Three, deck.Spades),
		c(deck.Seven, deck.Hearts), c(deck.Seven, deck.Diamonds), c(deck.Seven, deck.Clubs),
		c(deck.Jack, deck.Clubs), c(deck.Queen, deck.Clubs), c(deck.King, deck.Clubs),
		c(deck.Four, deck.Diamonds),
	}

	t.Run("holding ten cards", func(t *testing.T) {
		t.Parallel()
		m := viewAt(styles.MinWidth, styles.MinHeight)
		m.handPhase = logic.PhaseAwaitingDraw
		m.Base.Hand = threeMeldsAndAFour

		out := tuitest.StripANSI(m.View().Content)
		assert.Contains(t, out, "deadwood 4")
		assert.NotContains(t, out, "after this discard")
	})

	t.Run("choosing a discard counts the hand without the card under the cursor", func(t *testing.T) {
		t.Parallel()
		m := viewAt(styles.MinWidth, styles.MinHeight)
		m.handPhase = logic.PhaseAwaitingDiscard
		m.Base.Hand = append(slices.Clone(threeMeldsAndAFour), c(deck.Nine, deck.Hearts))

		m.Selected = len(m.Base.Hand) - 1
		assert.Contains(t, tuitest.StripANSI(m.View().Content), "deadwood 4 after this discard")

		m.Selected = len(m.Base.Hand) - 2
		assert.Contains(t, tuitest.StripANSI(m.View().Content), "deadwood 9 after this discard")
	})
}

func TestView_ShrinksThePilesBeforeTheHand(t *testing.T) {
	t.Parallel()

	m := viewAt(80, 24)
	out := tuitest.StripANSI(m.View().Content)
	assert.Contains(t, out, "[???] stock 20   [ 7♣]", "the piles give up their art first")
	assert.Contains(t, out, ">0<", "so all eleven cards fan")
	assert.LessOrEqual(t, lg.Height(out), 24)

	m = viewAt(styles.MinWidth, styles.MinHeight)
	out = tuitest.StripANSI(m.View().Content)
	assert.NotContains(t, out, "[???] stock", "eleven cards cannot fan in 62 columns, so shrinking the piles buys nothing")
}

func TestHandOver_KeepsTheLobbysFrameOnEveryDeal(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)
	discard := heroIn(tuitest.GalleryPlayers(1)[0].ID, logic.PhaseAwaitingDiscard)
	endings := map[string]galleryTable{
		"knock": {until: discard, hand: knockHand, keys: []string{"0", "k"}},
		"gin":   {until: discard, hand: ginHand, keys: []string{"0", "k"}},
		"wall":  {until: func(_ *game.State, e *logic.State) bool { return e.Phase == logic.PhaseHandOver }},
		"left":  {until: discard, after: opponentLeaves},
	}
	for _, size := range []tuitest.Size{{Width: 64, Height: 20}, {Width: 80, Height: 24}, {Width: 120, Height: 40}} {
		g := router.GlobalContext{Theme: theme, Width: size.Width, Height: size.Height}
		lobby := tuitest.OuterFrame(views.RenderCenteredLayout(g.Terminal, "title", "", "hints"))
		for ending, tb := range endings {
			for range dealsPerEnding {
				screen := tb.render(t, theme, size.Width, size.Height)
				require.Equal(t, lobby, tuitest.OuterFrame(screen), "%s at %dx%d:\n%s", ending, size.Width, size.Height, tuitest.StripANSI(screen))
			}
		}
	}
}

const dealsPerEnding = 15

func TestView_HandOverCutsANameOnlyWhereItHasNoRoom(t *testing.T) {
	t.Parallel()
	const alice, bob = "alice_sixteen_ch", "bob_sixteen_char"
	for _, size := range tuitest.FitSizes {
		for name, result := range map[string]*logic.HandResult{"knock": knockResult(), "gin": ginResult()} {
			m := viewAt(size.Width, size.Height)
			m.Base.Seats[0].Name, m.Base.Seats[1].Name = alice, bob
			m.handPhase, m.lastHandResult = logic.PhaseHandOver, result

			out := tuitest.StripANSI(m.View().Content)

			assert.LessOrEqual(t, lg.Width(out), size.Width)
			assert.LessOrEqual(t, lg.Height(out), size.Height)
			if size.Width < 80 {
				assert.Regexp(t, `alice_six\w*(\.\.\.)? .* bob_sixt\w*(\.\.\.)? held 19`, out)
				continue
			}
			assert.Contains(t, out, bob+" held 19", "%s %s", name, size.Name)
			assert.Contains(t, out, alice+"'s melds", "%s %s", name, size.Name)
			assert.NotContains(t, out, "...", "%s %s", name, size.Name)
		}
	}
}
