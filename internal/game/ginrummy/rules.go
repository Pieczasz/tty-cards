// Package ginrummy is two-handed Gin Rummy played to 100 points over at most 50 hands.
package ginrummy

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
)

const (
	MinPlayers = 2
	MaxPlayers = 2
)

type Rules struct{}

var (
	_ game.Rules               = (*Rules)(nil)
	_ game.TurnDurationHandler = (*Rules)(nil)
)

type ActionDrawStock struct{}

func (a ActionDrawStock) Name() string { return "ginrummy.DrawStock" }

type ActionDrawDiscard struct{}

func (a ActionDrawDiscard) Name() string { return "ginrummy.DrawDiscard" }

type ActionDiscard struct {
	Card deck.Card
}

func (a ActionDiscard) Name() string { return "ginrummy.Discard" }

type ActionKnock struct {
	Discard deck.Card
}

func (a ActionKnock) Name() string { return "ginrummy.Knock" }

type ActionNextHand struct{}

func (a ActionNextHand) Name() string { return "ginrummy.NextHand" }

func (r *Rules) OnGameStart(state *game.State) error {
	if len(state.Players) != MaxPlayers {
		return fmt.Errorf("gin rummy requires exactly %d players, got %d", MaxPlayers, len(state.Players))
	}
	extra := &State{
		FirstActor:       state.CurrentTurn,
		CumulativeScores: make(map[string]int, len(state.Players)),
	}
	for _, p := range state.Players {
		extra.CumulativeScores[p.ID] = 0
	}
	state.Extra = extra
	return beginHand(state, extra)
}

func beginHand(state *game.State, extra *State) error {
	extra.HandNumber++
	extra.LastHandResult = nil
	extra.Phase = PhaseAwaitingDraw
	extra.TakenUpcard = nil
	extra.TurnsThisHand = 0

	if err := state.Deal(deck.Standard(), dealCount); err != nil {
		return fmt.Errorf("deal gin rummy: %w", err)
	}
	for _, p := range state.Players {
		sortHand(p.Cards)
	}
	upcard, _ := state.Deck.Draw()
	state.Discard = deck.New([]deck.Card{upcard})
	state.SetTurn(extra.FirstActor)
	return nil
}

var (
	errDrawFirst       = errors.New("must draw first")
	errDiscardFirst    = errors.New("must discard first")
	errPileEmpty       = errors.New("draw failed: the pile came up empty")
	errStockAtTheWall  = errors.New("stock is at the wall")
	errNoUpcard        = errors.New("discard pile is empty")
	errCardNotHeld     = errors.New("you don't have that card")
	errUpcardJustTaken = errors.New("cannot discard the card you just took from the discard pile")
)

func (r *Rules) ValidateAction(state *game.State, action game.Action) error {
	extra := game.ExtraOf[State](state)
	switch action.(type) {
	case ActionNextHand:
		//nolint:wrapcheck // player-facing prose; the engine already prefixes it
		return game.ValidateNextHand(extra.HandComplete(), extra.MatchComplete)
	case ActionDrawStock, ActionDrawDiscard, ActionDiscard, ActionKnock:
		if extra.HandComplete() {
			return game.ErrHandOver
		}
		return validateMove(state, extra, action)
	default:
		return game.ErrUnknownAction
	}
}

func validateMove(state *game.State, extra *State, action game.Action) error {
	hand := state.Players[state.CurrentTurn].Cards
	switch action := action.(type) {
	case ActionDrawStock:
		return validateDraw(extra, stockHasCardsToDraw(state), errStockAtTheWall)
	case ActionDrawDiscard:
		return validateDraw(extra, hasUpcard(state), errNoUpcard)
	case ActionDiscard:
		return validateDiscard(extra, hand, action.Card)
	case ActionKnock:
		return validateKnock(extra, hand, action.Discard)
	default:
		return game.ErrUnknownAction
	}
}

