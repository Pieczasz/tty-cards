package uno

import (
	"testing"
	"time"

	"github.com/Pieczasz/tty-cards/internal/game/gametest"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	logic "github.com/Pieczasz/tty-cards/internal/game/uno"
	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"
)

type galleryTable struct {
	seats    int
	hero     int
	onTurn   bool
	hand     []deck.Card
	keys     []string
	reversed bool
	after    func(e *game.Engine, m *model)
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
		s.Discard.Add(deck.Card{Rank: deck.Five, Suit: logic.ColorRed})
		s.Extra.(*logic.State).CurrentColor = logic.ColorRed
		if gt.reversed {
			s.Extra.(*logic.State).Direction = logic.Counterclockwise
		}
	})
	global := router.GlobalContext{
		Player:       &game.Player{ID: heroID, Name: tuitest.WorstNames[gt.hero]},
		LobbyManager: lobby.NewManager(t.Context(), nil, game.NewRegistry()),
		Theme:        theme, Width: width, Height: height,
	}
	m, _ := New(global, game.Bind(e, heroID), "uno").(*model)
	defer m.Close()
	for _, k := range gt.keys {
		_, _ = m.Update(tuitest.Key(k))
	}
	if gt.after != nil {
		gt.after(e, m)
	}
	return m.View().Content
}

var unoRanks = []deck.Rank{
	logic.Zero, logic.One, deck.Two, deck.Three, deck.Four, deck.Six, deck.Seven, deck.Eight, deck.Nine,
	logic.Skip, logic.Reverse, logic.DrawTwo,
}

func mixedHand(n int) []deck.Card {
	colors := []deck.Suit{logic.ColorBlue, logic.ColorYellow, logic.ColorGreen, logic.ColorRed}
	hand := make([]deck.Card, n)
	for i := range hand {
		hand[i] = deck.Card{Rank: unoRanks[(i*5)%len(unoRanks)], Suit: colors[i%4]}
		if i%7 == 6 {
			hand[i] = deck.Card{Rank: logic.WildDrawFour}
		}
	}
	return hand
}

func TestGallery(t *testing.T) {
	t.Parallel()
	g := tuitest.OpenGallery(t)
	wild := deck.Card{Rank: logic.Wild}
	wrong := deck.Card{Rank: deck.Two, Suit: logic.ColorBlue}
	winning := deck.Card{Rank: deck.Five, Suit: logic.ColorGreen}
	states := map[string]galleryTable{
		"your-turn-ten-seats":     {seats: 10, onTurn: true, hand: mixedHand(9)},
		"counterclockwise":        {seats: 4, onTurn: true, hand: mixedHand(7), reversed: true},
		"your-turn-two-seats":     {seats: 2, onTurn: true, hand: mixedHand(7)},
		"waiting-for-others":      {seats: 10, hero: 2, hand: mixedHand(8)},
		"color-picker":            {seats: 4, onTurn: true, hand: append([]deck.Card{wild}, mixedHand(6)...), keys: []string{"0", "enter"}},
		"rejected-move":           {seats: 4, onTurn: true, hand: append([]deck.Card{wrong}, mixedHand(6)...), keys: []string{"0", "enter"}},
		"huge-hand":               {seats: 3, onTurn: true, hand: mixedHand(31)},
		"clock-running-out":       {seats: 3, onTurn: true, hand: mixedHand(5), after: func(_ *game.Engine, m *model) { m.Base.TurnRemaining = 4200 * time.Millisecond }},
		"leave-confirm":           {seats: 4, onTurn: true, hand: mixedHand(7), keys: []string{"esc"}},
		"match-won":               {seats: 10, onTurn: true, hand: []deck.Card{winning}, keys: []string{"enter"}, after: func(_ *game.Engine, m *model) { m.syncState() }},
		"match-lost-other-winner": {seats: 10, hero: 3, hand: mixedHand(4), after: opponentWins},
		"forfeit":                 {seats: 3, onTurn: true, hand: mixedHand(5), after: everyoneElseLeaves},
	}
	for state, gt := range states {
		g.Shoot(t, "uno", state, func(theme *styles.Theme, width, height int) string {
			return gt.render(t, theme, width, height)
		})
	}
}

func opponentWins(e *game.Engine, m *model) {
	winner := ""
	e.WithState(func(s *game.State) {
		p := s.Players[s.CurrentTurn]
		p.Cards = []deck.Card{{Rank: deck.Five, Suit: logic.ColorBlue}}
		winner = p.ID
	})
	_ = e.SubmitAction(winner, logic.ActionPlayCard{Card: deck.Card{Rank: deck.Five, Suit: logic.ColorBlue}})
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
