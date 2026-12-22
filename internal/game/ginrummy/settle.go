package ginrummy

import (
	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
)

func otherSeat(seat int) int { return 1 - seat }

func applyKnock(state *game.State, extra *State, discard deck.Card) {
	discardFromHand(state, discard)
	knocker := state.Players[state.CurrentTurn]
	defender := state.Players[otherSeat(state.CurrentTurn)]

	result := settleKnock(knocker, defender)
	state.Discard = deck.New(nil)
	extra.TakenUpcard = nil
	extra.CumulativeScores[result.Winner] += result.ScoreDelta
	logKnock(state, extra, result)
	closeHand(state, extra, result)
}

func logKnock(state *game.State, extra *State, result *HandResult) {
	state.Logger().Info("gin rummy knock",
		"hand", extra.HandNumber,
		"knocker", result.Knocker,
		"winner", result.Winner,
		"outcome", result.Outcome.String(),
		"knocker_deadwood", result.KnockerDeadwoodPoints,
		"opponent_deadwood", result.DefenderDeadwoodPoints,
		"laid_off", len(result.LaidOffCards),
		"delta", result.ScoreDelta)
}

func settleKnock(knocker, defender *game.Player) *HandResult {
	melds, deadwood, points := bestKnockerSplit(knocker.Cards, defender.Cards)
	result := &HandResult{
		Knocker:               knocker.ID,
		Defender:              defender.ID,
		KnockerMelds:          melds,
		KnockerDeadwood:       deadwood,
		KnockerDeadwoodPoints: points,
	}
	if points == 0 {
		result.scoreGin(defender.Cards)
		return result
	}
	result.layOff(defender.Cards)
	result.scoreKnockOrUndercut()
	return result
}

func (h *HandResult) scoreGin(defenderHand []deck.Card) {
	_, h.DefenderDeadwood, h.DefenderDeadwoodPoints = bestMeldSplit(defenderHand)
	h.Outcome = OutcomeGin
	h.Winner = h.Knocker
	h.ScoreDelta = h.DefenderDeadwoodPoints + ginBonus
}

func (h *HandResult) layOff(defenderHand []deck.Card) {
	deadwood, _ := bestDefenderSplit(defenderHand, h.KnockerMelds)
	h.DefenderDeadwood, h.LaidOffCards = applyLayoffs(deadwood, h.KnockerMelds)
	h.DefenderDeadwoodPoints = sumDeadwood(h.DefenderDeadwood)
}

func (h *HandResult) scoreKnockOrUndercut() {
	if h.DefenderDeadwoodPoints <= h.KnockerDeadwoodPoints {
		h.Outcome = OutcomeUndercut
		h.Winner = h.Defender
		h.ScoreDelta = h.KnockerDeadwoodPoints - h.DefenderDeadwoodPoints + undercutBonus
		return
	}
	h.Outcome = OutcomeKnock
	h.Winner = h.Knocker
	h.ScoreDelta = h.DefenderDeadwoodPoints - h.KnockerDeadwoodPoints
}

func closeHand(state *game.State, extra *State, result *HandResult) {
	extra.Phase = PhaseHandOver
	extra.LastHandResult = result

	if extra.targetReached() || extra.handLimitReached() {
		extra.MatchComplete = true
		return
	}
	extra.FirstActor = otherSeat(extra.FirstActor)
	state.SetTurn(extra.FirstActor)
}

func handHitTheWall(state *game.State, extra *State) (cause string, hit bool) {
	switch {
	case !stockHasCardsToDraw(state):
		return "stock exhausted", true
	case extra.TurnsThisHand >= maxHandTurns:
		return "turn limit", true
	default:
		return "", false
	}
}

func settleWall(state *game.State, extra *State, cause string) {
	state.Logger().Info("gin rummy hand walled",
		"hand", extra.HandNumber,
		"cause", cause,
		"turns", extra.TurnsThisHand,
		"stock", state.Deck.Size())

	closeHand(state, extra, &HandResult{Outcome: OutcomeWall, WallCause: cause})
}
