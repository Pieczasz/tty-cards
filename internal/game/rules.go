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
)

type Action interface {
	Name() string
}

type Rules interface {
	OnGameStart(state *State) error

	ValidateAction(state *State, action Action) error
	ApplyAction(state *State, action Action) error
	CheckWinCondition(state *State) bool
	Standings(state *State) []Standing

	TimeoutAction(state *State) Action
}

type TurnDurationHandler interface {
	TurnDuration(state *State) time.Duration
}

type PlayerLeaveHandler interface {
	OnPlayerLeave(state *State, playerID string)
	AfterPlayerRemoved(state *State, removedIndex int) LeaveOutcome
}

type LeaveOutcome uint8

const (
	LeaveSettled LeaveOutcome = iota
	LeaveKeepsHandOpen
	LeaveInterruptsMatch
)

type Standing struct {
	Player *Player
	Place  int
	Left   bool
	// PlayedOut is a leaver who was already out of the match: placed on the result, not as a leaver.
	PlayedOut bool
}

func AnyScoreAtLeast(scores map[string]int, target int) bool {
	for _, score := range scores {
		if score >= target {
			return true
		}
	}
	return false
}

func RankByScore(state *State, score func(*Player) int) []Standing {
	left := slices.Clone(state.LeftPlayers)
	slices.Reverse(left)
	seated := rankGroup(slices.Clone(state.Players), score, 1)
	return append(seated, rankGroup(left, score, len(seated)+1)...)
}

func rankGroup(players []*Player, score func(*Player) int, first int) []Standing {
	slices.SortStableFunc(players, func(a, b *Player) int { return cmp.Compare(score(a), score(b)) })
	out := make([]Standing, len(players))
	for i, p := range players {
		out[i] = Standing{Player: p, Place: first + i}
		if i > 0 && score(p) == score(players[i-1]) {
			out[i].Place = out[i-1].Place
		}
	}
	return out
}
