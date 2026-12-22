package poker

import (
	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
)

type Pot struct {
	Amount   uint
	Eligible []string
}

type Seat struct {
	Chips       uint
	ChipsAtDeal uint
	Bet         uint
	Contributed uint

	Folded       bool
	AllIn        bool
	Acted        bool
	LastBetLevel uint

	BustedAtHand int
	LeftAtHand   int
	PlayedOut    bool
}

func (s *Seat) resetForHand() {
	*s = Seat{
		Chips: s.Chips, ChipsAtDeal: s.Chips,
		BustedAtHand: s.BustedAtHand, LeftAtHand: s.LeftAtHand, PlayedOut: s.PlayedOut,
	}
}

type State struct {
	DealerIndex int
	SBIndex     int
	BBIndex     int

	Pool       uint
	CurrentBet uint
	MinRaise   uint
	SmallBlind uint
	BigBlind   uint

	Phase Phase

	Table []deck.Card

	Seats map[string]*Seat

	Pots            []Pot
	PotWinners      [][]string
	Winners         []*game.Player
	ReachedShowdown bool

	HandNumber    int
	HandsTotal    int
	MatchComplete bool

	handStartChips uint
	dealt          buttonAndBlinds
}

type buttonAndBlinds struct {
	dealer, smallBlind, bigBlind string
}

func (s *State) HandComplete() bool { return s.Phase == PhaseShowdown }

func (s *State) ToCall(playerID string) uint {
	bet := s.seatOrZero(playerID).Bet
	if s.CurrentBet <= bet {
		return 0
	}
	return s.CurrentBet - bet
}

func (s *State) seatOrZero(playerID string) Seat {
	if seat := s.Seats[playerID]; seat != nil {
		return *seat
	}
	return Seat{}
}

type Phase uint8

const (
	PhaseUnknown Phase = iota
	PhasePreFlop
	PhaseFlop
	PhaseTurn
	PhaseRiver
	PhaseShowdown
)

func (p Phase) String() string {
	switch p {
	case PhasePreFlop:
		return "PREFLOP"
	case PhaseFlop:
		return "FLOP"
	case PhaseTurn:
		return "TURN"
	case PhaseRiver:
		return "RIVER"
	case PhaseShowdown:
		return "SHOWDOWN"
	case PhaseUnknown:
	}
	return "UNKNOWN"
}
