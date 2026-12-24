package gametest

import (
	"log/slog"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
)

func StartTable(t *testing.T, rules game.Rules, players []*game.Player) *game.Engine {
	t.Helper()
	engine := game.NewEngine(rules, players, game.WithLogger(slog.New(slog.DiscardHandler)))
	if err := engine.Start(); err != nil {
		t.Fatalf("start the table: %v", err)
	}
	t.Cleanup(engine.Close)
	return engine
}

func PlayUntil(e *game.Engine, done func(s *game.State) bool) {
	for range 2000 {
		var id string
		var act game.Action
		e.WithState(func(s *game.State) {
			if s.Phase != game.Playing || done(s) {
				return
			}
			id, act = s.Players[s.CurrentTurn].ID, s.Rules.TimeoutAction(s)
		})
		if act == nil || e.SubmitAction(id, act) != nil {
			return
		}
	}
}

func CardsInPlay(state *game.State) int {
	total := pileSize(state.Deck) + pileSize(state.Discard)
	for _, p := range state.Players {
		total += len(p.Cards)
	}
	return total
}

func pileSize(p *deck.Pile) int {
	if p == nil {
		return 0
	}
	return p.Size()
}
