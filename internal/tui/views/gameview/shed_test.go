package gameview

import (
	"errors"
	"strconv"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/game/crazyeight"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"

	tea "charm.land/bubbletea/v2"
	lg "charm.land/lipgloss/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func shedTableAt(width, height int) *ShedTable {
	hand := []deck.Card{
		{Rank: deck.Two, Suit: deck.Spades}, {Rank: deck.Three, Suit: deck.Hearts},
		{Rank: deck.Four, Suit: deck.Clubs}, {Rank: deck.Five, Suit: deck.Diamonds},
	}
	return &ShedTable{
		Global: router.GlobalContext{Theme: styles.NewTheme(true), Width: width, Height: height},
		Base:   BaseState{Phase: game.Playing, MyTurn: true, Hand: hand},
		Picker: ChoicePicker{Title: "Pick:", Choices: []Choice{
			{Label: "Spades", Suit: deck.Spades}, {Label: "Hearts", Suit: deck.Hearts},
			{Label: "Diamonds", Suit: deck.Diamonds}, {Label: "Clubs", Suit: deck.Clubs},
		}},
	}
}

func noPiles() string { return "" }

func TestShedTable_ThePickerKeepsTheCardBeingPlayedMarked(t *testing.T) {
	t.Parallel()

	tbl := shedTableAt(120, 50)
	tbl.Selected = 3
	tbl.Picker.Open = true
	picking := tbl.renderShedHero()

	tbl.Picker.Open = false
	assert.Equal(t, tbl.renderShedHero(), picking, "the fan still picks out the card the suit is chosen for")

	for _, size := range []tuitest.Size{{Width: 64, Height: 20}, {Width: 80, Height: 24}} {
		tbl := shedTableAt(size.Width, size.Height)
		tbl.Selected = 3
		tbl.Picker.Open = true
		hero := tuitest.StripANSI(tbl.renderShedHero())
		assert.Contains(t, hero, ">5♦", "%dx%d: the strip marks the card under the picker", size.Width, size.Height)
	}
}

func TestShedTable_HandleIgnoresWhatIsNotAKey(t *testing.T) {
	t.Parallel()

	tbl := shedTableAt(80, 40)
	synced := false
	cmd := tbl.Handle(struct{}{}, func() { synced = true }, ShedMoves{})

	assert.Nil(t, cmd)
	assert.False(t, synced)
	assert.NoError(t, tbl.ActionErr)
}

func TestChoicePicker_LookupNamesOnlyItsOwnChoices(t *testing.T) {
	t.Parallel()

	p := shedTableAt(80, 40).Picker
	c, ok := p.Lookup(deck.Spades)
	assert.True(t, ok)
	assert.Equal(t, "Spades", c.Label)

	_, ok = p.Lookup(deck.NoSuit)
	assert.False(t, ok, "an unset suit names nothing")
}

type playedMove struct {
	card   deck.Card
	choice deck.Suit
}

func recordingMoves(played *[]playedMove) ShedMoves {
	return ShedMoves{
		Wild: func(c deck.Card) bool { return c.Rank == deck.Five },
		Play: func(c deck.Card, choice deck.Suit) game.Action {
			*played = append(*played, playedMove{c, choice})
			return nil
		},
	}
}

func pressKeys(tbl *ShedTable, moves ShedMoves, keys ...string) {
	for _, k := range keys {
		_ = tbl.Handle(tuitest.Key(k), func() {}, moves)
	}
}

func TestShedTable_EnterPlaysTheCardUnderTheCursor(t *testing.T) {
	t.Parallel()

	t.Run("an ordinary card goes straight to the pile", func(t *testing.T) {
		t.Parallel()
		tbl := shedTableAt(80, 40)
		var played []playedMove
		pressKeys(tbl, recordingMoves(&played), "l", "enter")

		assert.Equal(t, []playedMove{{tbl.Base.Hand[1], deck.NoSuit}}, played)
		assert.False(t, tbl.Picker.Open)
	})

	t.Run("a wild asks first, and the picker steers while it is open", func(t *testing.T) {
		t.Parallel()
		tbl := shedTableAt(80, 40)
		var played []playedMove
		moves := recordingMoves(&played)

		pressKeys(tbl, moves, "3", "enter")
		require.True(t, tbl.Picker.Open, "the wild opens the picker instead of playing")
		require.Empty(t, played)

		pressKeys(tbl, moves, "l", "j", "0", "enter")
		assert.Equal(t, 3, tbl.Selected, "the hand cursor is frozen behind the picker")
		assert.Equal(t, []playedMove{{tbl.Base.Hand[3], deck.Clubs}}, played)
		assert.False(t, tbl.Picker.Open)
	})

	t.Run("off turn nothing is played", func(t *testing.T) {
		t.Parallel()
		tbl := shedTableAt(80, 40)
		tbl.Base.MyTurn = false
		var played []playedMove
		pressKeys(tbl, recordingMoves(&played), "enter")

		assert.Empty(t, played)
	})
}

