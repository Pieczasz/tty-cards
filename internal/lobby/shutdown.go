package lobby

import (
	"context"
	"time"

	"github.com/Pieczasz/tty-cards/internal/game"
)

func (m *Manager) StopNewGames() {
	m.watchers.Close()
}

func (m *Manager) BeginShutdown() {
	m.stopRating()
	for id := range m.heldSeats(nil) {
		m.LeaveLobby(&game.Player{ID: id})
	}
}

// The gate closes first: a game admitted after the flag could only end unrated.
func (m *Manager) stopRating() {
	m.watchers.Close()
	m.shuttingDown.Store(true)
}

func (m *Manager) WaitForFinalizers(timeout time.Duration) bool {
	m.stopRating()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return m.watchers.Wait(ctx)
}
