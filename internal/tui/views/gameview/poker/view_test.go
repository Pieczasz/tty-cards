package poker

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/game/gametest"
	logic "github.com/Pieczasz/tty-cards/internal/game/poker"
	"github.com/Pieczasz/tty-cards/internal/tui/components"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"
	"github.com/Pieczasz/tty-cards/internal/tui/views/gameview"

	lg "charm.land/lipgloss/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSeatZones_PlacesEveryOpponentExactlyOnce(t *testing.T) {
	t.Parallel()

	for total := 1; total <= 9; total++ {
		t.Run(fmt.Sprintf("seats=%d", total), func(t *testing.T) {
			t.Parallel()

			m := &model{seats: make([]seat, 0, total)}
			for i := range total {
				m.seats = append(m.seats, seat{PlayerID: fmt.Sprintf("p%d", i), IsHero: i == 0})
			}

			z := m.seatZones()
			placed := make([]seat, 0, total)
			placed = append(placed, z.Left...)
			placed = append(placed, z.Top...)
			placed = append(placed, z.Right...)

			wantOpponents := total - 1
			require.Len(t, placed, wantOpponents, "every opponent gets exactly one zone")

			seen := map[string]bool{}
			for _, s := range placed {
				assert.False(t, seen[s.PlayerID], "%s placed twice", s.PlayerID)
				seen[s.PlayerID] = true
				assert.False(t, s.IsHero, "the hero is never an opponent")
			}
		})
	}
}

func TestSeatZones_WithoutAHeroPlacesEverybody(t *testing.T) {
	t.Parallel()

	m := &model{seats: []seat{{PlayerID: "a"}, {PlayerID: "b"}, {PlayerID: "c"}}}
	z := m.seatZones()

	placed := slices.Concat(z.Left, z.Top, z.Right)
	assert.ElementsMatch(t, m.seats, placed)
}

func TestRenderMiniCard_PrintsTheRankOnTheCard(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)

	tests := []struct {
		rank deck.Rank
		want string
	}{
		{deck.Ace, "A"},
		{deck.Two, "2"},
		{deck.Three, "3"},
		{deck.Four, "4"},
		{deck.Five, "5"},
		{deck.Six, "6"},
		{deck.Seven, "7"},
		{deck.Eight, "8"},
		{deck.Nine, "9"},
		{deck.Ten, "10"},
		{deck.Jack, "J"},
		{deck.Queen, "Q"},
		{deck.King, "K"},
	}

	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			t.Parallel()
			got := tuitest.StripANSI(components.RenderMiniCard(theme, deck.Card{Rank: tt.rank, Suit: deck.Hearts}))
			assert.Equal(t, fmt.Sprintf("[%2s♥]", tt.want), got)
		})
	}
}

func TestRenderMiniCard_IsAFixedWidth(t *testing.T) {
	t.Parallel()
	theme := styles.NewTheme(true)

	want := lg.Width(tuitest.StripANSI(components.RenderMiniCard(theme, deck.Card{Rank: deck.Ace, Suit: deck.Spades})))
	for _, rank := range []deck.Rank{deck.Ten, deck.King, deck.Two} {
		got := lg.Width(tuitest.StripANSI(components.RenderMiniCard(theme, deck.Card{Rank: rank, Suit: deck.Spades})))
		assert.Equal(t, want, got, "rank %d changes the card width", rank)
	}
}

func TestRenderSeatCards_ShowsNoBacksForASeatWithNoCards(t *testing.T) {
	t.Parallel()

	m := &model{Global: router.GlobalContext{Theme: styles.NewTheme(true)}}
	busted := seat{Name: "broke", HandSize: 0}

	for _, compact := range []bool{false, true} {
		t.Run(fmt.Sprintf("compact=%v", compact), func(t *testing.T) {
			t.Parallel()
			assert.Empty(t, tuitest.StripANSI(m.renderSeatCards(busted, compact)))
		})
	}

	dealt := seat{Name: "live", HandSize: 2}
	assert.NotEmpty(t, tuitest.StripANSI(m.renderSeatCards(dealt, true)),
		"a seat holding cards still shows them face down")
}

