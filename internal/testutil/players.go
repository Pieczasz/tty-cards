package testutil

import (
	"fmt"

	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/game"

	"uuid"
)

func Players(n int) []*game.Player {
	names := make([]string, n)
	for i := range names {
		names[i] = fmt.Sprintf("p%d", i+1)
	}
	return NamedPlayers(names...)
}

func NamedPlayers(names ...string) []*game.Player {
	players := make([]*game.Player, len(names))
	for i, name := range names {
		players[i] = &game.Player{ID: SeatID(i + 1), UserID: UID(i + 1), Name: name}
	}
	return players
}

func FinishOrder(userIDs ...uuid.UUID) []db.Seat {
	seats := make([]db.Seat, len(userIDs))
	for i, id := range userIDs {
		seats[i] = db.Seat{UserID: id, Place: i + 1}
	}
	return seats
}
