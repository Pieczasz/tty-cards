package repository

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Pieczasz/tty-cards/internal/db"

	"uuid"

	"github.com/jackc/pgx/v5/pgconn"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
	"golang.org/x/sync/singleflight"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	pgUniqueViolationCode   = "23505"
	bestPlayersCacheTTL     = 5 * time.Minute
	bestPlayersQueryTimeout = 5 * time.Second
	firstKeyName            = "auto-generated key"

	byEloThenUserID = "rankings.elo desc, rankings.user_id"
	// Through the join alone Postgres walks every game's ratings in Elo order until the page fills.
	ofGameSlug = "rankings.game_id = (SELECT id FROM games WHERE slug = ? AND deleted_at IS NULL)"
)

func isUniqueViolation(err error) bool {
	pgErr, ok := errors.AsType[*pgconn.PgError](err)
	return ok && pgErr.Code == pgUniqueViolationCode
}

type bestPlayersCacheEntry struct {
	rankings []db.Ranking
	at       time.Time
}

type UserRepository struct {
	db                    *gorm.DB
	bestPlayersCache      map[string]bestPlayersCacheEntry
	bestPlayersCacheMutex sync.RWMutex
	bestPlayersGen        uint64
	bestPlayersFlight     singleflight.Group
}

var _ db.UserRepository = (*UserRepository)(nil)

func NewUserRepository(conn *gorm.DB) *UserRepository {
	return &UserRepository{
		db:               conn,
		bestPlayersCache: make(map[string]bestPlayersCacheEntry),
	}
}

func (q *UserRepository) LoadUserByFingerprint(
	ctx context.Context, fingerprint string,
) (_ *db.User, _ *db.PublicSSHKey, err error) {
	ctx, span := tracer.Start(ctx, "db.LoadUserByFingerprint")
	defer func() { recordSpanResult(span, err); span.End() }()

	var dbKey db.PublicSSHKey
	err = q.db.WithContext(ctx).Where("fingerprint = ?", fingerprint).
		Preload("User.Rankings.Game").
		First(&dbKey).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil, nil
		}
		return nil, nil, fmt.Errorf("load user by fingerprint: %w", err)
	}

	// The Preload hands a soft-deleted account back as a zero User, not as a miss.
	if dbKey.User.ID == uuid.Nil() {
		return nil, nil, nil
	}
	return &dbKey.User, &dbKey, nil
}

func (q *UserRepository) RegisterUserWithSSHKey(
	ctx context.Context, username, fingerprint string,
) (_ *db.User, _ *db.PublicSSHKey, err error) {
	ctx, span := tracer.Start(ctx, "db.RegisterUserWithSSHKey")
	defer func() { recordSpanResult(span, err); span.End() }()

	if err := db.ValidateUsername(username); err != nil {
		return nil, nil, fmt.Errorf("%w: %w", db.ErrInvalidUsername, err)
	}

	var user *db.User
	var key *db.PublicSSHKey
	err = q.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var err error
		user, key, err = registerUser(tx, username, fingerprint)
		return err
	})
	if err != nil {
		return nil, nil, fmt.Errorf("register user transaction: %w", err)
	}
	return user, key, nil
}

func registerUser(tx *gorm.DB, username, fingerprint string) (*db.User, *db.PublicSSHKey, error) {
	if err := refuseTakenNameOrKey(tx, username, fingerprint); err != nil {
		return nil, nil, err
	}
	user := db.User{Username: username, LastSeenAt: time.Now()}
	if err := insertUnlessDuplicate(tx, &user, db.ErrUsernameTaken, "user"); err != nil {
		return nil, nil, err
	}
	key := db.PublicSSHKey{Fingerprint: fingerprint, Name: firstKeyName, UserID: user.ID, LastUsedAt: time.Now()}
	if err := insertUnlessDuplicate(tx, &key, db.ErrKeyAlreadyRegistered, "public key"); err != nil {
		return nil, nil, err
	}
	return &user, &key, nil
}

func refuseTakenNameOrKey(tx *gorm.DB, username, fingerprint string) error {
	taken, err := exists(tx.Unscoped().Where("lower(username) = lower(?)", username), &db.User{})
	if err != nil {
		return fmt.Errorf("check username: %w", err)
	}
	if taken {
		return db.ErrUsernameTaken
	}
	registered, err := exists(tx.Where("fingerprint = ?", fingerprint), &db.PublicSSHKey{})
	if err != nil {
		return fmt.Errorf("check fingerprint: %w", err)
	}
	if registered {
		return db.ErrKeyAlreadyRegistered
	}
	return nil
}

func insertUnlessDuplicate(tx *gorm.DB, row any, duplicate error, what string) error {
	err := tx.Create(row).Error
	if isUniqueViolation(err) {
		return duplicate
	}
	if err != nil {
		return fmt.Errorf("create %s: %w", what, err)
	}
	return nil
}

