package poker

import (
	"errors"
	"fmt"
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

func beginHand(state *game.State, extra *State, dealer int) error {
	openNextHand(state, extra)
	if err := dealHoleCards(state, extra); err != nil {
		return err
	}
	bigBlind := postBlinds(state, extra, dealer)
	return continueHand(state, extra, bigBlind)
}

func openNextHand(state *game.State, extra *State) {
	extra.resetForHand()
	for _, leaver := range state.LeftPlayers {
		extra.Seats[leaver.ID].Folded = true
	}
	extra.HandNumber++
	extra.handStartChips = extra.chipsInPlay()
	state.Deck = deck.New(deck.Standard())
	state.Deck.Shuffle()
}

func (s *State) resetForHand() {
	for _, seat := range s.Seats {
		seat.resetForHand()
	}
	s.Table = s.Table[:0]
	s.Pots = nil
	s.PotWinners = nil
	s.Winners = nil
	s.Pool = 0
	s.CurrentBet = 0
	s.MinRaise = s.BigBlind
	s.Phase = PhasePreFlop
	s.ReachedShowdown = false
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
			return fmt.Errorf("hand %d: deck empty after dealing %d seats", extra.HandNumber, funded)
		}
		p.Cards = cards
		funded++
	}
	if funded < MinPlayers {
		return fmt.Errorf("hand %d: not enough funded players to deal: %d", extra.HandNumber, funded)
	}
	return nil
}

func sitOut(p *game.Player, seat *Seat) {
	p.Cards = nil
	seat.Folded = true
	seat.Acted = true
}

func postBlinds(state *game.State, extra *State, dealer int) (bigBlind int) {
	smallBlind := nextFundedSeat(state, extra, dealer)
	if len(fundedPlayers(state, extra)) == headsUpSeats {
		smallBlind = dealer
	}
	bigBlind = nextFundedSeat(state, extra, smallBlind)

	extra.DealerIndex = dealer
	extra.dealt = buttonAndBlinds{
		dealer:     state.Players[dealer].ID,
		smallBlind: state.Players[smallBlind].ID,
		bigBlind:   state.Players[bigBlind].ID,
	}
	extra.commitTo(extra.Seats[extra.dealt.smallBlind], extra.SmallBlind)
	extra.commitTo(extra.Seats[extra.dealt.bigBlind], extra.BigBlind)
	extra.CurrentBet = extra.BigBlind
	return bigBlind
}

func recordBustouts(state *game.State, extra *State) {
	for _, p := range slices.Concat(state.Players, state.LeftPlayers) {
		if seat := extra.Seats[p.ID]; !seat.funded() && seat.BustedAtHand == 0 {
			seat.BustedAtHand = extra.HandNumber
		}
	}
}

func finishHand(state *game.State, extra *State) error {
	extra.Phase = PhaseShowdown
	if err := extra.checkChipConservation(); err != nil {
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

func (s *State) checkChipConservation() error {
	if s.Pool != 0 {
		return fmt.Errorf("hand %d: %w: %d", s.HandNumber, errChipsInPot, s.Pool)
	}
	if total := s.chipsInPlay(); total != s.handStartChips {
		return fmt.Errorf("hand %d: %w: %d at the deal, %d now", s.HandNumber, errChipsBroken, s.handStartChips, total)
	}
	return nil
}

func (s *State) chipsInPlay() uint {
	total := s.Pool
	for _, seat := range s.Seats {
		total += seat.Chips
	}
	return total
}