func TestBoardAndHolePlaceholdersMatchCardFootprint(t *testing.T) {
	t.Parallel()
	th := styles.NewTheme(true)
	card := components.RenderCard(th, deck.Card{Rank: deck.Ace, Suit: deck.Spades})
	empty := components.EmptyCardSlot(th)
	back := components.FaceDownCard(th)

	assert.Equal(t, lg.Width(card), lg.Width(empty), "board placeholder width")
	assert.Equal(t, lg.Height(card), lg.Height(empty), "board placeholder height")
	assert.Equal(t, lg.Width(card), lg.Width(back), "hole back width")
	assert.Equal(t, lg.Height(card), lg.Height(back), "hole back height")
}

func TestSeatZones_EmptyTable(t *testing.T) {
	t.Parallel()

	z := (&model{}).seatZones()
	assert.Empty(t, z.Left)
	assert.Empty(t, z.Top)
	assert.Empty(t, z.Right)
}

func tableOf(width, height, n int) *model {
	seats := make([]seat, 0, n)
	for i := range n {
		s := seat{
			PlayerID: fmt.Sprintf("p%d", i),
			Name:     fmt.Sprintf("player_%d", i),
			Chips:    uint(500 - 40*i),
			Bet:      uint(25 * i),
			IsHero:   i == 0,
			IsDealer: i == 0,
			IsSB:     i == 1%n,
			IsBB:     i == 2%n,
			IsTurn:   i == 0,
			HandSize: 2,
		}
		if s.IsHero {
			s.Hole = []deck.Card{{Rank: deck.Ace, Suit: deck.Spades}, {Rank: deck.King, Suit: deck.Hearts}}
		}
		seats = append(seats, s)
	}
	m := &model{
		seats: seats,
		board: []deck.Card{
			{Rank: deck.Two, Suit: deck.Clubs},
			{Rank: deck.Seven, Suit: deck.Diamonds},
			{Rank: deck.Ten, Suit: deck.Spades},
			{Rank: deck.Jack, Suit: deck.Hearts},
			{Rank: deck.Queen, Suit: deck.Clubs},
		},
		pot: 480, pots: []uint{300, 180}, street: "RIVER",
		currentBet: 50, toCall: 50,
		raiseMin: 100, raiseMax: 500, raiseOK: true, allInOK: true,
		handNumber: 3, handsTotal: 10, handWinners: []string{"player_1"},
	}
	m.Global = router.GlobalContext{Theme: styles.NewTheme(true), Width: width, Height: height}
	m.Base = gameview.BaseState{
		Phase: game.Playing, MyTurn: true,
		CurrentPlayerName: "player_0", CurrentPlayerID: "p0",
		TurnRemaining: 14 * time.Second,
	}
	return m
}

func TestView_FitsTheTerminal(t *testing.T) {
	t.Parallel()

	screens := map[string]func(*model){
		"mid hand":       func(*model) {},
		"an empty board": func(m *model) { m.board = nil },
		"the raise prompt": func(m *model) {
			m.raising = true
			m.raiseAmount = 200
		},
		"the hand over":  func(m *model) { m.handComplete = true },
		"the match over": func(m *model) { finishMatch(t, m) },
		"the busiest hand over": func(m *model) {
			m.handComplete = true
			crowdTheResult(m)
		},
		"the busiest match over": func(m *model) {
			crowdTheResult(m)
			finishMatch(t, m, "p1")
		},
	}

	for _, size := range tuitest.FitSizes {
		for _, n := range []int{2, 6, 9} {
			for name, setup := range screens {
				sub := fmt.Sprintf("%dx%d_%dseats_%s", size.Width, size.Height, n, strings.ReplaceAll(name, " ", "_"))
				t.Run(sub, func(t *testing.T) {
					t.Parallel()
					m := tableOf(size.Width, size.Height, n)
					setup(m)

					out := m.View().Content
					assert.LessOrEqual(t, lg.Width(out), size.Width)
					assert.LessOrEqual(t, lg.Height(out), size.Height)
				})
			}
		}
	}
}

