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

type table struct {
	phase            logic.Phase
	handNumber       int
	cumulativeScores map[string]int
	matchComplete    bool
	endedOnHandLimit bool
	lastHandResult   *logic.HandResult
	leavers          []leaver
}

type leaver struct{ id, name string }

type model struct {
	gameview.Session
	table
}

var flavour = finale.Suits(finale.Points, deck.Card{Rank: deck.King, Suit: deck.Diamonds})

func New(global router.GlobalContext, table *game.BoundEngine, slug string) tea.Model {
	m := &model{Session: gameview.NewSession(global, table, slug, flavour)}
	m.OnMatchEnd(func() map[string]int { return m.cumulativeScores })
	m.syncState()
	return m
}

func (m *model) syncState() {
	var t table
	m.Sync(func(state *game.State) { t = readTable(state) })
	m.table = t
}

func readTable(state *game.State) table {
	t := table{leavers: make([]leaver, 0, len(state.LeftPlayers))}
	for _, p := range state.LeftPlayers {
		t.leavers = append(t.leavers, leaver{id: p.ID, name: p.Name})
	}
	s, ok := state.Extra.(*logic.State)
	if !ok {
		return t
	}
	t.phase = s.Phase
	t.handNumber = s.HandNumber
	t.cumulativeScores = maps.Clone(s.CumulativeScores)
	t.matchComplete = s.MatchComplete
	t.endedOnHandLimit = s.EndedOnHandLimit()
	t.lastHandResult = s.LastHandResult.Clone()
	return t
}

func (m *model) leaverNames() []string {
	names := make([]string, 0, len(m.leavers))
	for _, l := range m.leavers {
		names = append(names, l.name)
	}
	return names
}
