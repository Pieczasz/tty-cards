package repository

import (
	"context"
	"database/sql/driver"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/elo"
	"github.com/Pieczasz/tty-cards/internal/observability"
	"github.com/Pieczasz/tty-cards/internal/rating"

	"github.com/jackc/pgx/v5/pgconn"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var tracer = otel.Tracer("tty-cards/repository")

func recordSpanResult(span trace.Span, err error) {
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
	}
}

const (
	pgSerializationFailureCode = "40001"
	pgDeadlockDetectedCode     = "40P01"
	txAttempts                 = 3
	firstReconnectWait         = 250 * time.Millisecond
	maxReconnectWait           = 2 * time.Second
	pairingWindow              = 24 * time.Hour
)

func isRetryableAbort(err error) bool {
	pgErr, ok := errors.AsType[*pgconn.PgError](err)
	return ok && (pgErr.Code == pgSerializationFailureCode || pgErr.Code == pgDeadlockDetectedCode)
}

// Postgres restarting: the shutdown, "starting up" and connection-exception classes, or no answer at all.
func isLostConnection(err error) bool {
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok {
		return strings.HasPrefix(pgErr.Code, "57P") || strings.HasPrefix(pgErr.Code, "08")
	}
	_, refused := errors.AsType[*pgconn.ConnectError](err)
	_, network := errors.AsType[net.Error](err)
	return refused || network || errors.Is(err, driver.ErrBadConn) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF)
}

// fn may run more than once, so it must reset any state it keeps across attempts.
func transactRetrying(ctx context.Context, conn *gorm.DB, fn func(tx *gorm.DB) error) error {
	aborts, wait := 0, firstReconnectWait
	for {
		committing, err := transactOnce(ctx, conn, fn)
		switch {
		case isRetryableAbort(err) && aborts < txAttempts-1:
			aborts++
			slog.WarnContext(ctx, "transaction aborted by postgres; retrying", "error", err, "attempt", aborts)
		// Once COMMIT was sent its outcome is unknown, and a repeat could record the match twice.
		case !committing && isLostConnection(err) && sleepCtx(ctx, wait):
			slog.WarnContext(ctx, "lost postgres before commit; retrying", "error", err, "waited", wait)
			wait = min(2*wait, maxReconnectWait)
		default:
			return err
		}
	}
}

func transactOnce(ctx context.Context, conn *gorm.DB, fn func(tx *gorm.DB) error) (committing bool, err error) {
	err = conn.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		fnErr := fn(tx)
		committing = fnErr == nil
		return fnErr
	})
	return committing, err //nolint:wrapcheck // the caller names the write
}

func sleepCtx(ctx context.Context, d time.Duration) (slept bool) {
	select {
	case <-time.After(d):
		return true
	case <-ctx.Done():
		return false
	}
}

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
) (map[uuid.UUID]uint32, error) {
	return q.finalizeRanked(ctx, ref, seats, rating.EverySeat)
}

