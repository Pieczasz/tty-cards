// Package ginrummy is the Gin Rummy table view.
package ginrummy

import (
	"maps"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	logic "github.com/Pieczasz/tty-cards/internal/game/ginrummy"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/views/gameview"
	"github.com/Pieczasz/tty-cards/internal/tui/views/gameview/finale"

	tea "charm.land/bubbletea/v2"
)

type tableState struct {
	handPhase        logic.Phase
	handNumber       int
	cumulativeScores map[string]int
	matchComplete    bool
	endedOnHandLimit bool
	lastHandResult   *logic.HandResult
}

type model struct {
	gameview.Session
	tableState
}

var flavour = finale.Suits(finale.Points, deck.Card{Rank: deck.King, Suit: deck.Diamonds})

func New(global router.GlobalContext, table *game.BoundEngine, slug string) tea.Model {
	m := &model{Session: gameview.NewSession(global, table, slug, flavour)}
	m.OnMatchEnd(func() map[string]int { return m.cumulativeScores })
	m.syncState()
	return m
}

func (m *model) syncState() {
	var t tableState
	m.Sync(func(state *game.State) { t = readTable(state) })
	m.tableState = t
	if m.handPhase == logic.PhaseHandOver {
		m.NoteResult(m.handNumber)
	}
}

func readTable(state *game.State) tableState {
	s, ok := state.Extra.(*logic.State)
	if !ok {
		return tableState{}
	}
	return tableState{
		handPhase:        s.Phase,
		handNumber:       s.HandNumber,
		cumulativeScores: maps.Clone(s.CumulativeScores),
		matchComplete:    s.MatchComplete,
		endedOnHandLimit: s.EndedOnHandLimit(),
		lastHandResult:   s.LastHandResult.Clone(),
	}
}