func TestShedTable_DrawOnlyOnYourTurnAndNotBehindThePicker(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name       string
		myTurn     bool
		picking    bool
		wantSubmit bool
	}{
		{name: "on turn", myTurn: true, wantSubmit: true},
		{name: "off turn", myTurn: false},
		{name: "with the picker open", myTurn: true, picking: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tbl := shedTableAt(80, 40)
			tbl.Base.MyTurn, tbl.Picker.Open = tc.myTurn, tc.picking
			pressKeys(tbl, ShedMoves{}, "d")

			assert.Equal(t, tc.wantSubmit, tbl.ActionErr != nil)
		})
	}
}

func TestShedTable_EscClosesThePickerBeforeItMeansLeaving(t *testing.T) {
	t.Parallel()
	tbl := shedTableAt(80, 40)
	tbl.Picker.Show()

	pressKeys(tbl, ShedMoves{}, "esc")
	assert.False(t, tbl.Picker.Open)
	_, confirming := tbl.LeaveConfirmScreen()
	assert.False(t, confirming, "the first esc only closes the picker")

	pressKeys(tbl, ShedMoves{}, "esc")
	_, confirming = tbl.LeaveConfirmScreen()
	assert.True(t, confirming, "the second asks before forfeiting")
}

func TestShedTable_SyncClosesThePickerOffTurn(t *testing.T) {
	t.Parallel()
	tbl := shedTableAt(80, 40)
	tbl.Picker.Show()

	tbl.Sync(nil)
	assert.False(t, tbl.Picker.Open)
}

func TestShedTable_SyncKeepsThePickerOnTurn(t *testing.T) {
	t.Parallel()
	engine, session := startedSession(t)
	if onTurn := engine.CurrentPlayerID(); onTurn != session.HeroID() {
		require.NoError(t, engine.SubmitAction(onTurn, crazyeight.ActionDrawCard{}))
	}
	tbl := ShedTable{Session: session}
	tbl.Picker.Show()

	tbl.Sync(nil)
	require.True(t, tbl.Base.MyTurn)
	assert.True(t, tbl.Picker.Open, "a refresh mid-turn must not close the picker")
}

func TestShedTable_RenderTableShowsThePickerInPlaceOfThePile(t *testing.T) {
	t.Parallel()
	tbl := shedTableAt(100, 40)

	drawn := 0
	thePile := func() string { drawn++; return "THE PILE" }

	assert.Contains(t, tbl.RenderTable(thePile).Content, "THE PILE")
	require.Equal(t, 1, drawn)

	tbl.Picker.Show()
	assert.Contains(t, tbl.RenderTable(thePile).Content, "Pick:")

	tbl.Base.Phase = game.Finished
	assert.Contains(t, tbl.RenderTable(thePile).Content, "MATCH COMPLETE")

	tbl.Base.Phase = game.Waiting
	assert.Contains(t, tbl.RenderTable(thePile).Content, "Waiting for the game to start")
	assert.Equal(t, 1, drawn, "piles nobody sees were drawn")
}

func TestShedTable_ShowsTheLastRejectedActionAndStillFits(t *testing.T) {
	t.Parallel()
	tbl := shedTableAt(styles.MinWidth, styles.MinHeight)
	tbl.ActionErr = errors.New("that card does not match the suit")

	out := tbl.RenderTable(noPiles).Content
	assert.Contains(t, out, "does not match")
	assert.LessOrEqual(t, lg.Height(out), styles.MinHeight)
}

func TestShedTable_OffTurnHintsOfferNoPlayKeys(t *testing.T) {
	t.Parallel()
	tbl := shedTableAt(120, 50)

	assert.Contains(t, tuitest.StripANSI(tbl.RenderTable(noPiles).Content), "d draw")

	tbl.Base.MyTurn = false
	out := tuitest.StripANSI(tbl.RenderTable(noPiles).Content)
	assert.Contains(t, out, "←/→ select · 0-9 jump · esc leave")
	assert.NotContains(t, out, "d draw")
	assert.NotContains(t, out, "enter ")
}

func TestShedTable_OpenPickerHintsOfferOnlyThePickersKeys(t *testing.T) {
	t.Parallel()
	for _, size := range [][2]int{{64, 20}, {100, 30}} {
		tbl := shedTableAt(size[0], size[1])
		tbl.Picker.Show()

		out := tuitest.StripANSI(tbl.RenderTable(noPiles).Content)
		assert.NotContains(t, out, "d draw", "%dx%d", size[0], size[1])
		assert.Contains(t, out, "←/→/↑/↓ select · enter pick · esc back", "%dx%d", size[0], size[1])
	}
}

