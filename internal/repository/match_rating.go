package repository

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/elo"
	"github.com/Pieczasz/tty-cards/internal/rating"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const pairingWindow = 24 * time.Hour

func updateRankings(
	ctx context.Context, tx *gorm.DB, gameID uint, seats []db.Seat, scope rating.Scope,
) (rating.Result, error) {
	userIDs := userIDsOf(seats)
	if err := lockPairing(tx, userIDs); err != nil {
		return rating.Result{}, err
	}
	accounts, err := accountsReadUnderTheirLocks(tx, userIDs)
	if err != nil {
		return rating.Result{}, err
	}
	rateable := unerasedSeats(seats, accounts)
	if len(scope.Written(rateable)) == 0 {
		return rating.Result{}, nil
	}
	return rateSeats(ctx, tx, gameID, rateable, scope)
}

func rateSeats(
	ctx context.Context, tx *gorm.DB, gameID uint, seats []rating.Seat, scope rating.Scope,
) (rating.Result, error) {
	rankings, err := rankingsWithWrittenSeatsSeeded(tx, gameID, seats, scope)
	if err != nil {
		return rating.Result{}, err
	}
	pairings, err := ratedPairingsLast24h(tx, rating.IDs(seats))
	if err != nil {
		return rating.Result{}, err
	}
	result, err := rating.Rate(rating.Table{
		Seats: seats, Current: standings(rankings), RatedPairings: pairings, Scope: scope, Now: time.Now(),
	})
	if err != nil {
		return rating.Result{}, fmt.Errorf("rate game %d: %w", gameID, err)
	}
	logCappedPairs(ctx, gameID, seats, result)
	if err := applyRatings(tx, rankings, result.Writes); err != nil {
		return rating.Result{}, err
	}
	return result, nil
}

func rankingsWithWrittenSeatsSeeded(
	tx *gorm.DB, gameID uint, seats []rating.Seat, scope rating.Scope,
) (map[uuid.UUID]*db.Ranking, error) {
	if err := seedRankingRows(tx, gameID, rating.IDs(scope.Written(seats))); err != nil {
		return nil, err
	}
	rankings, err := fetchRankings(tx, gameID, rating.IDs(seats))
	if err != nil {
		return nil, fmt.Errorf("fetch rankings: %w", err)
	}
	return rankings, nil
}

func seedRankingRows(tx *gorm.DB, gameID uint, userIDs []uuid.UUID) error {
	if err := reviveSoftDeletedRankings(tx, gameID, userIDs); err != nil {
		return err
	}
	return insertMissingRankings(tx, gameID, userIDs)
}

func reviveSoftDeletedRankings(tx *gorm.DB, gameID uint, userIDs []uuid.UUID) error {
	if err := tx.Unscoped().Model(&db.Ranking{}).
		Where("user_id IN ? AND game_id = ? AND deleted_at IS NOT NULL", userIDs, gameID).
		Update("deleted_at", nil).Error; err != nil {
		return fmt.Errorf("revive rankings: %w", err)
	}
	return nil
}

func insertMissingRankings(tx *gorm.DB, gameID uint, userIDs []uuid.UUID) error {
	seeds := make([]db.Ranking, 0, len(userIDs))
	for _, userID := range userIDs {
		seeds = append(seeds, db.Ranking{UserID: userID, GameID: gameID, Elo: elo.ToUint32(elo.DefaultRating)})
	}
	if err := tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}, {Name: "game_id"}},
		DoNothing: true,
	}).Create(&seeds).Error; err != nil {
		return fmt.Errorf("seed rankings: %w", err)
	}
	return nil
}

func logCappedPairs(ctx context.Context, gameID uint, seats []rating.Seat, result rating.Result) {
	if result.Damped() {
		slog.InfoContext(ctx, "ranked match damped: pairs past their 24h budget moved nothing between them",
			"player_ids", rating.IDs(seats), "game_id", gameID, "capped_pairs", result.CappedPairs)
	}
}

