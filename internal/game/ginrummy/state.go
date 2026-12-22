package ginrummy

import (
	"slices"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
)

type Phase uint8

const (
	PhaseAwaitingDraw Phase = iota
	PhaseAwaitingDiscard
	PhaseHandOver
)

const (
	knockThreshold = 10
	ginBonus       = 25
	undercutBonus  = 25
	targetScore    = 100
	wallStockSize  = 2
	dealCount      = 10
	maxHandTurns   = 100
	maxHands       = 50

	minMeldSize = 3
	maxSetSize  = 4
)

type State struct {
	Phase            Phase
	TakenUpcard      *deck.Card
	FirstActor       int
	HandNumber       int
	TurnsThisHand    int
	CumulativeScores map[string]int
	MatchComplete    bool
	LastHandResult   *HandResult
}

func (s *State) HandComplete() bool { return s.Phase == PhaseHandOver }

func (s *State) targetReached() bool {
	return game.AnyScoreAtLeast(s.CumulativeScores, targetScore)
}

func (s *State) handLimitReached() bool { return s.HandNumber >= maxHands }

func (s *State) EndedOnHandLimit() bool {
	return s.MatchComplete && !s.targetReached()
}

type Outcome uint8

const (
	OutcomeUnknown Outcome = iota
	OutcomeKnock
	OutcomeGin
	OutcomeUndercut
	OutcomeWall
)

func (o Outcome) String() string {
	switch o {
	case OutcomeKnock:
		return "knock"
	case OutcomeGin:
		return "gin"
	case OutcomeUndercut:
		return "undercut"
	case OutcomeWall:
		return "wall"
	case OutcomeUnknown:
	}
	return "unknown"
}

type HandResult struct {
	Outcome    Outcome
	Knocker    string
	Defender   string
	Winner     string
	ScoreDelta int

	KnockerMelds          [][]deck.Card
	KnockerDeadwood       []deck.Card
	KnockerDeadwoodPoints int

	DefenderDeadwood       []deck.Card
	DefenderDeadwoodPoints int
	LaidOffCards           []deck.Card

	WallCause string
}

func (h *HandResult) Clone() *HandResult {
	if h == nil {
		return nil
	}
	out := *h
	out.KnockerMelds = cloneMelds(h.KnockerMelds)
	out.KnockerDeadwood = slices.Clone(h.KnockerDeadwood)
	out.DefenderDeadwood = slices.Clone(h.DefenderDeadwood)
	out.LaidOffCards = slices.Clone(h.LaidOffCards)
	return &out
}

func cloneMelds(melds [][]deck.Card) [][]deck.Card {
	if melds == nil {
		return nil
	}
	out := make([][]deck.Card, len(melds))
	for i, meld := range melds {
		out[i] = slices.Clone(meld)
	}
	return out
}
