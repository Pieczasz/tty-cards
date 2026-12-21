package game

import (
	"uuid"

	"github.com/Pieczasz/tty-cards/internal/deck"
)

type Player struct {
	ID      string
	UserID  uuid.UUID
	Name    string
	Ratings map[string]uint32
	Cards   []deck.Card
}

func (p *Player) Equal(other *Player) bool {
	if p == nil || other == nil {
		return false
	}
	if p.UserID == uuid.Nil() || other.UserID == uuid.Nil() {
		return p.ID != "" && p.ID == other.ID
	}
	return p.UserID == other.UserID
}

func (p *Player) DisplayName() string {
	if p == nil {
		return ""
	}
	if p.Name != "" {
		return p.Name
	}
	return p.ID
}