func standings(rankingMap map[uuid.UUID]*db.Ranking) map[uuid.UUID]rating.Standing {
	out := make(map[uuid.UUID]rating.Standing, len(rankingMap))
	for id, r := range rankingMap {
		out[id] = rating.Standing{Elo: r.Elo, MatchesPlayed: r.MatchesPlayed}
	}
	return out
}

func applyRatings(tx *gorm.DB, rankingMap map[uuid.UUID]*db.Ranking, writes []rating.Write) error {
	for _, w := range writes {
		if err := writeRanking(tx, rankingMap[w.UserID], w.Elo); err != nil {
			return err
		}
	}
	return nil
}

func writeRanking(tx *gorm.DB, r *db.Ranking, stored uint32) error {
	res := tx.Model(r).Updates(map[string]any{
		"matches_played": gorm.Expr("matches_played + 1"),
		"elo":            stored,
	})
	if res.Error != nil {
		return fmt.Errorf("update ranking: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return fmt.Errorf("ranking for user %s in game %d was not updated", r.UserID, r.GameID)
	}
	return nil
}

func userIDsOf(seats []db.Seat) []uuid.UUID {
	ids := make([]uuid.UUID, len(seats))
	for i, seat := range seats {
		ids[i] = seat.UserID
	}
	return ids
}

func accountsReadUnderTheirLocks(tx *gorm.DB, userIDs []uuid.UUID) (map[uuid.UUID]db.User, error) {
	var users []db.User
	if err := tx.Unscoped().Select("id", "username", "created_at").
		Where("id IN ?", userIDs).Find(&users).Error; err != nil {
		return nil, fmt.Errorf("query seat accounts: %w", err)
	}
	accounts := make(map[uuid.UUID]db.User, len(users))
	for _, user := range users {
		accounts[user.ID] = user
	}
	return accounts, nil
}

func unerasedSeats(seats []db.Seat, accounts map[uuid.UUID]db.User) []rating.Seat {
	unerased := make([]rating.Seat, 0, len(seats))
	for _, seat := range seats {
		account := accounts[seat.UserID]
		if isErased(account) {
			continue
		}
		unerased = append(unerased, rating.Seat{
			UserID: seat.UserID, Place: seat.Place, Left: seat.Left, AccountCreated: account.CreatedAt,
		})
	}
	return unerased
}

func isErased(user db.User) bool {
	return strings.HasPrefix(user.Username, db.AnonymisedPrefix)
}

func ratedPairingsLast24h(tx *gorm.DB, userIDs []uuid.UUID) (map[rating.Pair]int, error) {
	// An array, not a join or a plain IN: those let Postgres start from every match a seat ever played.
	todaysRankedMatches := tx.Model(&db.Match{}).Select("id").
		Where("ranked AND created_at > ?", time.Now().Add(-pairingWindow))
	var rows []db.MatchParticipant
	if err := tx.Select("match_id", "user_id", "elo_delta").
		Where("user_id IN ? AND match_id = ANY(ARRAY(?))", userIDs, todaysRankedMatches).
		Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("query recent pairings: %w", err)
	}
	return rating.PairCounts(pastTables(rows)), nil
}

func pastTables(rows []db.MatchParticipant) [][]rating.PastSeat {
	tables := make(map[uint][]rating.PastSeat)
	for _, row := range rows {
		tables[row.MatchID] = append(tables[row.MatchID], rating.PastSeat{UserID: row.UserID, Moved: row.EloDelta != 0})
	}
	return slices.Collect(maps.Values(tables))
}

func fetchRankings(tx *gorm.DB, gameID uint, userIDs []uuid.UUID) (map[uuid.UUID]*db.Ranking, error) {
	var rankings []db.Ranking
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("user_id IN ? AND game_id = ?", userIDs, gameID).
		Order("user_id").Find(&rankings).Error; err != nil {
		return nil, fmt.Errorf("query rankings: %w", err)
	}

	rankingMap := make(map[uuid.UUID]*db.Ranking)
	for i := range rankings {
		rankingMap[rankings[i].UserID] = &rankings[i]
	}
	return rankingMap, nil
}
