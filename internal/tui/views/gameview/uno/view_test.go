package uno

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/deck"
	logic "github.com/Pieczasz/tty-cards/internal/game/uno"
	"github.com/Pieczasz/tty-cards/internal/tui/components"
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
	colors := []deck.Suit{logic.ColorRed, logic.ColorYellow, logic.ColorGreen, logic.ColorBlue}
	hand := make([]deck.Card, 0, n)
	for i := range n {
		switch i {
		case 3:
			hand = append(hand, deck.Card{Rank: logic.Wild})
		case 7:
			hand = append(hand, deck.Card{Rank: logic.WildDrawFour})
		default:
			hand = append(hand, deck.Card{Rank: deck.Rank(i%9 + 1), Suit: colors[i%len(colors)]})
		}
	}
	return hand
}

func viewAt(width, height int, opponents ...string) *model {
	return &model{
		Global:       router.GlobalContext{Theme: styles.NewTheme(true), Width: width, Height: height},
		Base:         gameviewtest.ShedBase(handOf(12), deck.Card{Rank: deck.Five, Suit: logic.ColorRed}, opponents...),
		currentColor: logic.ColorRed,
		direction:    1,
		Picker:       colorPicker,
		Pack:         components.UnoPack,
	}
}

func TestView_FitsTheTerminal(t *testing.T) {
	t.Parallel()

	for _, size := range tuitest.FitSizes {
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

func TestRenderCenterTable_NamesTheColourAndTheDirection(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name  string
		color deck.Suit
		want  string
	}{
		{name: "red", color: logic.ColorRed, want: "Red"},
		{name: "yellow", color: logic.ColorYellow, want: "Yellow"},
		{name: "green", color: logic.ColorGreen, want: "Green"},
		{name: "blue", color: logic.ColorBlue, want: "Blue"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m := viewAt(100, 50, "bob")
			m.currentColor = tc.color
			assert.Contains(t, m.renderCenterTable(), tc.want)
		})
	}

	t.Run("an unset colour draws no label", func(t *testing.T) {
		t.Parallel()
		m := viewAt(100, 50, "bob")
		m.currentColor = deck.NoSuit
		assert.NotContains(t, m.renderCenterTable(), "Color:")
	})

	t.Run("the direction flips with the play order", func(t *testing.T) {
		t.Parallel()
		m := viewAt(100, 50, "bob")
		assert.Contains(t, m.renderCenterTable(), "Clockwise")
		m.direction = -1
		assert.Contains(t, m.renderCenterTable(), "Counterclockwise")
	})
}

func TestRenderColorPicker_OffersEveryColour(t *testing.T) {
	t.Parallel()

	m := viewAt(100, 50, "bob")
	assert.Empty(t, m.Picker.Render(m.Global.Palette()), "closed, the picker draws nothing")

	m.Picker.Open = true
	out := m.Picker.Render(m.Global.Palette())
	for _, c := range colorPicker.Choices {
		assert.Contains(t, out, c.Label)
	}
	assert.Contains(t, out, "Pick a color")
}

func TestView_KeepsThePileAndThePickerWhole(t *testing.T) {
	t.Parallel()
	gameviewtest.KeepsThePileAndThePickerWhole(t, handOf, func(width, height int) (tea.Model, *gameview.ShedTable) {
		m := viewAt(width, height, "bob")
		return m, &m.ShedTable
	})
}

func TestView_DrawsUnoCardsNotPlayingCards(t *testing.T) {
	t.Parallel()

	for _, size := range append([]tuitest.Size{{Width: 100, Height: 30}}, tuitest.FitSizes...) {
		m := viewAt(size.Width, size.Height, "bob")
		m.Base.Hand = handOf(7)
		out := tuitest.StripANSI(m.View().Content)
		_, hand, found := strings.Cut(out, "YOUR TURN")
		require.True(t, found, "%dx%d", size.Width, size.Height)

		assert.NotRegexp(t, "[♠♥♦♣]", out, "%dx%d: an Uno table has no suits", size.Width, size.Height)
		assert.Contains(t, out, "Color: Red", "%dx%d", size.Width, size.Height)
		if strings.Contains(hand, ">0<") {
			assert.Contains(t, hand, "W I", "%dx%d: the fanned hand shows the wild's face", size.Width, size.Height)
		} else {
			assert.Contains(t, hand, ">R1", "%dx%d: the strip names colour and number", size.Width, size.Height)
		}
	}
}

func TestView_APlayedWildShowsTheChosenColour(t *testing.T) {
	t.Parallel()

	for _, size := range append([]tuitest.Size{{Width: 80, Height: 24}}, tuitest.FitSizes...) {
		m := viewAt(size.Width, size.Height, "bob")
		m.Base.Hand = handOf(7)
		m.Base.TopDiscard = deck.Card{Rank: logic.WildDrawFour}
		m.currentColor = logic.ColorBlue

		center := m.renderCenterTable()
		r, g, b, _ := m.Global.Palette().UnoBlue.RGBA()
		assert.Contains(t, center, fmt.Sprintf("48;2;%d;%d;%d", r>>8, g>>8, b>>8), "%dx%d: the wild is not painted blue", size.Width, size.Height)
		plain := tuitest.StripANSI(center)
		assert.True(t, strings.Contains(plain, "W+4") || strings.Contains(plain, "[B+4]"), "%dx%d: %s", size.Width, size.Height, plain)
	}
}
