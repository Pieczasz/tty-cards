package crazyeight

import (
	"testing"
	"time"

	"github.com/Pieczasz/tty-cards/internal/game/gametest"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	logic "github.com/Pieczasz/tty-cards/internal/game/crazyeight"
	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"
)

type galleryTable struct {
	seats  int
	hero   int
	onTurn bool
	hand   []deck.Card
	keys   []string
	after  func(e *game.Engine, m *model)
}

func (gt galleryTable) render(t *testing.T, theme *styles.Theme, width, height int) string {
	t.Helper()
	e := gametest.StartTable(t, &logic.Rules{}, tuitest.GalleryPlayers(gt.seats))
	heroID := ""
	e.WithState(func(s *game.State) {
		hero := s.Players[gt.hero]
		heroID = hero.ID
		if gt.hand != nil {
			hero.Cards = gt.hand
		}
		s.CurrentTurn = (gt.hero + 1) % gt.seats
		if gt.onTurn {
			s.CurrentTurn = gt.hero
		}
		s.Discard.Add(deck.Card{Rank: deck.Nine, Suit: deck.Hearts})
		s.Extra.(*logic.State).CurrentSuit = deck.Hearts
	})
	global := router.GlobalContext{
		Player:       &game.Player{ID: heroID, Name: tuitest.WorstNames[gt.hero]},
		LobbyManager: lobby.NewManager(t.Context(), nil, game.NewRegistry()),
		Theme:        theme, Width: width, Height: height,
	}
	m, _ := New(global, game.Bind(e, heroID), "crazy_eights").(*model)
	defer m.Close()
	for _, k := range gt.keys {
		_, _ = m.Update(tuitest.Key(k))
	}
	if gt.after != nil {
		gt.after(e, m)
	}
	return m.View().Content
}

func mixedHand(n int) []deck.Card {
	suits := []deck.Suit{deck.Spades, deck.Hearts, deck.Diamonds, deck.Clubs}
	hand := make([]deck.Card, n)
	for i := range hand {
		hand[i] = deck.Card{Rank: deck.Rank((i*5)%13 + 1), Suit: suits[i%4]}
	}
	return hand
}

func TestGallery(t *testing.T) {
	t.Parallel()
	g := tuitest.OpenGallery(t)
	eight := deck.Card{Rank: deck.Eight, Suit: deck.Clubs}
	wrong := deck.Card{Rank: deck.Two, Suit: deck.Spades}
	winning := deck.Card{Rank: deck.King, Suit: deck.Hearts}
	states := map[string]galleryTable{
		"your-turn-six-seats":     {seats: 6, onTurn: true, hand: mixedHand(9)},
		"your-turn-two-seats":     {seats: 2, onTurn: true, hand: mixedHand(7)},
		"waiting-for-others":      {seats: 6, hero: 2, hand: mixedHand(8)},
		"suit-picker":             {seats: 4, onTurn: true, hand: append([]deck.Card{eight}, mixedHand(6)...), keys: []string{"0", "enter"}},
		"rejected-move":           {seats: 4, onTurn: true, hand: append([]deck.Card{wrong}, mixedHand(6)...), keys: []string{"0", "enter"}},
		"huge-hand":               {seats: 3, onTurn: true, hand: mixedHand(31)},
		"clock-running-out":       {seats: 3, onTurn: true, hand: mixedHand(5), after: func(_ *game.Engine, m *model) { m.Base.TurnRemaining = 4200 * time.Millisecond }},
		"leave-confirm":           {seats: 4, onTurn: true, hand: mixedHand(7), keys: []string{"esc"}},
		"match-won":               {seats: 6, onTurn: true, hand: []deck.Card{winning}, keys: []string{"enter"}, after: func(_ *game.Engine, m *model) { m.syncState() }},
		"match-lost-other-winner": {seats: 6, hero: 3, hand: mixedHand(4), after: opponentWins},
		"forfeit":                 {seats: 3, onTurn: true, hand: mixedHand(5), after: everyoneElseLeaves},
	}
	for state, gt := range states {
		g.Shoot(t, "crazy-eights", state, func(theme *styles.Theme, width, height int) string {
			return gt.render(t, theme, width, height)
		})
	}
}

func opponentWins(e *game.Engine, m *model) {
	winner := ""
	e.WithState(func(s *game.State) {
		p := s.Players[s.CurrentTurn]
		p.Cards = []deck.Card{{Rank: deck.King, Suit: deck.Hearts}}
		winner = p.ID
	})
	_ = e.SubmitAction(winner, logic.ActionPlayCard{Card: deck.Card{Rank: deck.King, Suit: deck.Hearts}})
	m.syncState()
}

func everyoneElseLeaves(e *game.Engine, m *model) {
	for _, p := range e.Snapshot().Players {
		if p.ID != m.HeroID() {
			e.RemovePlayer(p.ID)
		}
	}
	m.syncState()
}
