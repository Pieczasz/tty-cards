package ginrummy

import (
	"testing"

	"github.com/Pieczasz/tty-cards/internal/game/gametest"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	logic "github.com/Pieczasz/tty-cards/internal/game/ginrummy"
	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"
)

type galleryTable struct {
	hero  int
	until func(s *game.State, e *logic.State) bool
	hand  []deck.Card
	setup func(s *game.State, e *logic.State)
	keys  []string
	after func(e *game.Engine, m *model)
}

func (gt galleryTable) render(t *testing.T, theme *styles.Theme, width, height int) string {
	t.Helper()
	e := gametest.StartTable(t, &logic.Rules{}, tuitest.GalleryPlayers(2))
	heroID := e.Snapshot().Players[gt.hero].ID
	if gt.until != nil {
		gametest.PlayUntil(e, func(s *game.State) bool { return gt.until(s, s.Extra.(*logic.State)) })
	}
	e.WithState(func(s *game.State) {
		if gt.hand != nil {
			s.Players[gt.hero].Cards = gt.hand
		}
		if gt.setup != nil {
			gt.setup(s, s.Extra.(*logic.State))
		}
	})
	global := router.GlobalContext{
		Player:       &game.Player{ID: heroID, Name: tuitest.WorstNames[gt.hero]},
		LobbyManager: lobby.NewManager(t.Context(), nil, game.NewRegistry()),
		Theme:        theme, Width: width, Height: height,
	}
	m, _ := New(global, game.Bind(e, heroID), "gin_rummy").(*model)
	defer m.Close()
	for _, k := range gt.keys {
		_, _ = m.Update(tuitest.Key(k))
	}
	m.syncState()
	if gt.after != nil {
		gt.after(e, m)
	}
	return m.View().Content
}

func heroIn(heroID string, phase logic.Phase) func(*game.State, *logic.State) bool {
	return func(s *game.State, e *logic.State) bool {
		return e.Phase == phase && s.Players[s.CurrentTurn].ID == heroID
	}
}

func cards(spec ...deck.Card) []deck.Card { return spec }

func c(r deck.Rank, s deck.Suit) deck.Card { return deck.Card{Rank: r, Suit: s} }

var (
	melds = cards(
		c(deck.Ace, deck.Spades), c(deck.Two, deck.Spades), c(deck.Three, deck.Spades),
		c(deck.Four, deck.Hearts), c(deck.Four, deck.Diamonds), c(deck.Four, deck.Clubs),
		c(deck.Seven, deck.Clubs), c(deck.Eight, deck.Clubs), c(deck.Nine, deck.Clubs),
	)
	knockHand = append(cards(c(deck.King, deck.Diamonds)), append(melds[:9:9], c(deck.Five, deck.Hearts))...)
	ginHand   = append(cards(c(deck.King, deck.Diamonds)), append(melds[:9:9], c(deck.Ten, deck.Clubs))...)
)

func TestGallery(t *testing.T) {
	t.Parallel()
	g := tuitest.OpenGallery(t)
	hero := tuitest.GalleryPlayers(1)[0].ID
	draw, discard := heroIn(hero, logic.PhaseAwaitingDraw), heroIn(hero, logic.PhaseAwaitingDiscard)
	handOver := func(_ *game.State, e *logic.State) bool { return e.Phase == logic.PhaseHandOver }
	nearTheEnd := func(s *game.State, e *logic.State) { e.CumulativeScores[s.Players[0].ID] = 92 }
	states := map[string]galleryTable{
		"your-turn-draw":     {until: draw},
		"your-turn-discard":  {until: discard},
		"waiting-for-others": {hero: 1, until: draw},
		"knock-refused":      {until: discard, keys: []string{"k"}},
		"hand-over-knock":    {until: discard, hand: knockHand, keys: []string{"0", "k"}},
		"hand-over-gin":      {until: discard, hand: ginHand, keys: []string{"0", "k"}},
		"hand-over-not-on-turn": {hero: 1, until: heroIn(tuitest.GalleryPlayers(2)[1].ID, logic.PhaseAwaitingDiscard),
			hand: knockHand, after: func(e *game.Engine, m *model) {
				_ = e.SubmitAction(m.HeroID(), logic.ActionKnock{Discard: knockHand[0]})
				m.syncState()
			}},
		"hand-over-wall":       {until: handOver},
		"match-over":           {until: discard, hand: ginHand, setup: nearTheEnd, keys: []string{"0", "k"}},
		"forfeit-after-leaver": {until: draw, after: opponentLeaves},
		"leave-confirm":        {until: draw, keys: []string{"esc"}},
	}
	for state, gt := range states {
		g.Shoot(t, "gin-rummy", state, func(theme *styles.Theme, width, height int) string {
			return gt.render(t, theme, width, height)
		})
	}
}

func opponentLeaves(e *game.Engine, m *model) {
	e.RemovePlayer(m.Base.Seats[1].ID)
	m.syncState()
}
