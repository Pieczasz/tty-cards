package poker

import (
	"fmt"

	"github.com/Pieczasz/tty-cards/internal/game"
)

func dealNextStreets(state *game.State, extra *State) error {
	extra.closeBettingRound()
	for {
		dealt, err := advanceStreet(state, extra)
		if err != nil {
			return err
		}
		if !dealt {
			runShowdown(state, extra)
			return nil
		}
		if len(playersAbleToAct(state, extra)) >= MinPlayers {
			return nil
		}
	}
}

func (s *State) closeBettingRound() {
	for _, seat := range s.Seats {
		seat.Bet = 0
		seat.Acted = false
		seat.LastBetLevel = 0
	}
	s.CurrentBet = 0
	s.MinRaise = s.BigBlind
}

func advanceStreet(state *game.State, extra *State) (dealt bool, err error) {
	var next Phase
	var cards int
	switch extra.Phase {
	case PhasePreFlop:
		next, cards = PhaseFlop, flopCards
	case PhaseFlop:
		next, cards = PhaseTurn, 1
	case PhaseTurn:
		next, cards = PhaseRiver, 1
	case PhaseUnknown, PhaseRiver, PhaseShowdown:
		return false, nil
	}
	if err := dealCommunity(state, extra, cards); err != nil {
		return false, err
	}
	extra.Phase = next
	return true, nil
}

func dealCommunity(state *game.State, extra *State, n int) error {
	if _, ok := state.Deck.Draw(); !ok {
		return fmt.Errorf("hand %d, %s: deck empty during burn", extra.HandNumber, extra.Phase)
	}
	for range n {
		c, ok := state.Deck.Draw()
		if !ok {
			return fmt.Errorf("hand %d, %s: deck empty during community deal", extra.HandNumber, extra.Phase)
		}
		extra.Table = append(extra.Table, c)
	}
	return nil
}
