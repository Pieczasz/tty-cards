// Package crazyeight is Crazy Eights for two to six players.
package crazyeight

import (
	"errors"
	"fmt"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/game/shed"
)

const (
	MinPlayers = 2
	MaxPlayers = 6
)

const dealCount = 7

type Rules struct{}

var (
	_ game.Rules              = (*Rules)(nil)
	_ game.PlayerLeaveHandler = (*Rules)(nil)
)

type ActionPlayCard struct {
	Card       deck.Card
	ChosenSuit deck.Suit
}

func (a ActionPlayCard) Name() string { return "crazyeight.PlayCard" }

type ActionDrawCard struct{}

func (a ActionDrawCard) Name() string { return "crazyeight.DrawCard" }

func (r *Rules) TimeoutAction(_ *game.State) game.Action {
	return ActionDrawCard{}
}

func (r *Rules) OnGameStart(state *game.State) error {
	if err := state.Deal(deck.Standard(), dealCount); err != nil {
		return fmt.Errorf("deal crazy eights: %w", err)
	}
	return openTable(state)
}

func openTable(state *game.State) error {
	extra := &State{CurrentSuit: deck.NoSuit}
	state.Extra = extra

	top, err := shed.OpenDiscard(state, canOpenDiscard)
	if err != nil {
		return fmt.Errorf("open the crazy eights discard pile: %w", err)
	}
	extra.CurrentSuit = top.Suit
	return nil
}

func canOpenDiscard(c deck.Card) bool {
	return !IsWild(c)
}

func (r *Rules) ValidateAction(state *game.State, action game.Action) error {
	extra := game.ExtraOf[State](state)

	switch action := action.(type) {
	case ActionPlayCard:
		//nolint:wrapcheck // player-facing prose; the engine already prefixes it
		return shed.ValidatePlay(state, action.Card, func(top deck.Card) error {
			return validatePlay(extra, action, top)
		})
	case ActionDrawCard:
		return nil
	}
	return game.ErrUnknownAction
}

func validatePlay(extra *State, action ActionPlayCard, top deck.Card) error {
	switch {
	case IsWild(action.Card):
		return validateChosenSuit(action.ChosenSuit)
	case action.Card.Suit == extra.CurrentSuit, action.Card.Rank == top.Rank:
		return nil
	}
	return errors.New("card doesn't match top discard")
}

func validateChosenSuit(suit deck.Suit) error {
	if !deck.IsSuit(suit) {
		return errors.New("must choose a suit when playing an eight")
	}
	return nil
}

func (r *Rules) ApplyAction(state *game.State, action game.Action) error {
	extra := game.ExtraOf[State](state)

	switch action := action.(type) {
	case ActionPlayCard:
		extra.PlayCard(state, action.Card)
		extra.CurrentSuit = action.suitInPlay()
	case ActionDrawCard:
		extra.DrawCards(state, state.Players[state.CurrentTurn], 1)
	default:
		return game.ErrUnknownAction
	}
	return nil
}

func (a ActionPlayCard) suitInPlay() deck.Suit {
	if IsWild(a.Card) {
		return a.ChosenSuit
	}
	return a.Card.Suit
}

func (r *Rules) CheckWinCondition(state *game.State) bool {
	return game.ExtraOf[State](state).HandEmptyOrAllPassed(state)
}

func (r *Rules) OnPlayerLeave(state *game.State, playerID string) {
	game.ExtraOf[State](state).Leave(state, playerID)
}

func (r *Rules) AfterPlayerRemoved(_ *game.State, _ int) (game.LeaveOutcome, error) {
	return game.LeaveSettled, nil
}

func (r *Rules) Standings(state *game.State) []game.Placement { return shed.Standings(state) }
