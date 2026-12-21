package db

import (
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

type MatchParticipant struct {
	MatchID   uint      `gorm:"primaryKey;autoIncrement:false"`
	UserID    uuid.UUID `gorm:"primaryKey;autoIncrement:false;serializer:stduuid"`
	Placement int
	EloDelta  int

	User  User  `gorm:"foreignKey:UserID"`
	Match Match `gorm:"foreignKey:MatchID"`
}