func finishMatch(t *testing.T, m *model, leavers ...string) {
	t.Helper()
	heroID := m.heroSeat().PlayerID
	players := make([]*game.Player, len(m.seats))
	for i, s := range m.seats {
		players[i] = &game.Player{ID: s.PlayerID, Name: s.Name}
	}
	engine := gametest.StartTable(t, &logic.Rules{}, players)
	for _, id := range leavers {
		engine.RemovePlayer(id)
	}
	engine.WithState(func(state *game.State) {
		for _, s := range m.seats {
			extra(t, state).Seats[s.PlayerID].Chips = s.Chips
		}
		state.Phase = game.Finished
	})

	m.handComplete, m.matchComplete = true, true
	m.Session = gameview.NewSession(m.Global, game.Bind(engine, heroID), "poker", flavour)
	t.Cleanup(m.Close)
	m.Sync(func(state *game.State) { m.standings = logic.MatchStandings(state, heroID) })
	m.Base.EndReason, m.Base.WinnerName = game.EndReasonWin, m.seats[0].Name
}

func crowdTheResult(m *model) {
	long := "sixteen_chars_aa"
	m.leftThisHand = []string{long}
	m.potResults = []logic.PotResult{
		{Amount: 1600, Winners: []string{long}, Hand: "three of a kind"},
		{Amount: 900, Winners: []string{"sixteen_chars_bb", "sixteen_chars_cc"}, Hand: "two pair"},
		{Amount: 300, Winners: []string{"sixteen_chars_dd"}},
	}
	for i := range m.seats {
		m.seats[i].Name = long
		m.seats[i].Chips = 8650
		m.seats[i].Hole = []deck.Card{{Rank: deck.Ten, Suit: deck.Spades}, {Rank: deck.Ten, Suit: deck.Hearts}}
	}
}

func TestRenderHandOver_TheMatchOverRanksTheTableAndKeepsTheDecidingHand(t *testing.T) {
	t.Parallel()

	for _, size := range tuitest.FitSizes {
		t.Run(size.Name, func(t *testing.T) {
			t.Parallel()
			m := tableOf(size.Width, size.Height, 9)
			m.seats[2].Chips = m.seats[1].Chips
			m.seats[7].Chips = 0
			finishMatch(t, m, "p8")

			out := tuitest.StripANSI(m.View().Content)

			assert.Contains(t, out, "MATCH COMPLETE - player_0 wins")
			assert.Contains(t, out, "player_1 wins the hand", "the deciding hand stays on the screen")
			assert.Regexp(t, `player +cards +match +chips`, out)
			assert.Regexp(t, `1\. player_0 .* -500 +500`, out)
			assert.Regexp(t, `2\. player_1 +-540 +460`, out)
			assert.Regexp(t, `2\. player_2 +-540 +460`, out, "a shared place is shown as shared")
			assert.Regexp(t, `8\. player_7 +out -1000 +0`, out)
			assert.Regexp(t, `9\. player_8 +left -820 +180`, out)
			assert.NotContains(t, out, "folded")
			assert.LessOrEqual(t, lg.Width(out), size.Width)
			assert.LessOrEqual(t, lg.Height(out), size.Height)
		})
	}
}

func TestRenderHandOver_ABustedSeatIsOutNotFolded(t *testing.T) {
	t.Parallel()

	m := tableOf(120, 50, 3)
	m.seats[2].Chips, m.seats[2].Folded = 0, true
	assert.Contains(t, tuitest.StripANSI(m.renderSeatStack(m.seats[2], m.Global.Width)), "out")

	m.handComplete = true
	out := tuitest.StripANSI(m.View().Content)
	assert.Regexp(t, `player_2 +out +0`, out)
	assert.NotContains(t, out, "folded")
}

func TestRenderHandOver_SaysWhoLeftTheTable(t *testing.T) {
	t.Parallel()

	for _, size := range tuitest.FitSizes {
		t.Run(size.Name, func(t *testing.T) {
			t.Parallel()
			m := tableOf(size.Width, size.Height, 8)
			m.handComplete = true
			m.leftThisHand = []string{"player_8"}

			out := tuitest.StripANSI(m.View().Content)

			assert.Contains(t, out, "player_1 wins the hand")
			assert.Contains(t, out, "player_8 left the table")
			assert.LessOrEqual(t, lg.Height(out), size.Height)
		})
	}
}

