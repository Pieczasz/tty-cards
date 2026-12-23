package uno

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	logic "github.com/Pieczasz/tty-cards/internal/game/uno"
	"github.com/Pieczasz/tty-cards/internal/tui/components"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"
	"github.com/Pieczasz/tty-cards/internal/tui/views/gameview"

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

func seatsOf(names ...string) []game.PlayerSnapshot {
	seats := make([]game.PlayerSnapshot, 0, len(names))
	for i, n := range names {
		seats = append(seats, game.PlayerSnapshot{ID: n, Name: n, HandSize: 3 + i})
	}
	return seats
}

func viewAt(width, height int, opponents ...string) *model {
	opps := seatsOf(opponents...)
	return &model{
		Global: router.GlobalContext{Theme: styles.NewTheme(true), Width: width, Height: height},
		Base: gameview.BaseState{
			Phase:             game.Playing,
			MyTurn:            true,
			Hand:              handOf(12),
			TopDiscard:        deck.Card{Rank: deck.Five, Suit: logic.ColorRed},
			Seats:             append(seatsOf("hero"), opps...),
			Opponents:         opps,
			DeckSize:          20,
			CurrentPlayerName: "hero",
			CurrentPlayerID:   "hero",
			TurnRemaining:     12 * time.Second,
		},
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

func TestView_WaitingAndFinishedScreens(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name  string
		phase game.Phase
		want  string
	}{
		{name: "waiting for the table to start", phase: game.Waiting, want: "Waiting for the game to start"},
		{name: "the game is over", phase: game.Finished, want: "MATCH"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			m := viewAt(80, 24, "bob")
			m.Base.Phase = tc.phase
			m.Base.WinnerName = "bob"

			out := m.View().Content
			assert.Contains(t, out, tc.want)
			assert.LessOrEqual(t, lg.Height(out), 24)
		})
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

func wholePile(width, height, cards int) string {
	if _, mini := gameview.HandLayout(width, height, cards, 1); mini {
		return "[???] stock 20   ["
	}
	return "╭─────────╮   ╭─────────╮"
}

func TestView_KeepsThePileAndThePickerWhole(t *testing.T) {
	t.Parallel()

	for _, width := range []int{styles.MinWidth, 72, 80, 100, 120} {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			t.Parallel()
			for height := styles.MinHeight; height <= 50; height++ {
				for _, cards := range []int{7, 12, 46, 60} {
					at := fmt.Sprintf("%dx%d, %d cards", width, height, cards)
					m := viewAt(width, height, "bob")
					m.Base.Hand = handOf(cards)

					for _, myTurn := range []bool{true, false} {
						m.Base.MyTurn = myTurn
						out := tuitest.StripANSI(m.View().Content)
						assert.Containsf(t, out, wholePile(width, height, cards), "%s, on turn %v: the pile is cut", at, myTurn)
					}

					m.Base.MyTurn, m.Picker.Open = true, true
					picker := tuitest.StripANSI(m.Picker.Render(m.Global.Palette()))
					topBorder, _, _ := strings.Cut(picker, "\n")
					assert.Containsf(t, tuitest.StripANSI(m.View().Content), topBorder, "%s: the picker is cut", at)
				}
			}
		})
	}
}

func TestView_ShowsTheLastRejectedActionAndStillFits(t *testing.T) {
	t.Parallel()

	m := viewAt(styles.MinWidth, styles.MinHeight, "bob")
	m.ActionErr = errors.New("that card does not match the colour")

	out := m.View().Content
	assert.Contains(t, out, "does not match")
	assert.LessOrEqual(t, lg.Height(out), styles.MinHeight)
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
			assert.Contains(t, hand, "WILD", "%dx%d: the fanned hand shows the wild's face", size.Width, size.Height)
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
