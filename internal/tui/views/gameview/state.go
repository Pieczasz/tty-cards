package gameview

import (
	"slices"
	"strings"
	"time"

	"github.com/Pieczasz/tty-cards/internal/deck"
	"github.com/Pieczasz/tty-cards/internal/game"
)

type BaseState struct {
	Phase      game.Phase
	MyTurn     bool
	Hand       []deck.Card
	TopDiscard deck.Card
	Seats      []game.PlayerSnapshot
	Opponents  []game.PlayerSnapshot
	Left       []game.PlayerSnapshot
	DeckSize   int
	// Display names are not unique: decide turns on CurrentPlayerID, never on the name.
	CurrentPlayerName string
	CurrentPlayerID   string
	WinnerName        string
	EndReason         game.EndReason
	TurnRemaining     time.Duration
}

func syncBaseState(bound *game.BoundEngine, fn func(*game.State)) BaseState {
	if bound == nil {
		return BaseState{}
	}
	snap, hand, remaining := bound.Frame(fn)
	heroID := bound.PlayerID()
	return BaseState{
		Phase:             snap.Phase,
		MyTurn:            snap.Phase == game.Playing && heroID != "" && snap.CurrentPlayerID == heroID,
		Hand:              hand,
		TopDiscard:        snap.TopDiscard,
		Seats:             snap.Players,
		Opponents:         opponentsFrom(snap.Players, heroID),
		Left:              snap.Left,
		DeckSize:          snap.DeckSize,
		CurrentPlayerName: snap.CurrentPlayerName,
		CurrentPlayerID:   snap.CurrentPlayerID,
		WinnerName:        snap.WinnerName,
		EndReason:         snap.EndReason,
		TurnRemaining:     remaining,
	}
}

func opponentsFrom(seats []game.PlayerSnapshot, heroID string) []game.PlayerSnapshot {
	hero := slices.IndexFunc(seats, func(p game.PlayerSnapshot) bool { return p.ID == heroID })
	if hero < 0 {
		return slices.Clone(seats)
	}
	return slices.Concat(seats[hero+1:], seats[:hero])
}

func (b BaseState) LeaverNames() string {
	names := make([]string, len(b.Left))
	for i, leaver := range b.Left {
		names[i] = leaver.Name
	}
	return strings.Join(names, ", ")
}

func (b BaseState) SeatNames() map[string]string {
	names := make(map[string]string, len(b.Seats))
	for _, seat := range b.Seats {
		names[seat.ID] = seat.Name
	}
	return names
}

func (b BaseState) SeatOrder() []string {
	order := make([]string, len(b.Seats))
	for i, seat := range b.Seats {
		order[i] = seat.ID
	}
	return order
}
