package crazyeight

import (
	"fmt"
	"image/color"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"
	"github.com/Pieczasz/tty-cards/internal/tui/views/gameview"
	"github.com/Pieczasz/tty-cards/internal/tui/views/gameview/gameviewtest"

	tea "charm.land/bubbletea/v2"
	lg "charm.land/lipgloss/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func handOf(n int) []deck.Card {
	hand := make([]deck.Card, 0, n)
	suits := []deck.Suit{deck.Spades, deck.Hearts, deck.Diamonds, deck.Clubs}
	for i := range n {
		hand = append(hand, deck.Card{Rank: deck.Rank(i%13 + 1), Suit: suits[i%len(suits)]})
	}
	return hand
}

func viewAt(width, height int, opponents ...string) *model {
	return &model{
		Global:      router.GlobalContext{Theme: styles.NewTheme(true), Width: width, Height: height},
		Base:        gameviewtest.ShedBase(handOf(12), deck.Card{Rank: deck.Nine, Suit: deck.Hearts}, opponents...),
		currentSuit: deck.Hearts,
		Picker:      suitPicker,
	}
}

func TestView_FitsTheTerminal(t *testing.T) {
	t.Parallel()

	sizes := tuitest.FitSizes
	for _, size := range sizes {
		for _, opponents := range [][]string{
			{"bob"},
			{"bob", "carol", "dave"},
			{"bob", "carol", "dave", "erin", "frank", "grace"},
		} {
			name := fmt.Sprintf("%dx%d_with_%d_opponents", size.Width, size.Height, len(opponents))
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				m := viewAt(size.Width, size.Height, opponents...)

				for _, picking := range []bool{false, true} {
					m.Picker.Open = picking
					out := m.View().Content
					assert.LessOrEqual(t, lg.Width(out), size.Width, "picker=%v overran the width", picking)
					assert.LessOrEqual(t, lg.Height(out), size.Height, "picker=%v overran the height", picking)
				}
			})
		}
	}
}

func TestView_KeepsThePileAndThePickerWhole(t *testing.T) {
	t.Parallel()
	gameviewtest.KeepsThePileAndThePickerWhole(t, handOf, func(width, height int) (tea.Model, *gameview.ShedTable) {
		m := viewAt(width, height, "bob")
		return m, &m.ShedTable
	})
}

func TestRenderCurrentSuitIndicator_NamesEverySuit(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		suit deck.Suit
		want string
	}{
		{name: "spades", suit: deck.Spades, want: "Spades"},
		{name: "hearts", suit: deck.Hearts, want: "Hearts"},
		{name: "diamonds", suit: deck.Diamonds, want: "Diamonds"},
		{name: "clubs", suit: deck.Clubs, want: "Clubs"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m := viewAt(80, 40, "bob")
			m.currentSuit = tc.suit
			assert.Contains(t, m.renderCurrentSuitIndicator(), tc.want)
		})
	}

	t.Run("no suit draws nothing", func(t *testing.T) {
		t.Parallel()
		m := viewAt(80, 40, "bob")
		m.currentSuit = deck.NoSuit
		assert.Empty(t, m.renderCurrentSuitIndicator())
	})
}

func TestRenderSuitPicker_OffersEverySuit(t *testing.T) {
	t.Parallel()

	m := viewAt(100, 40, "bob")
	assert.Empty(t, m.Picker.Render(m.Global.Palette()), "closed, the picker draws nothing")

	m.Picker.Open = true
	m.Picker.Cursor = 2
	out := m.Picker.Render(m.Global.Palette())
	for _, c := range suitPicker.Choices {
		assert.Contains(t, out, c.Label)
	}
	assert.Contains(t, out, "Pick a suit")
}

func TestView_ShrinksThePilesBeforeTheHand(t *testing.T) {
	t.Parallel()

	m := viewAt(80, 24, "bob")
	m.Base.Hand = handOf(7)
	out := tuitest.StripANSI(m.View().Content)
	assert.Contains(t, out, "[???] stock 20   [ 9♥]", "the piles give up their art first")
	assert.Contains(t, out, ">0<", "so the hand can fan, numbered")
	assert.NotContains(t, out, "╭─────────╮   ╭─────────╮")
	assert.LessOrEqual(t, lg.Height(out), 24)

	m = viewAt(120, 50, "bob")
	m.Base.Hand = handOf(7)
	assert.Contains(t, tuitest.StripANSI(m.View().Content), "╭─────────╮   ╭─────────╮", "with room to spare the piles keep their art")
}

func TestRenderCurrentSuitIndicator_HasTheColorOfTheCards(t *testing.T) {
	t.Parallel()
	m := viewAt(80, 40, "bob")
	theme := m.Global.Palette()
	for suit, tone := range map[deck.Suit]color.Color{
		deck.Hearts: theme.SuitRed, deck.Diamonds: theme.SuitRed, deck.Spades: theme.SuitDark, deck.Clubs: theme.SuitDark,
	} {
		m.currentSuit = suit
		choice, ok := suitPicker.Lookup(suit)
		require.True(t, ok)
		assert.Contains(t, m.renderCurrentSuitIndicator(), lg.NewStyle().Bold(true).Foreground(tone).Render(choice.Label))
	}
}
