package gameviewtest

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"
	"github.com/Pieczasz/tty-cards/internal/tui/views/gameview"

	tea "charm.land/bubbletea/v2"
	"github.com/stretchr/testify/assert"
)

func ShedBase(hand []deck.Card, top deck.Card, opponents ...string) gameview.BaseState {
	seats := make([]game.PlayerSnapshot, 0, len(opponents)+1)
	for i, name := range append([]string{"hero"}, opponents...) {
		seats = append(seats, game.PlayerSnapshot{ID: name, Name: name, HandSize: 3 + i})
	}
	return gameview.BaseState{
		Phase: game.Playing, MyTurn: true, Hand: hand, TopDiscard: top,
		Seats: seats, Opponents: seats[1:], DeckSize: 20,
		CurrentPlayerName: "hero", CurrentPlayerID: "hero", TurnRemaining: 12 * time.Second,
	}
}

func KeepsThePileAndThePickerWhole(
	t *testing.T, handOf func(cards int) []deck.Card, viewAt func(width, height int) (tea.Model, *gameview.ShedTable),
) {
	t.Helper()
	for _, width := range []int{styles.MinWidth, 72, 80, 100, 120} {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			t.Parallel()
			for height := styles.MinHeight; height <= 50; height++ {
				for _, cards := range []int{7, 10, 12, 46, 60} {
					at := fmt.Sprintf("%dx%d, %d cards", width, height, cards)
					m, table := viewAt(width, height)
					table.Base.Hand = handOf(cards)

					for _, myTurn := range []bool{true, false} {
						table.Base.MyTurn = myTurn
						assert.Containsf(t, tuitest.StripANSI(m.View().Content), wholePile(width, height, cards),
							"%s, on turn %v: the pile is cut", at, myTurn)
					}

					table.Base.MyTurn, table.Picker.Open = true, true
					topBorder, _, _ := strings.Cut(tuitest.StripANSI(table.Picker.Render(table.Global.Palette())), "\n")
					assert.Containsf(t, tuitest.StripANSI(m.View().Content), topBorder, "%s: the picker is cut", at)
				}
			}
		})
	}
}

func wholePile(width, height, cards int) string {
	if _, mini := gameview.HandLayout(width, height, cards, 1); mini {
		return "[???] stock 20   ["
	}
	return "╭─────────╮   ╭─────────╮"
}
