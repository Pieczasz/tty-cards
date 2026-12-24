// Package hearts is four-handed Hearts played to 100 points.
package hearts

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
)

const (
	MinPlayers = playerCount
	MaxPlayers = playerCount
)

type Rules struct{}

var (
	_ game.Rules               = (*Rules)(nil)
	_ game.PlayerLeaveHandler  = (*Rules)(nil)
	_ game.TurnDurationHandler = (*Rules)(nil)
)

type ActionPassCards struct {
	Cards []deck.Card
}

func (a ActionPassCards) Name() string { return "hearts.PassCards" }

type ActionPlayCard struct {
	Card deck.Card
}

func (a ActionPlayCard) Name() string { return "hearts.PlayCard" }

type ActionNextHand struct{}

func (a ActionNextHand) Name() string { return "hearts.NextHand" }

func (r *Rules) OnGameStart(state *game.State) error {
	n := len(state.Players)
	if n != playerCount {
		return fmt.Errorf("hearts requires exactly %d players, got %d", playerCount, n)
	}
	extra := &State{
		CumulativeScores: make(map[string]int, n),
		TargetScore:      targetScore,
	}
	for _, p := range state.Players {
		extra.CumulativeScores[p.ID] = 0
	}
	state.Extra = extra
	return beginHand(state, extra, state.CurrentTurn)
}

func beginHand(state *game.State, extra *State, dealer int) error {
	extra.startHand(dealer)
	if err := state.Deal(deck.Standard(), cardsPerHand); err != nil {
		return fmt.Errorf("deal hearts: %w", err)
	}
	sortHands(state.Players)

	if extra.PassDirection == PassNone {
		beginTrickPlay(state, extra)
		return nil
	}
	extra.Phase = PhasePassing
	extra.PendingPasses = make(map[string][]deck.Card, playerCount)
	state.SetTurn(dealer)
	return nil
}

func beginTrickPlay(state *game.State, extra *State) {
	extra.Phase = PhaseTrickPlay
	extra.PendingPasses = nil
	state.SetTurn(findTwoOfClubs(state))
}

var (
	errCardNotHeld        = errors.New("you don't have that card")
	errMustPass           = errors.New("must pass cards during passing phase")
	errAlreadyPassed      = errors.New("you already passed this hand")
	errDuplicatePass      = errors.New("duplicate card in pass")
	errMustPlay           = errors.New("must play a card during trick play")
	errMustLeadTwoOfClubs = errors.New("must lead the 2 of clubs on trick 1")
	errHeartsNotBroken    = errors.New("hearts have not been broken yet")
	errMustFollowSuit     = errors.New("must follow suit")
	errPointsOnFirstTrick = errors.New("cannot play a point card on trick 1")
)

func (r *Rules) ValidateAction(state *game.State, action game.Action) error {
	extra := game.ExtraOf[State](state)

	switch action.(type) {
	case ActionNextHand:
		//nolint:wrapcheck // player-facing prose; the engine already prefixes it
		return game.ValidateNextHand(extra.HandComplete(), extra.MatchComplete)
	case ActionPassCards, ActionPlayCard:
	default:
		return game.ErrUnknownAction
	}

	hero := state.Players[state.CurrentTurn]
	switch extra.Phase {
	case PhasePassing:
		return validatePass(extra, hero, action)
	case PhaseTrickPlay:
		return validatePlay(extra, hero, action)
	case PhaseHandOver:
	}
	return game.ErrHandOver
}

func validatePass(extra *State, hero *game.Player, action game.Action) error {
	pass, ok := action.(ActionPassCards)
	if !ok {
		return errMustPass
	}
	if len(pass.Cards) != CardsToPass {
		return fmt.Errorf("must pass exactly %d cards", CardsToPass)
	}
	if extra.passed(hero.ID) {
		return errAlreadyPassed
	}
	return validateDistinctCardsFrom(hero.Cards, pass.Cards)
}

func validateDistinctCardsFrom(hand, cards []deck.Card) error {
	for i, card := range cards {
		if slices.Contains(cards[:i], card) {
			return errDuplicatePass
		}
		if !slices.Contains(hand, card) {
			return errCardNotHeld
		}
	}
	return nil
}

func validatePlay(extra *State, hero *game.Player, action game.Action) error {
	play, ok := action.(ActionPlayCard)
	if !ok {
		return errMustPlay
	}
	return validatePlayCard(extra, hero.Cards, play.Card)
}

func validatePlayCard(extra *State, hand []deck.Card, card deck.Card) error {
	if !slices.Contains(hand, card) {
		return errCardNotHeld
	}
	if extra.leadingTrick() {
		return validateLead(extra, hand, card)
	}
	return validateFollow(extra, hand, card)
}

func validateLead(extra *State, hand []deck.Card, card deck.Card) error {
	switch {
	case extra.onFirstTrick() && card != twoOfClubs:
		return errMustLeadTwoOfClubs
	case card.Suit == deck.Hearts && !extra.HeartsBroken && !onlyHearts(hand):
		return errHeartsNotBroken
	default:
		return nil
	}
}

