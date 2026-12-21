// Package uno is Uno for two to ten players.
package uno

import (
	"errors"
	"fmt"
	"slices"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/game/shed"
)

const (
	MinPlayers = 2
	MaxPlayers = 10
)

const (
	dealCount           = 7
	drawTwoPenalty      = 2
	wildDrawFourPenalty = 4
	headsUpSeats        = 2
)

type Rules struct{}

var (
	_ game.Rules              = (*Rules)(nil)
	_ game.PlayerLeaveHandler = (*Rules)(nil)
)

type ActionPlayCard struct {
	Card       deck.Card
	ChosenSuit deck.Suit
}

func (a ActionPlayCard) Name() string { return "uno.PlayCard" }

type ActionDrawCard struct{}

func (a ActionDrawCard) Name() string { return "uno.DrawCard" }

func (r *Rules) TimeoutAction(_ *game.State) game.Action {
	return ActionDrawCard{}
}

func (r *Rules) OnGameStart(state *game.State) error {
	if err := state.Deal(initialDeck(), dealCount); err != nil {
		return fmt.Errorf("deal uno: %w", err)
	}
	return openTable(state)
}

func openTable(state *game.State) error {
	extra := &State{Direction: Clockwise}
	state.Extra = extra

	top, err := shed.OpenDiscard(state, canOpenDiscard)
	if err != nil {
		return fmt.Errorf("open the uno discard pile: %w", err)
	}
	extra.CurrentColor = top.Suit
	applyOpeningCard(state, extra, top)
	return nil
}

func canOpenDiscard(c deck.Card) bool {
	return !IsWild(c)
}

func applyOpeningCard(state *game.State, extra *State, card deck.Card) {
	firstToPlay := state.CurrentTurn
	switch {
	case card.Rank == DrawTwo:
		extra.DrawCards(state, state.Players[state.CurrentTurn], drawTwoPenalty)
		firstToPlay = seatAhead(state, extra, 1)
	case card.Rank == Skip, card.Rank == Reverse && isHeadsUp(state):
		firstToPlay = seatAhead(state, extra, 1)
	case card.Rank == Reverse:
		extra.Direction = Counterclockwise
	}
	state.SetTurn(firstToPlay)
}

func (r *Rules) ValidateAction(state *game.State, action game.Action) error {
	extra := game.ExtraOf[State](state)

	switch a := action.(type) {
	case ActionPlayCard:
		//nolint:wrapcheck // player-facing prose; the engine already prefixes it
		return shed.ValidatePlay(state, a.Card, func(top deck.Card) error {
			return validatePlay(state.Players[state.CurrentTurn].Cards, extra, a, top)
		})
	case ActionDrawCard:
		return nil
	}
	return game.ErrUnknownAction
}

func validatePlay(hand []deck.Card, extra *State, a ActionPlayCard, top deck.Card) error {
	switch {
	case IsWild(a.Card):
		return validateWild(hand, extra, a)
	case a.Card.Suit == extra.CurrentColor, a.Card.Rank == top.Rank:
		return nil
	}
	return errors.New("card doesn't match color, number, or symbol")
}

func validateWild(hand []deck.Card, extra *State, a ActionPlayCard) error {
	if !deck.IsSuit(a.ChosenSuit) {
		return errors.New("must choose a valid color")
	}
	if a.Card.Rank == WildDrawFour && hasColor(hand, extra.CurrentColor) {
		return errors.New("wild draw four needs a hand with no card of the current color")
	}
	return nil
}

func (r *Rules) ApplyAction(state *game.State, action game.Action) error {
	extra := game.ExtraOf[State](state)

	switch a := action.(type) {
	case ActionPlayCard:
		extra.PlayCard(state, a.Card)
		extra.CurrentColor = a.colorInPlay()
		applyCardEffect(state, extra, a.Card.Rank)
	case ActionDrawCard:
		extra.DrawCards(state, state.Players[state.CurrentTurn], 1)
		passTurn(state, extra)
	default:
		return game.ErrUnknownAction
	}
	return nil
}

func (a ActionPlayCard) colorInPlay() deck.Suit {
	if IsWild(a.Card) {
		return a.ChosenSuit
	}
	return a.Card.Suit
}

func applyCardEffect(state *game.State, extra *State, rank deck.Rank) {
	switch rank {
	case Skip:
		skipNextSeat(state, extra)
	case Reverse:
		applyReverse(state, extra)
	case DrawTwo:
		applyForcedDraw(state, extra, drawTwoPenalty)
	case WildDrawFour:
		applyForcedDraw(state, extra, wildDrawFourPenalty)
	default:
		passTurn(state, extra)
	}
}

func applyReverse(state *game.State, extra *State) {
	if isHeadsUp(state) {
		skipNextSeat(state, extra)
		return
	}
	extra.Direction = -extra.Direction
	passTurn(state, extra)
}

func applyForcedDraw(state *game.State, extra *State, penalty int) {
	victim := state.Players[seatAhead(state, extra, 1)]
	extra.DrawCards(state, victim, penalty)
	skipNextSeat(state, extra)
}

func passTurn(state *game.State, extra *State) {
	state.OverrideTurn(seatAhead(state, extra, 1))
}

func skipNextSeat(state *game.State, extra *State) {
	state.OverrideTurn(seatAhead(state, extra, 2))
}

// The engine's own advance only steps +1, so every action must override the turn from this to honour Direction.
func seatAhead(state *game.State, extra *State, steps int) int {
	return game.SeatAt(state.CurrentTurn+int(extra.Direction)*steps, len(state.Players))
}

func isHeadsUp(state *game.State) bool {
	return len(state.Players) == headsUpSeats
}

func (r *Rules) CheckWinCondition(state *game.State) bool {
	return game.ExtraOf[State](state).HandEmptyOrAllPassed(state)
}

func (r *Rules) OnPlayerLeave(state *game.State, playerID string) {
	extra := game.ExtraOf[State](state)
	extra.leaverWasOnTurn = isOnTurn(state, playerID)
	extra.Leave(state, playerID)
}

func isOnTurn(state *game.State, playerID string) bool {
	seat := slices.IndexFunc(state.Players, func(p *game.Player) bool { return p.ID == playerID })
	return seat == state.CurrentTurn
}

// The engine leaves the cursor on the leaver's old index, which is the clockwise neighbour: wrong on a reversed table.
func (r *Rules) AfterPlayerRemoved(state *game.State, removedIndex int) game.LeaveOutcome {
	extra := game.ExtraOf[State](state)
	leaverWasOnTurn := extra.leaverWasOnTurn
	extra.leaverWasOnTurn = false

	hasNeighbour := len(state.Players) > 1
	if leaverWasOnTurn && hasNeighbour && extra.Direction == Counterclockwise {
		seatBeforeLeaver := game.SeatAt(removedIndex-1, len(state.Players))
		state.SetTurn(seatBeforeLeaver)
	}
	return game.LeaveSettled
}

func (r *Rules) Standings(state *game.State) []game.Standing { return shed.Standings(state) }
