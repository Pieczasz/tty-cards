package game

import (
	"fmt"
	"log/slog"
	"slices"

	"github.com/Pieczasz/tty-cards/internal/deck"
)

type State struct {
	Players          []*Player
	LeftPlayers      []*Player
	CurrentTurn      int
	OverrideNextTurn *int
	Phase            Phase
	Deck             *deck.Pile
	Discard          *deck.Pile
	Rules            Rules
	Extra            any
	continuesTurn    bool
	logger           *slog.Logger
}

func (s *State) Logger() *slog.Logger {
	if s.logger == nil {
		return slog.Default()
	}
	return s.logger
}

func (s *State) SeatIndex(playerID string) int {
	return slices.IndexFunc(s.Players, func(p *Player) bool { return p.ID == playerID })
}

type Phase uint8

const (
	Waiting Phase = iota
	Playing
	Finished
)

func NewState(rules Rules, players []*Player, cards []deck.Card) *State {
	return &State{
		Players: slices.Clone(players),
		Deck:    deck.New(cards),
		Rules:   rules,
	}
}

func ExtraOf[S any](state *State) *S {
	extra, ok := state.Extra.(*S)
	if !ok {
		panic(fmt.Sprintf("state.Extra is %T, the rules expect %T", state.Extra, extra))
	}
	return extra
}

type PlayerSnapshot struct {
	ID       string
	Name     string
	HandSize int
}

type StateSnapshot struct {
	Phase             Phase
	CurrentPlayerName string
	CurrentPlayerID   string
	TopDiscard        deck.Card
	DeckSize          int
	Players           []PlayerSnapshot
	Leavers           []PlayerSnapshot
	WinnerName        string
	EndReason         EndReason
}
