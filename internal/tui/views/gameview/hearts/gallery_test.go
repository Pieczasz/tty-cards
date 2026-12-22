package hearts

import (
	"testing"

	"github.com/Pieczasz/tty-cards/internal/game/gametest"

	"github.com/Pieczasz/tty-cards/internal/game"
	logic "github.com/Pieczasz/tty-cards/internal/game/hearts"
	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/styles"
	"github.com/Pieczasz/tty-cards/internal/tui/tuitest"
)

type galleryTable struct {
	hero  int
	setup func(s *game.State, e *logic.State)
	until func(s *game.State, e *logic.State) bool
	keys  []string
	after func(e *game.Engine, m *model)
}

func (gt galleryTable) render(t *testing.T, theme *styles.Theme, width, height int) string {
	t.Helper()
	e := gametest.StartTable(t, &logic.Rules{}, tuitest.GalleryPlayers(heartsSeats))
	heroID := e.Snapshot().Players[gt.hero].ID
	if gt.setup != nil {
		e.WithState(func(s *game.State) { gt.setup(s, s.Extra.(*logic.State)) })
	}
	if gt.until != nil {
		gametest.PlayUntil(e, func(s *game.State) bool { return gt.until(s, s.Extra.(*logic.State)) })
	}
	global := router.GlobalContext{
		Player:       &game.Player{ID: heroID, Name: tuitest.WorstNames[gt.hero]},
		LobbyManager: lobby.NewManager(t.Context(), nil, game.NewRegistry()),
		Theme:        theme, Width: width, Height: height,
	}
	m, _ := New(global, game.Bind(e, heroID), "hearts").(*model)
	defer m.Close()
	for _, k := range gt.keys {
		_, _ = m.Update(tuitest.Key(k))
	}
	if gt.after != nil {
		gt.after(e, m)
	}
	return m.View().Content
}

func heroTurnIn(heroID string, phase logic.Phase, trickCards int) func(*game.State, *logic.State) bool {
	return func(s *game.State, e *logic.State) bool {
		return e.Phase == phase && len(e.TrickCards) >= trickCards && s.Players[s.CurrentTurn].ID == heroID
	}
}

func handIsOver(_ *game.State, e *logic.State) bool { return e.Phase == logic.PhaseHandOver }

func TestGallery(t *testing.T) {
	t.Parallel()
	g := tuitest.OpenGallery(t)
	hero := tuitest.GalleryPlayers(1)[0].ID
	nearTheEnd := func(s *game.State, e *logic.State) {
		for i, p := range s.Players {
			e.CumulativeScores[p.ID] = 70 + 9*i
		}
	}
	states := map[string]galleryTable{
		"passing":               {until: heroTurnIn(hero, logic.PhasePassing, 0)},
		"passing-two-chosen":    {until: heroTurnIn(hero, logic.PhasePassing, 0), keys: []string{"space", "l", "l", "space"}},
		"passing-refused":       {until: heroTurnIn(hero, logic.PhasePassing, 0), keys: []string{"space", "enter"}},
		"your-turn-lead":        {until: heroTurnIn(hero, logic.PhaseTrickPlay, 0)},
		"your-turn-mid-trick":   {until: heroTurnIn(hero, logic.PhaseTrickPlay, 3)},
		"waiting-for-others":    {hero: 1, until: heroTurnIn(hero, logic.PhaseTrickPlay, 1)},
		"rejected-move":         {until: heroTurnIn(hero, logic.PhaseTrickPlay, 1), after: refuseAnIllegalCard},
		"hand-over":             {until: handIsOver},
		"hand-over-not-on-turn": {hero: 2, until: handIsOver},
		"hand-over-moon-shot": {until: handIsOver, after: func(_ *game.Engine, m *model) {
			m.moonShooter = m.Base.Seats[1].ID
		}},
		"match-over": {setup: nearTheEnd, until: func(*game.State, *logic.State) bool { return false }},
		"match-ended-by-a-leaver": {until: heroTurnIn(hero, logic.PhaseTrickPlay, 0), after: func(e *game.Engine, m *model) {
			e.RemovePlayer(m.Base.Seats[3].ID)
			m.syncState()
		}},
		"leave-confirm": {until: heroTurnIn(hero, logic.PhaseTrickPlay, 0), keys: []string{"esc"}},
	}
	for state, gt := range states {
		g.Shoot(t, "hearts", state, func(theme *styles.Theme, width, height int) string {
			return gt.render(t, theme, width, height)
		})
	}
}

func refuseAnIllegalCard(e *game.Engine, m *model) {
	for i, c := range m.Base.Hand {
		var err error
		e.WithState(func(s *game.State) { err = s.Rules.ValidateAction(s, logic.ActionPlayCard{Card: c}) })
		if err != nil {
			m.Selected = i
			_, _ = m.Update(tuitest.Key("enter"))
			return
		}
	}
}