func TestShedTable_ScrolledHandCountsItsHiddenCards(t *testing.T) {
	t.Parallel()
	tbl := shedTableAt(styles.MinWidth, styles.MinHeight)
	tbl.Base.Hand = nil
	for i := range 45 {
		tbl.Base.Hand = append(tbl.Base.Hand, deck.Card{Rank: deck.AllRanks[i%13], Suit: deck.Spades})
	}

	out := tuitest.StripANSI(tbl.RenderTable(func() string { return "PILE" }).Content)
	assert.Contains(t, out, "↓12", "33 of 45 cards shown, and nothing said about the rest")
	assert.Contains(t, out, "PILE")
	assert.Equal(t, styles.MinHeight, lg.Height(out))
	assert.Equal(t, styles.MinWidth, lg.Width(out))
}

func TestPickerKeyHints_WrapNoTallerThanTheHandKeys(t *testing.T) {
	t.Parallel()
	for width := styles.MinWidth; width <= 120; width++ {
		assert.LessOrEqual(t, styles.KeyBarRows(width, pickerKeyHints...),
			styles.KeyBarRows(width, handKeyHints...), "width %d", width)
	}
}

func TestShedTable_HandleLeavesTheFrameToSession(t *testing.T) {
	t.Parallel()
	tbl := shedTableAt(80, 40)

	_ = tbl.Handle(tea.WindowSizeMsg{Width: 120, Height: 50}, func() {}, ShedMoves{})
	assert.Equal(t, 120, tbl.Global.Width)
	assert.Equal(t, 0, tbl.Selected)
}

func TestShedTable_TheKeyLineMentionsTheDigitKeys(t *testing.T) {
	t.Parallel()
	for _, size := range tuitest.FitSizes {
		tbl := shedTableAt(size.Width, size.Height)
		for _, myTurn := range []bool{true, false} {
			tbl.Base.MyTurn = myTurn
			out := tuitest.StripANSI(tbl.RenderTable(noPiles).Content)
			assert.Contains(t, out, "0-9 jump", "%dx%d, on turn %v", size.Width, size.Height, myTurn)
		}
	}
}

func TestShedTable_ThePilesAreNeverCutOffBetweenTheSideSeats(t *testing.T) {
	t.Parallel()
	for opponents := 1; opponents <= 9; opponents++ {
		for width := styles.MinWidth; width <= 220; width += 4 {
			for _, height := range []int{styles.MinHeight, 24, 40} {
				tbl := shedTableAt(width, height)
				for i := range opponents {
					tbl.Base.Opponents = append(tbl.Base.Opponents,
						game.PlayerSnapshot{ID: strconv.Itoa(i), Name: "carol_the_great" + strconv.Itoa(i), HandSize: 7})
				}
				out := tbl.RenderTable(func() string { return tbl.RenderPiles(deck.Card{Rank: deck.Nine, Suit: deck.Hearts}) }).Content
				assert.Equal(t, -1, tuitest.ClippedBoxRow(out), "%d opponents at %dx%d:\n%s",
					opponents, width, height, tuitest.StripANSI(out))
			}
		}
	}
}

func TestShedTable_ThePickerIsNeverCutOffBetweenTheSideSeats(t *testing.T) {
	t.Parallel()
	pickers := map[string][]string{
		"crazy eights": {"♠ Spades", "♥ Hearts", "♦ Diamonds", "♣ Clubs"},
		"uno":          {"Red", "Yellow", "Green", "Blue"},
	}
	for name, labels := range pickers {
		for opponents := 1; opponents <= 9; opponents++ {
			for width := styles.MinWidth; width <= 220; width += 4 {
				for _, height := range []int{styles.MinHeight, 24, 40} {
					tbl := shedTableAt(width, height)
					tbl.Picker = ChoicePicker{Title: "Pick one:", Open: true}
					for _, label := range labels {
						tbl.Picker.Choices = append(tbl.Picker.Choices, Choice{Label: label})
					}
					for i := range opponents {
						tbl.Base.Opponents = append(tbl.Base.Opponents,
							game.PlayerSnapshot{ID: strconv.Itoa(i), Name: "WWWWWWWWWWWWWWWW", HandSize: 7})
					}
					out := tbl.RenderTable(noPiles).Content
					require.Equal(t, -1, tuitest.ClippedBoxRow(out), "%s, %d opponents at %dx%d:\n%s",
						name, opponents, width, height, tuitest.StripANSI(out))
				}
			}
		}
	}
}
