package ginrummy

import (
	"cmp"
	"slices"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
)

func (r *Rules) TimeoutAction(state *game.State) game.Action {
	extra := game.ExtraOf[State](state)
	switch extra.Phase {
	case PhaseAwaitingDraw:
		return autoDraw(state)
	case PhaseAwaitingDiscard:
		return autoKnockOrDiscard(state.Players[state.CurrentTurn].Cards, extra.TakenUpcard)
	case PhaseHandOver:
		if !extra.MatchComplete {
			return ActionNextHand{}
		}
	}
	return nil
}

func autoDraw(state *game.State) game.Action {
	switch {
	case stockHasCardsToDraw(state):
		return ActionDrawStock{}
	case hasUpcard(state):
		return ActionDrawDiscard{}
	default:
		return nil
	}
}

func autoKnockOrDiscard(hand []deck.Card, takenUpcard *deck.Card) game.Action {
	if card, ok := ginDiscard(hand, takenUpcard); ok {
		return ActionKnock{Discard: card}
	}
	if card, ok := autoDiscard(hand, takenUpcard); ok {
		return ActionDiscard{Card: card}
	}
	return nil
}

func ginDiscard(hand []deck.Card, takenUpcard *deck.Card) (deck.Card, bool) {
	for _, card := range hand {
		if mayDiscard(card, takenUpcard) && Deadwood(deck.RemoveOne(hand, card)) == 0 {
			return card, true
		}
	}
	return deck.Card{}, false
}

func autoDiscard(hand []deck.Card, takenUpcard *deck.Card) (deck.Card, bool) {
	discardable := func(card deck.Card) bool { return mayDiscard(card, takenUpcard) }

	_, deadwood, _ := bestMeldSplit(hand)
	if shed := slices.DeleteFunc(deadwood, func(card deck.Card) bool { return !discardable(card) }); len(shed) > 0 {
		return slices.MaxFunc(shed, byDeadwoodPoints), true
	}
	if meldBreaker := slices.IndexFunc(hand, discardable); meldBreaker >= 0 {
		return hand[meldBreaker], true
	}
	return deck.Card{}, false
}

func byDeadwoodPoints(a, b deck.Card) int {
	return cmp.Compare(deadwoodPoints(a), deadwoodPoints(b))
}