func TestRenderCenter_ShowsThePotsOnceThereIsASidePot(t *testing.T) {
	t.Parallel()

	m := tableOf(120, 50, 4)
	m.pots = nil
	assert.NotContains(t, tuitest.StripANSI(m.renderCenter(true)), "main")

	m.pots = []uint{1200, 900}
	assert.Contains(t, tuitest.StripANSI(m.renderCenter(true)), "main 1200 · side 900")

	m.pots = []uint{1200, 900, 600, 300}
	center := tuitest.StripANSI(m.renderCenter(true))
	assert.Contains(t, center, "main 1200 + 3 side")
	assert.Equal(t, lg.Width(tuitest.StripANSI(m.renderBoard(true))), lg.Width(center), "the line stays within the board")
}

func TestView_KeepsThePipeForTableColumns(t *testing.T) {
	t.Parallel()

	for _, size := range tuitest.FitSizes {
		m := tableOf(size.Width, size.Height, 9)
		m.pots = []uint{1200, 900}
		out := tuitest.StripANSI(m.renderTable())
		assert.NotContains(t, out, "|", size.Name)
		assert.Contains(t, out, " · hand ", size.Name)
	}
}

func TestView_DrawsTheArtTableOnAStockLargeTerminal(t *testing.T) {
	t.Parallel()

	for _, height := range []int{40, 50} {
		for _, n := range []int{2, 6, 9} {
			t.Run(fmt.Sprintf("120x%d %d seats", height, n), func(t *testing.T) {
				t.Parallel()
				m := tableOf(120, height, n)

				out := tuitest.StripANSI(m.View().Content)

				assert.Contains(t, out, "╭─────────╮╭─────────╮╭─────────╮", "the board is drawn as cards")
				for i := range n {
					assert.Contains(t, out, fmt.Sprintf("player_%d", i), "every seat is still on the screen")
				}
				assert.LessOrEqual(t, lg.Width(out), 120)
				assert.LessOrEqual(t, lg.Height(out), height)
			})
		}
	}
}

func TestRenderHandOver_ShowsTheSettlement(t *testing.T) {
	t.Parallel()

	m := tableOf(120, 50, 4)
	m.handComplete = true
	out := m.View().Content
	assert.Contains(t, out, "HAND 3/10 COMPLETE")
	assert.Contains(t, out, "player_1 wins the hand")
	assert.Contains(t, out, "player_3")

	m.matchComplete = true
	assert.Contains(t, m.View().Content, "MATCH COMPLETE")
}

func TestRenderHandOver_MarksFoldedSeatsAndShowsRevealedHands(t *testing.T) {
	t.Parallel()

	m := tableOf(120, 50, 3)
	m.handComplete = true
	m.seats[1].Folded = true
	m.seats[2].Hole = []deck.Card{{Rank: deck.Nine, Suit: deck.Clubs}, {Rank: deck.Nine, Suit: deck.Spades}}

	out := m.View().Content
	assert.Contains(t, out, "folded")
	assert.LessOrEqual(t, lg.Width(out), 120)
}

