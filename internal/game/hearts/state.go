package hearts

import (
	"time"

	"github.com/Pieczasz/tty-cards/internal/deck"
)

type Phase uint8

const (
	PhasePassing Phase = iota
	PhaseTrickPlay
	PhaseHandOver
)

type PassDirection uint8

const (
	PassLeft PassDirection = iota
	PassRight
	PassAcross
	PassNone

	passDirectionCount = iota
)

const (
	targetScore = 100

	playerCount         = 4
	cardsPerHand        = 13
	CardsToPass         = 3
	queenOfSpadesPoints = 13
	PointsPerHand       = cardsPerHand + queenOfSpadesPoints

	passTurnDuration = 45 * time.Second
)

var (
	twoOfClubs    = deck.Card{Rank: deck.Two, Suit: deck.Clubs}
	queenOfSpades = deck.Card{Rank: deck.Queen, Suit: deck.Spades}
)

func (d PassDirection) String() string {
	switch d {
	case PassLeft:
		return "left"
	case PassRight:
		return "right"
	case PassAcross:
		return "across"
	case PassNone:
		return "hold"
	default:
		return "unknown"
	}
}

type State struct {
	Phase Phase

	PassDirection PassDirection
	PendingPasses map[string][]deck.Card

	LedSuit         deck.Suit
	TrickCards      map[string]deck.Card
	TrickComplete   bool
	TrickLeader     int
	LastTrickWinner string
	HeartsBroken    bool
	TricksPlayed    int

	HandPoints       map[string]int
	MoonShooter      string
	CumulativeScores map[string]int
	HandNumber       int
	DealerIndex      int
	TargetScore      int
	MatchComplete    bool
}

func (s *State) HandComplete() bool { return s.Phase == PhaseHandOver }

func (s *State) ChargedPoints() map[string]int {
	charged := make(map[string]int, len(s.CumulativeScores))
	for playerID := range s.CumulativeScores {
		charged[playerID] = s.chargedPoints(playerID)
	}
	return charged
}

func (s *State) chargedPoints(playerID string) int {
	switch s.MoonShooter {
	case "":
		return s.HandPoints[playerID]
	case playerID:
		return 0
	default:
		return PointsPerHand
	}
}

func (s *State) TrickTaker() string {
	if !s.TrickComplete {
		return ""
	}
	return s.LastTrickWinner
}

func (s *State) passed(playerID string) bool {
	_, ok := s.PendingPasses[playerID]
	return ok
}

func (s *State) leadingTrick() bool {
	return s.TrickComplete || len(s.TrickCards) == 0
}

func (s *State) onFirstTrick() bool { return s.TricksPlayed == 0 }

func (s *State) sweepWonTrick() {
	if !s.TrickComplete {
		return
	}
	clear(s.TrickCards)
	s.LedSuit = deck.NoSuit
	s.TrickComplete = false
}

func (s *State) startHand(dealer int) {
	s.HandNumber++
	s.DealerIndex = dealer
	s.PassDirection = PassDirection((s.HandNumber - 1) % passDirectionCount) //nolint:gosec // G115: a value in 0..3 always fits
	s.PendingPasses = nil

	s.LedSuit = deck.NoSuit
	s.TrickCards = make(map[string]deck.Card, playerCount)
	s.TrickComplete = false
	s.TrickLeader = 0
	s.LastTrickWinner = ""
	s.HeartsBroken = false
	s.TricksPlayed = 0
	s.HandPoints = make(map[string]int, playerCount)
	s.MoonShooter = ""
}
