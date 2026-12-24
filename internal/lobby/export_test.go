package lobby

import "github.com/Pieczasz/tty-cards/internal/game"

// Tests only: in production a table goes with its last player.
func (m *Manager) RemoveLobby(code string) {
	m.mu.Lock()
	var gone closing
	if l, exists := m.lobbies[code]; exists {
		gone = m.removeLobbyLocked(l)
	}
	m.mu.Unlock()
	gone.close(m.appCtx)
}

func (l *Lobby) HasPlayer(p *game.Player) bool {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return l.hasPlayerLocked(p)
}