func TestRenderActionBar_OffersOnlyTheLegalMoves(t *testing.T) {
	t.Parallel()

	t.Run("facing a bet", func(t *testing.T) {
		t.Parallel()
		m := tableOf(120, 50, 3)
		bar := tuitest.StripANSI(m.renderActionBar())
		assert.Contains(t, bar, "f fold")
		assert.Contains(t, bar, "c call 50")
		assert.Contains(t, bar, "r raise")
		assert.NotContains(t, bar, "c check")
	})

	t.Run("checked to with nothing bet", func(t *testing.T) {
		t.Parallel()
		m := tableOf(120, 50, 3)
		m.toCall, m.currentBet = 0, 0
		bar := tuitest.StripANSI(m.renderActionBar())
		assert.Contains(t, bar, "c check")
		assert.Contains(t, bar, "r bet")
		assert.NotContains(t, bar, "raise")
		assert.Contains(t, bar, "a all-in")

		m.raising, m.raiseAmount = true, 100
		assert.Contains(t, tuitest.StripANSI(m.renderActionBar()), "BET 100")
	})

	t.Run("checked to as the big blind", func(t *testing.T) {
		t.Parallel()
		m := tableOf(120, 50, 3)
		m.toCall = 0
		assert.Contains(t, tuitest.StripANSI(m.renderActionBar()), "r raise")
	})

	t.Run("off turn", func(t *testing.T) {
		t.Parallel()
		m := tableOf(120, 50, 3)
		m.Base.MyTurn = false
		assert.Contains(t, m.renderActionBar(), "waiting")
	})

	t.Run("busted", func(t *testing.T) {
		t.Parallel()
		m := tableOf(120, 50, 3)
		m.seats[0].Chips, m.seats[0].Bet = 0, 0
		m.raiseOK, m.allInOK = false, false
		bar := tuitest.StripANSI(m.renderActionBar())
		assert.NotContains(t, bar, "r raise")
		assert.NotContains(t, bar, "a all-in")
	})
}

func TestRenderRaisePrompt_ShowsTheAmountItsBoundsAndTheRack(t *testing.T) {
	t.Parallel()

	m := tableOf(120, 50, 3)
	m.raising = true
	m.raiseAmount = 250

	out := tuitest.StripANSI(m.renderActionBar())
	assert.Contains(t, out, "RAISE TO 250")
	assert.Contains(t, out, "min 100")
	assert.Contains(t, out, "enter confirm")
	assert.Contains(t, out, "1 ●100 · 2 ◆50 · 3 ▲25 · 4 ■10", "the rack doubles as the legend for the seat stacks")
}

func TestRaisePrompt_OpensAndCancelsWithoutSubmitting(t *testing.T) {
	t.Parallel()

	m := tableOf(120, 50, 3)
	_, _ = m.Update(tuitest.Key("r"))
	require.True(t, m.raising)
	assert.Equal(t, m.raiseMin, m.raiseAmount, "the prompt opens on a legal amount")

	_, cmd := m.Update(tuitest.Key("esc"))
	assert.Nil(t, cmd, "esc cancels the prompt rather than leaving the table")
	assert.False(t, m.raising)
}

func TestBeginRaise_IsANoOpWhenARaiseIsIllegal(t *testing.T) {
	t.Parallel()

	m := tableOf(120, 50, 3)
	m.seats[0].Chips = 0
	m.raiseOK = false

	_, _ = m.Update(tuitest.Key("r"))
	assert.False(t, m.raising)
}

func TestHandleKey_DispatchesEveryAdvertisedAction(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		key    string
		toCall uint
	}{
		{name: "fold", key: "f", toCall: 50},
		{name: "call", key: "c", toCall: 50},
		{name: "check", key: "c"},
		{name: "all in", key: "a", toCall: 50},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m := tableOf(120, 50, 3)
			m.toCall = tc.toCall
			m.Base.MyTurn = false

			_, _ = m.Update(tuitest.Key(tc.key))
			require.NoError(t, m.ActionErr, "off turn the key never reaches the engine")

			m.Base.MyTurn = true
			_, cmd := m.Update(tuitest.Key(tc.key))
			assert.Nil(t, cmd, "an action key never navigates away on its own")
		})
	}
}

func TestHandleKey_RaiseNudgesAreInertUntilThePromptIsOpen(t *testing.T) {
	t.Parallel()

	for _, key := range []string{"[", "]", "h", "l", "left", "right", "1", "4"} {
		t.Run(key, func(t *testing.T) {
			t.Parallel()
			m := tableOf(120, 50, 3)

			_, _ = m.Update(tuitest.Key(key))
			assert.Zero(t, m.raiseAmount, "nothing is staged while the prompt is shut")
			assert.False(t, m.raising)
		})
	}

	for _, keys := range []struct{ less, more string }{{"left", "right"}, {"[", "]"}, {"h", "l"}} {
		t.Run("with the prompt open "+keys.more+" raises and "+keys.less+" lowers the amount", func(t *testing.T) {
			t.Parallel()
			m := tableOf(120, 50, 3)
			_, _ = m.Update(tuitest.Key("r"))
			opened := m.raiseAmount
			assert.Contains(t, tuitest.StripANSI(m.View().Content), "←/→ adjust")

			_, _ = m.Update(tuitest.Key(keys.more))
			assert.Greater(t, m.raiseAmount, opened)

			_, _ = m.Update(tuitest.Key(keys.less))
			assert.Equal(t, opened, m.raiseAmount)

			_, _ = m.Update(tuitest.Key("1"))
			assert.Greater(t, m.raiseAmount, opened)
		})
	}
}

