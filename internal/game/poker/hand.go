package poker

import (
	"errors"
	"slices"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
)

const (
	HoleCards = 2
	BoardSize = flopCards + 1 + 1

	flopCards    = 3
	burnsPerHand = 3
	deckSize     = 52
	headsUpSeats = 2
)

// Stops compiling if a full table could run one deck dry mid-hand.
const _ = uint(deckSize - MaxPlayers*HoleCards - burnsPerHand - BoardSize)

var (
	errChipsInPot  = errors.New("poker hand finished with chips still in the pot")
	errChipsBroken = errors.New("poker chip conservation broken")
)

func beginHandOrFinish(state *game.State, extra *State, dealer int) error {
	if err := beginHand(state, extra, dealer); err != nil {
		return err
	}
	if extra.HandComplete() {
		return finishHand(state, extra)
	}
	return nil
}

func beginHand(state *game.State, extra *State, dealer int) error {
	openNextHand(state, extra)
	if err := dealHoleCards(state, extra); err != nil {
		return err
	}
	postBlinds(state, extra, dealer)
	if bettingRoundComplete(state, extra) {
		return settleAndAdvance(state, extra)
	}
	state.SetTurn(firstToActPreflop(state, extra))
	return nil
}

func openNextHand(state *game.State, extra *State) {
	resetForHand(extra)
	for _, leaver := range state.LeftPlayers {
		extra.Seats[leaver.ID].Folded = true
	}
	extra.HandNumber++
	extra.handStartChips = chipsInPlay(extra)
	state.Deck = deck.New(deck.Standard())
	state.Deck.Shuffle()
}

func resetForHand(extra *State) {
	for _, seat := range extra.Seats {
		seat.resetForHand()
	}
	extra.Table = extra.Table[:0]
	extra.Pots = nil
	extra.PotWinners = nil
	extra.Winners = nil
	extra.Pool = 0
	extra.CurrentBet = 0
	extra.MinRaise = extra.BigBlind
	extra.Phase = PhasePreFlop
	extra.ReachedShowdown = false
}

func dealHoleCards(state *game.State, extra *State) error {
	funded := 0
	for _, p := range state.Players {
		seat := extra.Seats[p.ID]
		if !seat.funded() {
			sitOut(p, seat)
			continue
		}
		cards, ok := state.Deck.DrawN(HoleCards)
		if !ok {
			state.Logger().Error("poker deck empty dealing hole cards",
				"hand", extra.HandNumber, "player", p.ID, "dealt", funded)
			return errors.New("not enough cards to deal")
		}
		p.Cards = cards
		funded++
	}
	if funded < MinPlayers {
		state.Logger().Error("poker cannot deal a hand", "hand", extra.HandNumber, "funded", funded)
		return errors.New("not enough funded players to deal a hand")
	}
	return nil
}

func sitOut(p *game.Player, seat *Seat) {
	p.Cards = nil
	seat.Folded = true
	seat.Acted = true
}

func postBlinds(state *game.State, extra *State, dealer int) {
	seatButtonAndBlinds(state, extra, dealer)
	extra.commitTo(extra.Seats[state.Players[extra.SBIndex].ID], extra.SmallBlind)
	extra.commitTo(extra.Seats[state.Players[extra.BBIndex].ID], extra.BigBlind)
	extra.CurrentBet = extra.BigBlind
}

func seatButtonAndBlinds(state *game.State, extra *State, dealer int) {
	extra.DealerIndex = dealer
	extra.SBIndex = nextFundedSeat(state, extra, dealer)
	if len(fundedPlayers(state, extra)) == headsUpSeats {
		extra.SBIndex = dealer
	}
	extra.BBIndex = nextFundedSeat(state, extra, extra.SBIndex)
	extra.dealt = buttonAndBlinds{
		dealer:     state.Players[extra.DealerIndex].ID,
		smallBlind: state.Players[extra.SBIndex].ID,
		bigBlind:   state.Players[extra.BBIndex].ID,
	}
}

func firstToActPreflop(state *game.State, extra *State) int {
	buttonPostedTheSmallBlind := extra.SBIndex == extra.DealerIndex
	if buttonPostedTheSmallBlind && extra.Seats[state.Players[extra.DealerIndex].ID].canAct() {
		return extra.DealerIndex
	}
	return nextToAct(state, extra, extra.BBIndex)
}

func recordBustouts(state *game.State, extra *State) {
	for _, p := range slices.Concat(state.Players, state.LeftPlayers) {
		if seat := extra.Seats[p.ID]; !seat.funded() && seat.BustedAtHand == 0 {
			seat.BustedAtHand = extra.HandNumber
		}
	}
}

func fundedPlayers(state *game.State, extra *State) []*game.Player {
	return seatedWhere(state, extra, (*Seat).funded)
}

func nextFundedSeat(state *game.State, extra *State, from int) int {
	return nextSeatWhere(state, extra, from, (*Seat).funded)
}

func finishHand(state *game.State, extra *State) error {
	extra.Phase = PhaseShowdown
	if err := checkChipConservation(state, extra); err != nil {
		return err
	}
	recordBustouts(state, extra)
	if extra.HandNumber >= extra.HandsTotal || len(fundedPlayers(state, extra)) < MinPlayers {
		extra.MatchComplete = true
		return nil
	}
	state.SetTurn(nextFundedSeat(state, extra, extra.DealerIndex))
	return nil
}

func checkChipConservation(state *game.State, extra *State) error {
	if extra.Pool != 0 {
		state.Logger().Error("poker hand finished with chips still in the pot",
			"hand", extra.HandNumber,
			"phase", extra.Phase.String(),
			"pool", extra.Pool,
		)
		return errChipsInPot
	}
	total := chipsInPlay(extra)
	if total == extra.handStartChips {
		return nil
	}
	state.Logger().Error("poker chip conservation broken",
		"hand", extra.HandNumber,
		"phase", extra.Phase.String(),
		"delta", int64(total)-int64(extra.handStartChips), //nolint:gosec // G115: chip totals are far below 2^63
	)
	return errChipsBroken
}