func validateDraw(extra *State, pileHasCard bool, errNoCard error) error {
	if extra.Phase != PhaseAwaitingDraw {
		return errDiscardFirst
	}
	if !pileHasCard {
		return errNoCard
	}
	return nil
}

func stockHasCardsToDraw(state *game.State) bool {
	return state.Deck.Size() > wallStockSize
}

func hasUpcard(state *game.State) bool {
	_, ok := state.Discard.Peek()
	return ok
}

func validateDiscard(extra *State, hand []deck.Card, card deck.Card) error {
	if extra.Phase != PhaseAwaitingDiscard {
		return errDrawFirst
	}
	if !slices.Contains(hand, card) {
		return errCardNotHeld
	}
	if !mayDiscard(card, extra.TakenUpcard) {
		return errUpcardJustTaken
	}
	return nil
}

func validateKnock(extra *State, hand []deck.Card, discard deck.Card) error {
	if err := validateDiscard(extra, hand, discard); err != nil {
		return err
	}
	if deadwood := Deadwood(deck.RemoveOne(hand, discard)); deadwood > knockThreshold {
		return fmt.Errorf("deadwood %d exceeds limit %d", deadwood, knockThreshold)
	}
	return nil
}

func mayDiscard(card deck.Card, takenUpcard *deck.Card) bool {
	return takenUpcard == nil || card != *takenUpcard
}

func (r *Rules) ApplyAction(state *game.State, action game.Action) error {
	extra := game.ExtraOf[State](state)
	switch action := action.(type) {
	case ActionDrawStock:
		_, err := drawFrom(state.Deck, state, extra)
		return err
	case ActionDrawDiscard:
		return drawUpcard(state, extra)
	case ActionDiscard:
		applyDiscard(state, extra, action.Card)
	case ActionKnock:
		applyKnock(state, extra, action.Discard)
	case ActionNextHand:
		return beginHand(state, extra)
	default:
		return game.ErrUnknownAction
	}
	return nil
}

func drawFrom(pile *deck.Pile, state *game.State, extra *State) (deck.Card, error) {
	drawn, ok := pile.Draw()
	if !ok {
		return deck.Card{}, errPileEmpty
	}
	hero := state.Players[state.CurrentTurn]
	hero.Cards = append(hero.Cards, drawn)
	extra.TakenUpcard = nil
	extra.Phase = PhaseAwaitingDiscard
	state.ContinueTurn()
	return drawn, nil
}

func drawUpcard(state *game.State, extra *State) error {
	upcard, err := drawFrom(state.Discard, state, extra)
	if err != nil {
		return err
	}
	extra.TakenUpcard = &upcard
	return nil
}

func applyDiscard(state *game.State, extra *State, card deck.Card) {
	discardFromHand(state, card)
	state.Discard.Add(card)
	extra.TakenUpcard = nil
	extra.TurnsThisHand++
	extra.Phase = PhaseAwaitingDraw
	if cause, hit := handHitTheWall(state, extra); hit {
		settleWall(state, extra, cause)
	}
}

func discardFromHand(state *game.State, card deck.Card) {
	hero := state.Players[state.CurrentTurn]
	hero.Cards = deck.RemoveOne(hero.Cards, card)
	sortHand(hero.Cards)
}

func (r *Rules) CheckWinCondition(state *game.State) bool {
	return game.ExtraOf[State](state).MatchComplete
}

func (r *Rules) Standings(state *game.State) []game.Placement {
	extra := game.ExtraOf[State](state)
	highestScoreFirst := func(p *game.Player) int { return -extra.CumulativeScores[p.ID] }
	return game.RankByLowestScore(state, highestScoreFirst)
}

func (r *Rules) TurnDuration(state *game.State) time.Duration {
	if game.ExtraOf[State](state).HandComplete() {
		return game.NextHandTurnDuration
	}
	const engineDefault = 0
	return engineDefault
}
