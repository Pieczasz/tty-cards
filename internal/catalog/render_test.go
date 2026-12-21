package catalog

import (
	"fmt"
	"path"
	"reflect"
	"strings"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/tui/components"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"

	tea "charm.land/bubbletea/v2"
	lg "charm.land/lipgloss/v2"
	"github.com/Pieczasz/tty-cards/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGameViews_RenderInsideTheTerminal(t *testing.T) {
	t.Parallel()

	sizes := []struct{ w, h int }{
		{styles.MinWidth, styles.MinHeight},
		{80, 24},
		{100, 30},
		{120, 40},
	}
	handSizes := []int{7, 13, 25}

	for _, entry := range Games {
		for seats := entry.MinPlayers; seats <= min(entry.MaxPlayers, 6); seats++ {
			for _, size := range sizes {
				for _, handSize := range handSizes {
					name := fmt.Sprintf("%s/seats=%d/%dx%d/hand=%d",
						entry.Slug, seats, size.w, size.h, handSize)
					t.Run(name, func(t *testing.T) {
						t.Parallel()

						m := seatedView(t, entry, seats, size.w, size.h)
						setHand(m, longHand(handSize))

						out := m.View().Content
						assert.LessOrEqual(t, lg.Width(out), size.w, "the frame is wider than the terminal")
						assert.LessOrEqual(t, lg.Height(out), size.h, "the frame is taller than the terminal")
					})
				}
			}
		}
	}
}

func TestGameViews_NeverShowAnotherSeatsCards(t *testing.T) {
	t.Parallel()

	for _, entry := range Games {
		t.Run(entry.Slug, func(t *testing.T) {
			t.Parallel()

			engine, m := seatedEngineAndView(t, entry, entry.MinPlayers, 120, 40)

			hero := heroHand(t, engine, testutil.SeatID(1))
			out := stripANSI(m.View().Content)

			var others []deck.Card
			engine.WithState(func(state *game.State) {
				for _, p := range state.Players {
					if p == nil || p.ID == testutil.SeatID(1) {
						continue
					}
					others = append(others, p.Cards...)
				}
			})
			require.NotEmpty(t, others, "the other seats have to be holding something")

			for _, card := range others {
				if containsCard(hero, card) {
					continue
				}
				assert.NotContains(t, out, cardGlyphs(card),
					"%v belongs to another seat", card)
			}
		})
	}
}

func cardGlyphs(c deck.Card) string {
	return strings.Trim(tuitest.StripANSI(components.RenderMiniCard(styles.NewTheme(true), c)), "[ ]")
}

func containsCard(hand []deck.Card, card deck.Card) bool {
	for _, c := range hand {
		if c.Rank == card.Rank && c.Suit == card.Suit {
			return true
		}
	}
	return false
}

func heroHand(t *testing.T, engine *game.Engine, playerID string) []deck.Card {
	t.Helper()
	_, hand, _ := game.Bind(engine, playerID).Frame(nil)
	return hand
}

func seatedView(t *testing.T, entry Entry, seats, width, height int) tea.Model {
	t.Helper()
	_, m := seatedEngineAndView(t, entry, seats, width, height)
	return m
}

func seatedEngineAndView(t *testing.T, entry Entry, seats, width, height int) (*game.Engine, tea.Model) {
	t.Helper()

	rules := entry.Factory()
	engine := game.NewEngine(rules, testutil.Players(seats))
	require.NoError(t, engine.Start())
	t.Cleanup(engine.Close)

	global := router.GlobalContext{
		Player: lobby.NewPlayer(&db.User{ID: testutil.UID(1), Username: "p1"}),
		Theme:  styles.NewTheme(true),
		Width:  width,
		Height: height,
	}
	model := entry.View(global, game.Bind(engine, testutil.SeatID(1)), entry.Slug)
	requireSameGame(t, rules, model)
	return engine, model
}

func requireSameGame(t *testing.T, rules game.Rules, model tea.Model) {
	t.Helper()
	rulesPkg := path.Base(reflect.TypeOf(rules).Elem().PkgPath())
	viewPkg := path.Base(reflect.TypeOf(model).Elem().PkgPath())

	require.Equal(t, rulesPkg, viewPkg,
		"this catalog entry pairs the %s rules with the %s view", rulesPkg, viewPkg)
}

func setHand(m tea.Model, hand []deck.Card) {
	if path.Base(reflect.TypeOf(m).Elem().PkgPath()) == "poker" {
		return
	}
	reflect.ValueOf(m).Elem().FieldByName("Base").FieldByName("Hand").Set(reflect.ValueOf(hand))
}

func longHand(n int) []deck.Card {
	suits := []deck.Suit{deck.Spades, deck.Hearts, deck.Diamonds, deck.Clubs}
	hand := make([]deck.Card, 0, n)
	for i := range n {
		hand = append(hand, deck.Card{
			Rank: deck.AllRanks[i%len(deck.AllRanks)],
			Suit: suits[i%len(suits)],
		})
	}
	return hand
}

func stripANSI(s string) string {
	var out strings.Builder
	inEscape := false
	for _, r := range s {
		switch {
		case r == 0x1b:
			inEscape = true
		case inEscape && (r == 'm' || r == 'K' || r == 'H'):
			inEscape = false
		case !inEscape:
			out.WriteRune(r)
		}
	}
	return out.String()
}