func exists(query *gorm.DB, model any) (bool, error) {
	err := query.First(model).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	return err == nil, err
}

func (q *UserRepository) cachedBestPlayers(gameSlug string, limit int) ([]db.Ranking, uint64, bool) {
	q.bestPlayersCacheMutex.RLock()
	defer q.bestPlayersCacheMutex.RUnlock()

	entry, ok := q.bestPlayersCache[gameSlug]
	if !ok || time.Since(entry.at) >= bestPlayersCacheTTL {
		return nil, q.bestPlayersGen, false
	}
	return topCopy(entry.rankings, limit), q.bestPlayersGen, true
}

func topCopy(rankings []db.Ranking, limit int) []db.Ranking {
	return slices.Clone(rankings[:min(limit, len(rankings))])
}

func (q *UserRepository) BestPlayers(ctx context.Context, gameSlug string, limit int) ([]db.Ranking, error) {
	limit = max(limit, 0)
	out, gen, fresh := q.cachedBestPlayers(gameSlug, limit)
	if fresh && limit <= db.MaxLeaderboardRows {
		return out, nil
	}
	rankings, err := q.readBestPlayersShared(ctx, gameSlug, max(limit, db.MaxLeaderboardRows), gen)
	if err != nil {
		return nil, err
	}
	return topCopy(rankings, limit), nil
}

func (q *UserRepository) readBestPlayersShared(
	ctx context.Context, gameSlug string, fetch int, gen uint64,
) ([]db.Ranking, error) {
	shared, err, _ := q.bestPlayersFlight.Do(bestPlayersFlightKey(gameSlug, fetch, gen), func() (any, error) {
		readCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), bestPlayersQueryTimeout)
		defer cancel()
		rankings, err := q.fetchBestPlayers(readCtx, gameSlug, fetch)
		if err == nil && fetch == db.MaxLeaderboardRows {
			q.storeBestPlayers(gameSlug, gen, rankings)
		}
		return rankings, err
	})
	if err != nil {
		return nil, fmt.Errorf("get best players: %w", err)
	}
	rankings, _ := shared.([]db.Ranking)
	return rankings, nil
}

func bestPlayersFlightKey(gameSlug string, fetch int, generation uint64) string {
	return fmt.Sprintf("%s/%d/%d", gameSlug, fetch, generation)
}

func (q *UserRepository) fetchBestPlayers(ctx context.Context, gameSlug string, fetch int) (_ []db.Ranking, err error) {
	ctx, span := tracer.Start(ctx, "db.BestPlayers", trace.WithAttributes(attribute.Int("limit", fetch)))
	defer func() { recordSpanResult(span, err); span.End() }()

	var rankings []db.Ranking
	query := topRankings(q.db.WithContext(ctx), gameSlug, fetch)
	if err := query.Find(&rankings).Error; err != nil {
		return nil, fmt.Errorf("query rankings: %w", err)
	}
	span.SetAttributes(attribute.Int("rows", len(rankings)))
	return rankings, nil
}

func topRankings(tx *gorm.DB, gameSlug string, fetch int) *gorm.DB {
	query := tx.InnerJoins("User").InnerJoins("Game").Order(byEloThenUserID).Limit(fetch)
	if gameSlug != "" {
		query = query.Where(ofGameSlug, gameSlug)
	}
	return query
}

func (q *UserRepository) storeBestPlayers(gameSlug string, gen uint64, rankings []db.Ranking) {
	// gameSlug is caller-controlled: skipping empty results is what bounds the map.
	if len(rankings) == 0 {
		return
	}
	at := time.Now()
	q.bestPlayersCacheMutex.Lock()
	defer q.bestPlayersCacheMutex.Unlock()
	entry, ok := q.bestPlayersCache[gameSlug]
	if q.bestPlayersGen == gen && (!ok || entry.at.Before(at)) {
		q.bestPlayersCache[gameSlug] = bestPlayersCacheEntry{rankings: rankings, at: at}
	}
}

func (q *UserRepository) UserProfile(ctx context.Context, userID uuid.UUID) (_ *db.User, err error) {
	ctx, span := tracer.Start(ctx, "db.UserProfile",
		trace.WithAttributes(attribute.String("user_id", userID.String())))
	defer func() { recordSpanResult(span, err); span.End() }()

	var user db.User
	err = q.db.WithContext(ctx).Preload("Rankings.Game").
		Where("id = ?", userID.String()).
		First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, db.ErrUserNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get user profile: %w", err)
	}
	return &user, nil
}

func (q *UserRepository) UpdateUserActivity(
	ctx context.Context, userID uuid.UUID, keyID uint,
) (err error) {
	ctx, span := tracer.Start(ctx, "db.UpdateUserActivity")
	defer func() { recordSpanResult(span, err); span.End() }()

	err = q.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return stampActivity(tx, userID, keyID, time.Now())
	})
	if err != nil {
		return fmt.Errorf("update user activity: %w", err)
	}
	return nil
}

