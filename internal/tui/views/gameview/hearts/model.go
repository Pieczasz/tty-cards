// Package hearts is the Hearts table view.
package hearts

import (
	"maps"
	"slices"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	logic "github.com/Pieczasz/tty-cards/internal/game/hearts"
	"github.com/Pieczasz/tty-cards/internal/tui/router"
	"github.com/Pieczasz/tty-cards/internal/tui/views/gameview"
	"github.com/Pieczasz/tty-cards/internal/tui/views/gameview/finale"

	tea "charm.land/bubbletea/v2"
)

type table struct {
	phase            logic.Phase
	heartsBroken     bool
	trickCards       map[string]deck.Card
	trickTaker       string
	chargedPoints    map[string]int
	moonShooter      string
	cumulativeScores map[string]int
	handNumber       int
	passDirection    logic.PassDirection
	matchComplete    bool
	leaverNames      []string
}

type model struct {
	gameview.Session
	table

	passSelected map[deck.Card]struct{}
}

var flavour = finale.Suits(finale.Points, deck.Card{Rank: deck.Ace, Suit: deck.Hearts})

func New(global router.GlobalContext, table *game.BoundEngine, slug string) tea.Model {
	m := &model{
		Session:      gameview.NewSession(global, table, slug, flavour),
		passSelected: map[deck.Card]struct{}{},
	}
	m.OnMatchEnd(func() map[string]int { return m.cumulativeScores })
	m.syncState()
	return m
}

func (m *model) syncState() {
	var t table
	m.Sync(func(state *game.State) { t = readTable(state) })
	m.table = t
	m.prunePassSelection()
}

func readTable(state *game.State) table {
	t := table{leaverNames: make([]string, 0, len(state.LeftPlayers))}
	for _, p := range state.LeftPlayers {
		t.leaverNames = append(t.leaverNames, p.Name)
	}
	s, ok := state.Extra.(*logic.State)
	if !ok {
		return t
	}
	t.phase = s.Phase
	t.heartsBroken = s.HeartsBroken
	t.trickCards = maps.Clone(s.TrickCards)
	t.trickTaker = s.TrickTaker()
	t.chargedPoints = s.ChargedPoints()
	t.moonShooter = s.MoonShooter
	t.cumulativeScores = maps.Clone(s.CumulativeScores)
	t.handNumber = s.HandNumber
	t.passDirection = s.PassDirection
	t.matchComplete = s.MatchComplete
	return t
}

func (m *model) prunePassSelection() {
	if m.phase != logic.PhasePassing {
		m.clearPassSelection()
		return
	}
	maps.DeleteFunc(m.passSelected, func(c deck.Card, _ struct{}) bool {
		return !slices.Contains(m.Base.Hand, c)
	})
}

func (m *model) clearPassSelection() {
	m.passSelected = map[deck.Card]struct{}{}
}

func (m *model) passSelectedIndexes() map[int]struct{} {
	indexes := make(map[int]struct{}, len(m.passSelected))
	for i, c := range m.Base.Hand {
		if _, ok := m.passSelected[c]; ok {
			indexes[i] = struct{}{}
		}
	}
	return indexes
}