func TestConfirm_LeavesOnlyAFinishedMatch(t *testing.T) {
	t.Parallel()

	m := tableOf(120, 50, 3)
	m.handComplete = true
	_, cmd := m.Update(tuitest.Key("enter"))
	assert.Nil(t, cmd, "between hands enter deals rather than leaving")

	m.matchComplete = true
	_, cmd = m.Update(tuitest.Key("enter"))
	assert.Nil(t, cmd, "enter forfeits nothing while the table is still playing")

	m.Base.Phase = game.Finished
	_, cmd = m.Update(tuitest.Key("enter"))
	assert.NotNil(t, cmd, "once the match is over enter is the way out")
}

func TestHandleEscape_AsksThenLeavesTheTableWhenNoPromptIsOpen(t *testing.T) {
	t.Parallel()

	m := tableOf(120, 50, 3)
	_, cmd := m.Update(tuitest.Key("esc"))
	require.Nil(t, cmd, "esc asks before forfeiting")
	assert.Contains(t, m.View().Content, "Leave and forfeit this game?",
		"the question has to be on screen, or the next key forfeits blind")
	_, cmd = m.Update(tuitest.Key("y"))
	assert.NotNil(t, cmd)
}

func TestHandleKey_AnUnboundKeyChangesNothing(t *testing.T) {
	t.Parallel()

	m := tableOf(120, 50, 3)
	before := *m
	_, cmd := m.Update(tuitest.Key("z"))
	assert.Nil(t, cmd)
	assert.Equal(t, before.raiseAmount, m.raiseAmount)
	assert.Equal(t, before.raising, m.raising)
}

func TestHandOverHint_SaysNothingIsLeftForABustedHero(t *testing.T) {
	t.Parallel()

	m := tableOf(120, 50, 3)
	m.handComplete = true
	m.seats[0].Chips = 0
	assert.Contains(t, hintText(m.handOverHints()), "out of chips")

	m.Base.CurrentPlayerName = ""
	m.seats[0].Chips = 100
	m.Base.MyTurn = false
	assert.Contains(t, hintText(m.handOverHints()), "waiting for the next hand")
}

func TestRenderHandOver_ARulesErrorNamesNoWinner(t *testing.T) {
	t.Parallel()

	m := tableOf(80, 24, 3)
	finishMatch(t, m)
	m.Base.EndReason = game.EndReasonRulesError

	out := tuitest.StripANSI(m.View().Content)
	assert.Contains(t, out, "table error")
	assert.NotContains(t, out, "wins")
	assert.NotContains(t, out, "MATCH COMPLETE")
	assert.Contains(t, out, "player_2")
	assert.NotContains(t, out, ". player_", "a match without a result ranks nobody")
}

func TestRenderHandOver_FitsNineSeatsAtTheMinimum(t *testing.T) {
	t.Parallel()

	m := tableOf(styles.MinWidth, styles.MinHeight, 9)
	m.handComplete = true

	out := tuitest.StripANSI(m.View().Content)
	assert.Contains(t, out, "HAND 3/10 COMPLETE")
	assert.Contains(t, out, "esc forfeit chips and leave")
}