func stampActivity(tx *gorm.DB, userID uuid.UUID, keyID uint, now time.Time) error {
	res := tx.Model(&db.User{}).
		Where("id = ? AND username NOT LIKE ?", userID.String(), likePrefix(db.AnonymisedPrefix)).
		Update("LastSeenAt", now)
	if res.Error != nil {
		return fmt.Errorf("update last seen: %w", res.Error)
	}
	userIsLiveAndKeyKnown := res.RowsAffected > 0 && keyID != 0
	if !userIsLiveAndKeyKnown {
		return nil
	}
	if err := tx.Model(&db.PublicSSHKey{}).Where("id = ?", keyID).Update("LastUsedAt", now).Error; err != nil {
		return fmt.Errorf("update key last used: %w", err)
	}
	return nil
}

func (q *UserRepository) UserMatchHistory(
	ctx context.Context, userID uuid.UUID, limit int,
) (_ []db.MatchParticipant, err error) {
	ctx, span := tracer.Start(ctx, "db.UserMatchHistory",
		trace.WithAttributes(attribute.String("user_id", userID.String()), attribute.Int("limit", limit)))
	defer func() { recordSpanResult(span, err); span.End() }()

	limit = max(limit, 0)

	var history []db.MatchParticipant
	err = q.db.WithContext(ctx).Where("user_id = ?", userID.String()).
		Preload("Match.Game").
		Order("match_id desc").
		Limit(limit).
		Find(&history).Error
	if err != nil {
		return nil, fmt.Errorf("get user match history: %w", err)
	}
	span.SetAttributes(attribute.Int("rows", len(history)))
	return history, nil
}

func (q *UserRepository) DeleteAccount(ctx context.Context, userID uuid.UUID) (err error) {
	ctx, span := tracer.Start(ctx, "db.DeleteAccount",
		trace.WithAttributes(attribute.String("user_id", userID.String())))
	defer func() { recordSpanResult(span, err); span.End() }()
	// After a failure too: a connection lost once COMMIT was sent may have erased the account.
	defer q.invalidateBestPlayers()

	if err = transactRetrying(ctx, q.db, func(tx *gorm.DB) error {
		return eraseUser(tx, userID)
	}); err != nil {
		if errors.Is(err, db.ErrUserNotFound) {
			return db.ErrUserNotFound
		}
		return fmt.Errorf("delete account transaction: %w", err)
	}
	return nil
}

func (q *UserRepository) invalidateBestPlayers() {
	q.bestPlayersCacheMutex.Lock()
	defer q.bestPlayersCacheMutex.Unlock()
	clear(q.bestPlayersCache)
	q.bestPlayersGen++
}

func eraseUser(tx *gorm.DB, userID uuid.UUID) error {
	// Seat lock first, as a ranked finalize takes it; then the users row, which UpdateUserActivity waits on.
	if err := lockSeat(tx, userID); err != nil {
		return err
	}
	if err := lockUserRow(tx, userID); err != nil {
		return err
	}
	if err := hardDeleteKeysAndRankings(tx, userID); err != nil {
		return err
	}
	return anonymise(tx, userID)
}

func lockUserRow(tx *gorm.DB, userID uuid.UUID) error {
	err := tx.Unscoped().Clauses(clause.Locking{Strength: "UPDATE"}).
		Select("id").Where("id = ?", userID.String()).Take(&db.User{}).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return db.ErrUserNotFound
	}
	if err != nil {
		return fmt.Errorf("lock user for erase: %w", err)
	}
	return nil
}

func hardDeleteKeysAndRankings(tx *gorm.DB, userID uuid.UUID) error {
	if err := tx.Unscoped().Where("user_id = ?", userID.String()).Delete(&db.PublicSSHKey{}).Error; err != nil {
		return fmt.Errorf("delete public keys: %w", err)
	}
	if err := tx.Unscoped().Where("user_id = ?", userID.String()).Delete(&db.Ranking{}).Error; err != nil {
		return fmt.Errorf("delete rankings: %w", err)
	}
	return nil
}

func anonymise(tx *gorm.DB, userID uuid.UUID) error {
	anonymised := tx.Unscoped().Model(&db.User{}).Where("id = ?", userID.String()).Updates(map[string]any{
		"username":     db.AnonymisedUsername(userID),
		"last_seen_at": nil,
	})
	if anonymised.Error != nil {
		return fmt.Errorf("anonymise user: %w", anonymised.Error)
	}
	if anonymised.RowsAffected == 0 {
		return db.ErrUserNotFound
	}
	return nil
}

func likePrefix(prefix string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(prefix) + "%"
}
