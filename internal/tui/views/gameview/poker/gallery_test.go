package poker

import (
	"testing"

	"github.com/Pieczasz/tty-cards/internal/game/gametest"

	"github.com/Pieczasz/tty-cards/internal/game"
	logic "github.com/Pieczasz/tty-cards/internal/game/poker"
	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"
)

type galleryTable struct {
	seats  int
	hero   int
	setup  func(s *game.State, e *logic.State)
	drive  func(e *game.Engine, heroID string)
	keys   []string
	after  func(m *model)
	stacks bool
}

func (gt galleryTable) render(t *testing.T, theme *styles.Theme, width, height int) string {
	t.Helper()
	e := gametest.StartTable(t, &logic.Rules{}, tuitest.GalleryPlayers(gt.seats))
	heroID := e.Snapshot().Players[gt.hero].ID
	e.WithState(func(s *game.State) {
		extra := s.Extra.(*logic.State)
		if gt.stacks {
			moveChipsAround(s, extra)
		}
		if gt.setup != nil {
			gt.setup(s, extra)
		}
	})
	if gt.drive != nil {
		gt.drive(e, heroID)
	}
	global := router.GlobalContext{
		Player:       &game.Player{ID: heroID, Name: tuitest.WorstNames[gt.hero]},
		LobbyManager: lobby.NewManager(t.Context(), nil, game.NewRegistry()),
		Theme:        theme, Width: width, Height: height,
	}
	m, _ := New(global, game.Bind(e, heroID), "poker").(*model)
	defer m.Close()
	for _, k := range gt.keys {
		_, _ = m.Update(tuitest.Key(k))
	}
	if gt.after != nil {
		gt.after(m)
	}
	return m.View().Content
}

func playUntil(e *game.Engine, done func(s *game.State, extra *logic.State) bool, move func(s *game.State) game.Action) {
	for range 500 {
		var id string
		var act game.Action
		stop := false
		e.WithState(func(s *game.State) {
			extra := s.Extra.(*logic.State)
			if stop = s.Phase != game.Playing || done(s, extra); stop {
				return
			}
			id, act = s.Players[s.CurrentTurn].ID, move(s)
		})
		if stop || e.SubmitAction(id, act) != nil {
			return
		}
	}
}

func calling(s *game.State) game.Action {
	if s.Extra.(*logic.State).ToCall(s.Players[s.CurrentTurn].ID) == 0 {
		return logic.ActionCheck{}
	}
	return logic.ActionCall{}
}

func folding(*game.State) game.Action { return logic.ActionFold{} }

func onTurn(heroID string) func(*game.State, *logic.State) bool {
	return func(s *game.State, _ *logic.State) bool { return s.Players[s.CurrentTurn].ID == heroID }
}

func onRiverTurn(heroID string) func(*game.State, *logic.State) bool {
	return func(s *game.State, e *logic.State) bool {
		return len(e.Table) == logic.BoardSize && s.Players[s.CurrentTurn].ID == heroID
	}
}

func handOver(_ *game.State, e *logic.State) bool { return e.HandComplete() }

func TestGallery(t *testing.T) {
	t.Parallel()
	g := tuitest.OpenGallery(t)
	toHero := func(e *game.Engine, heroID string) { playUntil(e, onTurn(heroID), calling) }
	toRiver := func(e *game.Engine, heroID string) { playUntil(e, onRiverTurn(heroID), calling) }
	allFold := func(e *game.Engine, _ string) { playUntil(e, handOver, folding) }
	showdown := func(e *game.Engine, _ string) { playUntil(e, handOver, calling) }
	lastHand := func(_ *game.State, e *logic.State) { e.HandNumber = e.HandsTotal }
	states := map[string]galleryTable{
		"your-turn-nine-seats":      {seats: 9, drive: toHero, stacks: true},
		"your-turn-two-seats":       {seats: 2, drive: toHero},
		"your-turn-river":           {seats: 4, drive: toRiver, stacks: true},
		"waiting-for-others":        {seats: 9, hero: 4, stacks: true},
		"raise-prompt":              {seats: 6, drive: toHero, keys: []string{"r", "1", "2", "4"}},
		"all-in-prompt":             {seats: 6, drive: toHero, keys: []string{"a"}},
		"leave-confirm":             {seats: 6, drive: toHero, keys: []string{"esc"}},
		"hand-over-everyone-folded": {seats: 9, hero: 3, drive: allFold, stacks: true},
		"hand-over-showdown":        {seats: 6, drive: showdown, stacks: true},
		"hand-over-someone-left": {seats: 6, stacks: true, drive: func(e *game.Engine, _ string) {
			e.RemovePlayer(e.Snapshot().Players[2].ID)
			playUntil(e, handOver, calling)
		}},
		"hand-over-busted": {seats: 4, drive: showdown, after: func(m *model) {
			m.heroSeat().Chips = 0
		}},
		"match-over": {seats: 9, setup: lastHand, drive: showdown, stacks: true},
		"match-over-everyone-left": {seats: 3, drive: func(e *game.Engine, heroID string) {
			for _, p := range e.Snapshot().Players {
				if p.ID != heroID {
					e.RemovePlayer(p.ID)
				}
			}
		}},
	}
	for state, gt := range states {
		g.Shoot(t, "poker", state, func(theme *styles.Theme, width, height int) string {
			return gt.render(t, theme, width, height)
		})
	}
}

func moveChipsAround(s *game.State, extra *logic.State) {
	n := len(s.Players)
	for i := range n / 2 {
		amount := uint(150 * (i + 1))
		loser, winner := extra.Seats[s.Players[i].ID], extra.Seats[s.Players[n-1-i].ID]
		loser.Chips, loser.ChipsAtDeal = loser.Chips-amount, loser.ChipsAtDeal-amount
		winner.Chips, winner.ChipsAtDeal = winner.Chips+amount, winner.ChipsAtDeal+amount
	}
}