func (q *MatchRepository) FinalizeInterruptedMatch(
	ctx context.Context, ref db.GameRef, seats []db.Seat,
) (map[uuid.UUID]uint32, error) {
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
) (_ map[uuid.UUID]uint32, err error) {
	if len(seats) == 0 {
		return map[uuid.UUID]uint32{}, nil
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

func storedRatings(writes []rating.Write) map[uuid.UUID]uint32 {
	stored := make(map[uuid.UUID]uint32, len(writes))
	for _, w := range writes {
		stored[w.UserID] = w.Elo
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

func seedRankingRows(tx *gorm.DB, gameID uint, userIDs []uuid.UUID) error {
	if err := reviveSoftDeletedRankings(tx, gameID, userIDs); err != nil {
		return err
	}
	return insertMissingRankings(tx, gameID, userIDs)
}

func reviveSoftDeletedRankings(tx *gorm.DB, gameID uint, userIDs []uuid.UUID) error {
	if err := tx.Unscoped().Model(&db.Ranking{}).
		Where("user_id IN ? AND game_id = ? AND deleted_at IS NOT NULL", uuidStrings(userIDs), gameID).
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

func logCappedPairs(ctx context.Context, gameID uint, seats []rating.Seat, result rating.Result) {
	if result.Damped() {
		slog.InfoContext(ctx, "ranked match damped: pairs past their 24h budget moved nothing between them",
			"user_ids", rating.IDs(seats), "game_id", gameID, "capped_pairs", result.CappedPairs)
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
		Where("id IN ?", uuidStrings(userIDs)).Find(&users).Error; err != nil {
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
	var matchIDs []uint
	if err := recentRankedMatches(tx, userIDs, time.Now().Add(-pairingWindow)).
		Pluck("matches.id", &matchIDs).Error; err != nil {
		return nil, fmt.Errorf("query recent pairings: %w", err)
	}
	if len(matchIDs) == 0 {
		return rating.PairCounts(nil), nil
	}

	var rows []db.MatchParticipant
	if err := tx.Select("match_id", "user_id", "elo_delta").
		Where("match_id IN ? AND user_id IN ?", matchIDs, uuidStrings(userIDs)).
		Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("query pairing participants: %w", err)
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

func recentRankedMatches(tx *gorm.DB, userIDs []uuid.UUID, since time.Time) *gorm.DB {
	return tx.Model(&db.Match{}).
		Joins("JOIN match_participants ON match_participants.match_id = matches.id").
		Where("matches.ranked AND matches.created_at > ? AND match_participants.user_id IN ?",
			since, uuidStrings(userIDs)).
		Distinct()
}

func lockPairing(tx *gorm.DB, userIDs []uuid.UUID) error {
	for _, key := range seatLockKeys(userIDs) {
		if err := lockKey(tx, key); err != nil {
			return err
		}
	}
	return nil
}

func seatLockKeys(userIDs []uuid.UUID) []int64 {
	keys := make([]int64, 0, len(userIDs))
	for _, id := range userIDs {
		keys = append(keys, seatAdvisoryKey(id))
	}
	slices.Sort(keys)
	return slices.Compact(keys)
}

func lockSeat(tx *gorm.DB, id uuid.UUID) error {
	return lockKey(tx, seatAdvisoryKey(id))
}

// The two-int4 form, because golang-migrate holds the single-bigint one and Postgres keeps the two apart.
func lockKey(tx *gorm.DB, key int64) error {
	//nolint:gosec // G115: splitting an advisory key into its two halves, not an id
	hi, lo := int32(key>>32), int32(key)
	if err := tx.Exec("SELECT pg_advisory_xact_lock(?::int4, ?::int4)", hi, lo).Error; err != nil {
		return fmt.Errorf("lock seat key %d: %w", key, err)
	}
	return nil
}

func likePrefix(prefix string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(prefix) + "%"
}

// A uuid.UUID has no Valuer, so a raw one breaks wherever Postgres cannot infer the parameter type.
func uuidStrings(ids []uuid.UUID) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = id.String()
	}
	return out
}

func seatAdvisoryKey(userID uuid.UUID) int64 {
	hi := binary.BigEndian.Uint64(userID[0:8])
	lo := binary.BigEndian.Uint64(userID[8:16])
	return int64(hi ^ lo) //nolint:gosec // G115: advisory key, not an id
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

func fetchRankings(tx *gorm.DB, gameID uint, userIDs []uuid.UUID) (map[uuid.UUID]*db.Ranking, error) {
	var rankings []db.Ranking
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("user_id IN ? AND game_id = ?", uuidStrings(userIDs), gameID).
		Order("user_id").Find(&rankings).Error; err != nil {
		return nil, fmt.Errorf("query rankings: %w", err)
	}

	rankingMap := make(map[uuid.UUID]*db.Ranking)
	for i := range rankings {
		rankingMap[rankings[i].UserID] = &rankings[i]
	}
	return rankingMap, nil
}
