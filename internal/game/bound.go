package game

import (
	"time"

	"github.com/Pieczasz/tty-cards/internal/deck"
)

type BoundEngine struct {
	engine   *Engine
	playerID string
}

func Bind(engine *Engine, playerID string) *BoundEngine {
	if engine == nil {
		return nil
	}
	return &BoundEngine{engine: engine, playerID: playerID}
}

func (b *BoundEngine) PlayerID() string {
	if b == nil {
		return ""
	}
	return b.playerID
}

func (b *BoundEngine) Subscribe() (<-chan Event, error) {
	if b == nil {
		return nil, errNoGame
	}
	return b.engine.Subscribe()
}

func (b *BoundEngine) Unsubscribe(events <-chan Event) {
	if b == nil || events == nil {
		return
	}
	b.engine.Unsubscribe(events)
}

func (b *BoundEngine) Submit(action Action) error {
	if b == nil {
		return errNoGame
	}
	return b.engine.SubmitAction(b.playerID, action)
}

func (b *BoundEngine) Frame(fn func(*State)) (StateSnapshot, []deck.Card, time.Duration) {
	if b == nil {
		return StateSnapshot{}, nil, 0
	}
	return b.engine.Frame(b.playerID, fn)
}

func (b *BoundEngine) Standings() []Standing {
	if b == nil {
		return nil
	}
	return b.engine.Standings()
}