func TestRenderHandOver_NamesASharedFirstPlace(t *testing.T) {
	t.Parallel()

	m := tableOf(styles.MinWidth, styles.MinHeight, 4)
	m.seats[0].Name, m.seats[1].Name = "sixteen_chars_aa", "sixteen_chars_bb"
	m.seats[1].Chips = m.seats[0].Chips
	finishMatch(t, m)

	out := tuitest.StripANSI(m.View().Content)
	assert.Contains(t, out, "MATCH COMPLETE - tie for first")
	assert.Contains(t, out, "player_1 wins the hand", "the deciding hand stays on the screen")
	assert.LessOrEqual(t, lg.Width(out), styles.MinWidth)
	assert.LessOrEqual(t, lg.Height(out), styles.MinHeight)
}

func TestChipChange_IsSignedAgainstTheStackAtTheDeal(t *testing.T) {
	t.Parallel()

	assert.Equal(t, "+150", chipChange(seat{ChipsAtDeal: 1000, Chips: 1150}))
	assert.Equal(t, "-50", chipChange(seat{ChipsAtDeal: 1000, Chips: 950}))
	assert.Equal(t, "0", chipChange(seat{ChipsAtDeal: 1000, Chips: 1000}))
}

func hintText(hints []styles.Hint) string {
	return ansi.Strip(styles.NewTheme(true).KeyBar(0, hints...))
}

func TestHasRowsForArtSeats_NeverRulesOutATableThatFits(t *testing.T) {
	t.Parallel()
	for seats := 2; seats <= 9; seats++ {
		for _, width := range []int{80, 120, 160, 220} {
			for height := 40; height <= 90; height++ {
				m := tableOf(width, height, seats)
				zones, boardAndHero := m.seatZones(), m.renderBoardAndHero(allArt)
				if m.fits(m.withOpponents(boardAndHero, zones, allArt)) {
					assert.True(t, m.hasRowsForArtSeats(zones, boardAndHero), "%d seats at %dx%d", seats, width, height)
				}
			}
		}
	}
}

func TestRenderTable_NoCardIsCutOffBetweenTheSideSeats(t *testing.T) {
	t.Parallel()
	for seats := 2; seats <= 9; seats++ {
		for width := styles.MinWidth; width <= 220; width += 4 {
			for _, height := range []int{styles.MinHeight, 40, 70} {
				m := tableOf(width, height, seats)
				out := m.View().Content
				assert.Equal(t, -1, tuitest.ClippedBoxRow(out), "%d seats at %dx%d:\n%s",
					seats, width, height, tuitest.StripANSI(out))
			}
		}
	}
}

func TestRenderSeat_ACompactSeatStaysInsideTheWidthItIsGiven(t *testing.T) {
	t.Parallel()
	m := tableOf(styles.MinWidth, styles.MinHeight, 4)
	narrowestSide := gameview.SideRoom(styles.MinWidth, styles.Width(m.renderBoard(true)))

	for name, s := range map[string]seat{
		"on turn": {Name: "sixteen_chars_aa", Chips: 4000, Bet: 5000, IsTurn: true, IsSB: true, HandSize: 2},
		"all in":  {Name: "sixteen_chars_aa", Bet: 9000, AllIn: true, IsDealer: true, IsBB: true, HandSize: 2},
	} {
		for _, side := range []gameview.Orientation{gameview.OrientationLeft, gameview.OrientationRight} {
			for width := narrowestSide; width <= 40; width++ {
				out := tuitest.StripANSI(m.renderSeat(s, seatLook{compact: true, width: width}, side))

				assert.LessOrEqual(t, styles.Width(out), width, "%s:\n%s", name, out)
				assert.Contains(t, out, "sixt")
				assert.Contains(t, out, strconv.FormatUint(uint64(s.Bet), 10))
				assert.Equal(t, s.AllIn, strings.Contains(out, "ALL-IN"))
				assert.Equal(t, s.IsTurn, strings.Contains(out, "0:15"), "the clock is lost:\n%s", out)
			}
		}
	}
}

func TestRenderSeatName_HasTheColorTheOtherGamesUse(t *testing.T) {
	t.Parallel()
	m := tableOf(120, 40, 2)
	theme := m.Global.Palette()

	assert.Equal(t, theme.SectionHeading.Render("bob"), m.renderSeatName(seat{Name: "bob"}, 20))
	assert.Equal(t, theme.TurnName.Render("bob"), m.renderSeatName(seat{Name: "bob", IsTurn: true}, 20))
}