func validateFollow(extra *State, hand []deck.Card, card deck.Card) error {
	switch {
	case card.Suit != extra.LedSuit && handHasSuit(hand, extra.LedSuit):
		return errMustFollowSuit
	case extra.onFirstTrick() && isPenaltyCard(card) && hasNonPenaltyCard(hand):
		return errPointsOnFirstTrick
	default:
		return nil
	}
}

func (r *Rules) ApplyAction(state *game.State, action game.Action) error {
	extra := game.ExtraOf[State](state)
	switch action := action.(type) {
	case ActionPassCards:
		applyPass(state, extra, action.Cards)
	case ActionPlayCard:
		applyPlay(state, extra, action.Card)
	case ActionNextHand:
		return beginHand(state, extra, state.CurrentTurn)
	default:
		return game.ErrUnknownAction
	}
	return nil
}

func applyPass(state *game.State, extra *State, cards []deck.Card) {
	hero := state.Players[state.CurrentTurn]
	hero.Cards = deck.RemoveEach(hero.Cards, cards)
	// Cloned so a caller that keeps its slice cannot rewrite the cards another seat is about to receive.
	extra.PendingPasses[hero.ID] = slices.Clone(cards)

	if len(extra.PendingPasses) < len(state.Players) {
		state.OverrideTurn(nextUnpassedSeat(state, extra, state.CurrentTurn))
		return
	}
	deliverPasses(state, extra)
	beginTrickPlay(state, extra)
}

func applyPlay(state *game.State, extra *State, card deck.Card) {
	hero := state.Players[state.CurrentTurn]
	extra.sweepWonTrick()
	hero.Cards = deck.RemoveOne(hero.Cards, card)
	if len(extra.TrickCards) == 0 {
		extra.LedSuit = card.Suit
		extra.TrickLeader = state.CurrentTurn
	}
	extra.TrickCards[hero.ID] = card
	if card.Suit == deck.Hearts {
		extra.HeartsBroken = true
	}
	if len(extra.TrickCards) == len(state.Players) {
		closeTrick(state, extra)
	}
}

func closeTrick(state *game.State, extra *State) {
	winnerSeat := trickWinner(state, extra)
	winnerID := state.Players[winnerSeat].ID
	extra.HandPoints[winnerID] += trickPoints(extra.TrickCards)
	extra.LastTrickWinner = winnerID
	extra.TricksPlayed++
	extra.TrickComplete = true

	if extra.TricksPlayed < cardsPerHand {
		state.SetTurn(winnerSeat)
		return
	}
	closeHand(state, extra)
}

func closeHand(state *game.State, extra *State) {
	scoreHand(state, extra)
	extra.Phase = PhaseHandOver

	if game.AnyScoreAtLeast(extra.CumulativeScores, extra.TargetScore) {
		extra.MatchComplete = true
		return
	}
	nextDealer := game.SeatAt(extra.DealerIndex+1, len(state.Players))
	state.SetTurn(nextDealer)
}

func (r *Rules) CheckWinCondition(state *game.State) bool {
	return game.ExtraOf[State](state).MatchComplete
}

func (r *Rules) Standings(state *game.State) []game.Placement {
	extra := game.ExtraOf[State](state)
	return game.RankByLowestScore(state, func(p *game.Player) int { return standingScore(extra, p) })
}

func standingScore(extra *State, p *game.Player) int {
	if extra.HandComplete() {
		return extra.CumulativeScores[p.ID]
	}
	return extra.CumulativeScores[p.ID] + extra.HandPoints[p.ID]
}

func (r *Rules) TimeoutAction(state *game.State) game.Action {
	extra := game.ExtraOf[State](state)
	hero := state.Players[state.CurrentTurn]
	switch extra.Phase {
	case PhasePassing:
		return ActionPassCards{Cards: threeMostDangerous(hero.Cards)}
	case PhaseTrickPlay:
		if card, ok := firstLegalCard(extra, hero); ok {
			return ActionPlayCard{Card: card}
		}
	case PhaseHandOver:
		if !extra.MatchComplete {
			return ActionNextHand{}
		}
	}
	return nil
}

func (r *Rules) TurnDuration(state *game.State) time.Duration {
	switch game.ExtraOf[State](state).Phase {
	case PhasePassing:
		return passTurnDuration
	case PhaseHandOver:
		return game.NextHandTurnDuration
	case PhaseTrickPlay:
	}
	const engineDefault = 0
	return engineDefault
}

func (r *Rules) OnPlayerLeave(state *game.State, _ string) {
	game.ExtraOf[State](state).MatchComplete = true
}

func (r *Rules) AfterPlayerRemoved(_ *game.State, _ int) (game.LeaveOutcome, error) {
	return game.LeaveInterruptsMatch, nil
}
