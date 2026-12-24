package repository

import (
	"context"
	"fmt"
	"uuid"

	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/observability"
	"github.com/Pieczasz/tty-cards/internal/rating"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
	"gorm.io/gorm"
)

func checkDistinctPlayers(seats []db.Seat) error {
	seen := make(map[uuid.UUID]struct{}, len(seats))
	for _, seat := range seats {
		if _, dup := seen[seat.UserID]; dup {
			return fmt.Errorf("duplicate user id %s in match standings", seat.UserID)
		}
		seen[seat.UserID] = struct{}{}
	}
	return nil
}

type MatchRepository struct {
	db          *gorm.DB
	leaderboard *UserRepository
}

var _ db.MatchRepository = (*MatchRepository)(nil)

func NewMatchRepository(conn *gorm.DB) *MatchRepository {
	return &MatchRepository{db: conn}
}

// WithLeaderboard makes every committed rating write drop the leaderboard's cached tables.
func (q *MatchRepository) WithLeaderboard(board *UserRepository) *MatchRepository {
	q.leaderboard = board
	return q
}

func (q *MatchRepository) leaderboardChanged(writes []rating.Write) {
	if q.leaderboard != nil && len(writes) > 0 {
		q.leaderboard.invalidateBestPlayers()
	}
}

func (q *MatchRepository) RecordCasualMatch(ctx context.Context, ref db.GameRef, seats []db.Seat) (err error) {
	if len(seats) == 0 {
		return nil
	}

	ctx, span := tracer.Start(ctx, "db.RecordCasualMatch",
		trace.WithAttributes(attribute.String("game", ref.Slug), attribute.Int("players", len(seats))))
	defer func() { recordSpanResult(span, err); span.End() }()

	if err = checkDistinctPlayers(seats); err != nil {
		return fmt.Errorf("record casual match: %w", err)
	}

	if err = transactRetrying(ctx, q.db, func(tx *gorm.DB) error {
		game, err := getOrCreateGame(tx, ref)
		if err != nil {
			return err
		}
		return recordMatch(tx, game.ID, seats, nil, false)
	}); err != nil {
		return fmt.Errorf("record casual match: %w", err)
	}
	return nil
}

func (q *MatchRepository) FinalizeRankedMatch(
	ctx context.Context, ref db.GameRef, seats []db.Seat,
) (map[uuid.UUID]db.StoredRating, error) {
	return q.finalizeRanked(ctx, ref, seats, rating.EverySeat)
}

func (q *MatchRepository) FinalizeInterruptedMatch(
	ctx context.Context, ref db.GameRef, seats []db.Seat,
) (map[uuid.UUID]db.StoredRating, error) {
	return q.finalizeRanked(ctx, ref, seats, rating.LeaversOnly)
}

func finalizeOp(scope rating.Scope) (span, msg string) {
	if scope == rating.LeaversOnly {
		return "db.FinalizeInterruptedMatch", "finalize interrupted match"
	}
	return "db.FinalizeRankedMatch", "finalize ranked match"
}

func (q *MatchRepository) finalizeRanked(
	ctx context.Context, ref db.GameRef, seats []db.Seat, scope rating.Scope,
) (_ map[uuid.UUID]db.StoredRating, err error) {
	if len(seats) == 0 {
		return map[uuid.UUID]db.StoredRating{}, nil
	}

	spanName, op := finalizeOp(scope)
	ctx, span := tracer.Start(ctx, spanName,
		trace.WithAttributes(attribute.String("game", ref.Slug), attribute.Int("players", len(seats))))
	defer func() { recordSpanResult(span, err); span.End() }()

	if err = checkDistinctPlayers(seats); err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	result, err := q.rateAndRecord(ctx, ref, seats, scope)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", op, err)
	}
	q.leaderboardChanged(result.Writes)
	if result.Damped() {
		observability.MatchDamped(ctx, ref.Slug)
	}
	return storedRatings(result.Writes), nil
}

func (q *MatchRepository) rateAndRecord(
	ctx context.Context, ref db.GameRef, seats []db.Seat, scope rating.Scope,
) (rating.Result, error) {
	var committed rating.Result
	err := transactRetrying(ctx, q.db, func(tx *gorm.DB) error {
		game, err := getOrCreateGame(tx, ref)
		if err != nil {
			return err
		}
		thisAttempt, err := updateRankings(ctx, tx, game.ID, seats, scope)
		if err != nil {
			return err
		}
		committed = thisAttempt
		return recordMatch(tx, game.ID, seatsToRecord(seats, scope), deltasOf(thisAttempt.Writes), thisAttempt.Rated())
	})
	if err != nil {
		return rating.Result{}, err
	}
	return committed, nil
}

func seatsToRecord(seats []db.Seat, scope rating.Scope) []db.Seat {
	if scope == rating.LeaversOnly {
		return db.WithoutPlaces(seats)
	}
	return seats
}

func storedRatings(writes []rating.Write) map[uuid.UUID]db.StoredRating {
	stored := make(map[uuid.UUID]db.StoredRating, len(writes))
	for _, w := range writes {
		stored[w.UserID] = db.StoredRating{Elo: w.Elo, MatchesPlayed: w.Played}
	}
	return stored
}

func deltasOf(writes []rating.Write) map[uuid.UUID]int {
	deltas := make(map[uuid.UUID]int, len(writes))
	for _, w := range writes {
		deltas[w.UserID] = w.Delta
	}
	return deltas
}
