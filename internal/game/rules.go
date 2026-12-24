package game

import (
	"cmp"
	"errors"
	"slices"
	"time"
)

var (
	ErrUnknownAction = errors.New("unknown action")
	ErrHandOver      = errors.New("the hand is over")
	ErrCardNotHeld   = errors.New("you don't have that card")

	errHandInPlay = errors.New("the hand is still being played")
	errMatchOver  = errors.New("the match is over")
)

type Action interface {
	Name() string
}

// The engine calls every method under its lock, so a rules package never calls the engine back.
type Rules interface {
	OnGameStart(state *State) error

	ValidateAction(state *State, action Action) error
	// An error here ends the match unrated: anything a player can get wrong belongs in ValidateAction.
	ApplyAction(state *State, action Action) error
	CheckWinCondition(state *State) bool
	Standings(state *State) []Placement

	// The move played for an absent player: it must pass ValidateAction, and nil gives their seat up.
	TimeoutAction(state *State) Action
}

type TurnDurationHandler interface {
	TurnDuration(state *State) time.Duration
}

// UseEngineDefault is what TurnDuration returns for a turn of ordinary length.
const UseEngineDefault time.Duration = 0

type PlayerLeaveHandler interface {
	OnPlayerLeave(state *State, playerID string)
	// An error ends the match unrated, as one from ApplyAction does.
	AfterPlayerRemoved(state *State, removedIndex int) (LeaveOutcome, error)
}

type LeaveOutcome uint8

const (
	LeaveSettled LeaveOutcome = iota
	LeaveKeepsHandOpen
	LeaveInterruptsMatch
)

// Placement is what the rules decide. The engine turns it into a Standing.
type Placement struct {
	Player *Player
	Place  int
	// PlayedOut is a leaver who was already out of the match: placed on the result, not as a leaver.
	PlayedOut bool
}

type Standing struct {
	Player *Player
	Place  int
	Left   bool
}

const NextHandTurnDuration = time.Minute

func ValidateNextHand(handOver, matchOver bool) error {
	if !handOver {
		return errHandInPlay
	}
	if matchOver {
		return errMatchOver
	}
	return nil
}

func AnyScoreAtLeast(scores map[string]int, target int) bool {
	for _, score := range scores {
		if score >= target {
			return true
		}
	}
	return false
}

// RankByLowestScore places every leaver below every seated player.
func RankByLowestScore(state *State, score func(*Player) int) []Placement {
	lowestFirst := func(a, b *Player) int { return cmp.Compare(score(a), score(b)) }
	left := slices.Clone(state.LeftPlayers)
	slices.Reverse(left)
	seated := RankFrom(1, slices.Clone(state.Players), lowestFirst)
	return append(seated, RankFrom(len(seated)+1, left, lowestFirst)...)
}

// RankFrom sorts players in place, best first; players who compare equal share a place.
func RankFrom(first int, players []*Player, compare func(a, b *Player) int) []Placement {
	slices.SortStableFunc(players, compare)
	out := make([]Placement, len(players))
	for i, p := range players {
		out[i] = Placement{Player: p, Place: first + i}
		if i > 0 && compare(players[i-1], p) == 0 {
			out[i].Place = out[i-1].Place
		}
	}
	return out
}
