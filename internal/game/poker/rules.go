// Package poker is No-Limit Texas Hold'em played as a match of HandsPerMatch hands,
// won by the biggest stack.
package poker

import (
	"errors"
	"fmt"
	"time"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
)

const (
	DefaultStack      uint = 1000
	DefaultSmallBlind uint = 25
	DefaultBigBlind   uint = 50
	HandsPerMatch          = 10
)

const (
	MinPlayers = 2
	MaxPlayers = 9
)

type Rules struct{}

var (
	_ game.Rules               = (*Rules)(nil)
	_ game.PlayerLeaveHandler  = (*Rules)(nil)
	_ game.TurnDurationHandler = (*Rules)(nil)
)

func (r *Rules) TimeoutAction(state *game.State) game.Action {
	extra := game.ExtraOf[State](state)
	if extra.HandComplete() {
		if extra.MatchComplete {
			return nil
		}
		return ActionNextHand{}
	}
	p := state.Players[state.CurrentTurn]
	if extra.ToCall(p.ID) == 0 {
		return ActionCheck{}
	}
	return ActionFold{}
}

func (r *Rules) TurnDuration(state *game.State) time.Duration {
	extra := game.ExtraOf[State](state)
	if !extra.HandComplete() || extra.MatchComplete {
		return 0
	}
	return game.NextHandTurnDuration
}

func (r *Rules) OnGameStart(state *game.State) error {
	nPlayers := len(state.Players)
	if nPlayers == 0 {
		return errors.New("cannot start a hand with no players")
	}
	if nPlayers > MaxPlayers {
		return fmt.Errorf("poker seats at most %d players, got %d", MaxPlayers, nPlayers)
	}

	extra := newMatch(state.Players)
	state.Extra = extra
	seatTheEnginePutOnTurn := state.CurrentTurn
	return beginHandOrFinish(state, extra, seatTheEnginePutOnTurn)
}

func newMatch(players []*game.Player) *State {
	extra := &State{
		SmallBlind: DefaultSmallBlind,
		BigBlind:   DefaultBigBlind,
		HandsTotal: HandsPerMatch,
		Table:      make([]deck.Card, 0, BoardSize),
		Seats:      make(map[string]*Seat, len(players)),
	}
	for _, p := range players {
		extra.Seats[p.ID] = &Seat{Chips: DefaultStack}
	}
	return extra
}

func (r *Rules) CheckWinCondition(state *game.State) bool {
	return game.ExtraOf[State](state).MatchComplete
}

func (r *Rules) Standings(state *game.State) []game.Standing {
	return rankPlayers(state, game.ExtraOf[State](state))
}

type ActionFold struct{}

func (a ActionFold) Name() string { return "poker.Fold" }

type ActionCheck struct{}

func (a ActionCheck) Name() string { return "poker.Check" }

type ActionCall struct{}

func (a ActionCall) Name() string { return "poker.Call" }

type ActionRaiseTo struct {
	Amount uint
}

func (a ActionRaiseTo) Name() string { return "poker.RaiseTo" }

type ActionAllIn struct{}

func (a ActionAllIn) Name() string { return "poker.AllIn" }

type ActionNextHand struct{}

func (a ActionNextHand) Name() string { return "poker.NextHand" }

func (r *Rules) ValidateAction(state *game.State, action game.Action) error {
	extra := game.ExtraOf[State](state)
	switch action.(type) {
	case ActionNextHand:
		//nolint:wrapcheck // player-facing prose; the engine already prefixes it
		return game.ValidateNextHand(extra.HandComplete(), extra.MatchComplete)
	case ActionFold, ActionCheck, ActionCall, ActionRaiseTo, ActionAllIn:
		if extra.HandComplete() {
			return game.ErrHandOver
		}
		return validateBet(state, extra, action)
	default:
		return game.ErrUnknownAction
	}
}

func validateBet(state *game.State, extra *State, action game.Action) error {
	p := state.Players[state.CurrentTurn]
	seat := extra.Seats[p.ID]
	if seat.Folded || seat.AllIn {
		return errors.New("player cannot act")
	}

	toCall := extra.ToCall(p.ID)

	switch action := action.(type) {
	case ActionFold:
		if toCall == 0 {
			return errors.New("cannot fold, checking is free")
		}
	case ActionCheck:
		if toCall > 0 {
			return errors.New("cannot check, must call or raise")
		}
	case ActionCall:
		if toCall == 0 {
			return errors.New("nothing to call")
		}
	case ActionRaiseTo:
		return validateRaiseTo(state, extra, p.ID, action.Amount)
	case ActionAllIn:
		return validateAllIn(extra, seat)
	}
	return nil
}

func (r *Rules) ApplyAction(state *game.State, action game.Action) error {
	extra := game.ExtraOf[State](state)
	if _, isNextHand := action.(ActionNextHand); isNextHand {
		return beginHandOrFinish(state, extra, nextFundedSeat(state, extra, extra.DealerIndex))
	}
	if err := applyBet(state, extra, action); err != nil {
		return err
	}
	return resolveAfterChange(state, extra, state.CurrentTurn)
}

func applyBet(state *game.State, extra *State, action game.Action) error {
	p := state.Players[state.CurrentTurn]
	seat := extra.Seats[p.ID]

	switch action := action.(type) {
	case ActionCheck:
	case ActionFold:
		seat.Folded = true
	case ActionCall:
		extra.commitTo(seat, extra.CurrentBet)
	case ActionRaiseTo:
		extra.commitTo(seat, action.Amount)
		applyBetIncrease(state, extra, p.ID, seat.Bet)
	case ActionAllIn:
		extra.commitTo(seat, seat.Bet+seat.Chips)
		applyBetIncrease(state, extra, p.ID, seat.Bet)
	default:
		return game.ErrUnknownAction
	}
	seat.Acted = true
	seat.LastBetLevel = extra.CurrentBet
	return nil
}
