package db

import (
	"slices"

	"uuid"

	"gorm.io/gorm"
)

type Match struct {
	gorm.Model
	GameID       uint
	Ranked       bool
	Game         Game               `gorm:"foreignKey:GameID"`
	Participants []MatchParticipant `gorm:"foreignKey:MatchID"`
}

// Unplaced is the Placement of every seat of an interrupted match, which nobody finished.
const Unplaced = 0

// Seat is how one player ended a match. Places are 1-based, and seats that drew share one.
type Seat struct {
	UserID uuid.UUID
	Place  int
	Left   bool
}

func WithoutPlaces(seats []Seat) []Seat {
	unplaced := slices.Clone(seats)
	for i := range unplaced {
		unplaced[i].Place = Unplaced
	}
	return unplaced
}

type MatchParticipant struct {
	MatchID   uint      `gorm:"primaryKey;autoIncrement:false"`
	UserID    uuid.UUID `gorm:"primaryKey;autoIncrement:false;serializer:stduuid"`
	Placement int
	EloDelta  int

	User  User  `gorm:"foreignKey:UserID"`
	Match Match `gorm:"foreignKey:MatchID"`
}
