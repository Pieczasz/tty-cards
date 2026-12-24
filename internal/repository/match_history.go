package repository

import (
	"fmt"
	"time"
	"uuid"

	"github.com/Pieczasz/tty-cards/internal/db"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func getOrCreateGame(tx *gorm.DB, ref db.GameRef) (*db.Game, error) {
	existing, err := findGameEvenIfDeleted(tx, ref.Slug)
	if err != nil {
		return nil, err
	}
	if isLiveUnderName(existing, ref.Name) {
		return existing, nil
	}
	return upsertGame(tx, ref)
}

func findGameEvenIfDeleted(tx *gorm.DB, slug string) (*db.Game, error) {
	var game db.Game
	if err := tx.Unscoped().Where("slug = ?", slug).Limit(1).Find(&game).Error; err != nil {
		return nil, fmt.Errorf("find game: %w", err)
	}
	return &game, nil
}

func isLiveUnderName(game *db.Game, name string) bool {
	return game.ID != 0 && game.Name == name && !game.DeletedAt.Valid
}

func upsertGame(tx *gorm.DB, ref db.GameRef) (*db.Game, error) {
	game := db.Game{Slug: ref.Slug, Name: ref.Name}
	if err := tx.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "slug"}},
		DoUpdates: clause.Assignments(map[string]any{
			"deleted_at": nil,
			"name":       ref.Name,
			"updated_at": time.Now(),
		}),
	}).Create(&game).Error; err != nil {
		return nil, fmt.Errorf("create game: %w", err)
	}
	return &game, nil
}

func recordMatch(tx *gorm.DB, gameID uint, seats []db.Seat, eloDeltas map[uuid.UUID]int, ranked bool) error {
	match := db.Match{GameID: gameID, Ranked: ranked}
	if err := tx.Create(&match).Error; err != nil {
		return fmt.Errorf("create match: %w", err)
	}

	participants := make([]db.MatchParticipant, len(seats))
	for i, seat := range seats {
		participants[i] = db.MatchParticipant{
			MatchID:   match.ID,
			UserID:    seat.UserID,
			Placement: seat.Place,
			EloDelta:  eloDeltas[seat.UserID],
		}
	}
	if err := tx.Create(&participants).Error; err != nil {
		return fmt.Errorf("create match participants: %w", err)
	}
	return nil
}
