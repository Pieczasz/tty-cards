//go:build integration

package repository_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/repository"
	"github.com/Pieczasz/tty-cards/internal/testutil"

	"uuid"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

var errInjected = errors.New("injected fault")

type hookKey struct{}

type statementHook struct {
	fragment string
	run      func(tx *gorm.DB)
}

func withHook(ctx context.Context, fragment string, run func(tx *gorm.DB)) context.Context {
	return context.WithValue(ctx, hookKey{}, statementHook{fragment: fragment, run: run})
}

func failAt(ctx context.Context, fragment string) context.Context {
	return withHook(ctx, fragment, func(tx *gorm.DB) { _ = tx.AddError(errInjected) })
}

func installStatementHooks(t *testing.T, database *gorm.DB) {
	t.Helper()
	hook := func(tx *gorm.DB) {
		h, ok := tx.Statement.Context.Value(hookKey{}).(statementHook)
		if ok && strings.Contains(tx.Statement.SQL.String(), h.fragment) {
			h.run(tx)
		}
	}
	cb := database.Callback()
	require.NoError(t, cb.Create().After("gorm:create").Register("test:hook", hook))
	require.NoError(t, cb.Query().After("gorm:query").Register("test:hook", hook))
	require.NoError(t, cb.Update().After("gorm:update").Register("test:hook", hook))
	require.NoError(t, cb.Delete().After("gorm:delete").Register("test:hook", hook))
	require.NoError(t, cb.Raw().After("gorm:raw").Register("test:hook", hook))
}

type finalizeSnapshot struct {
	gameName     string
	rankings     []db.Ranking
	participants int64
}

func snapshotFinalize(t *testing.T, database *gorm.DB, slug string, ids []uuid.UUID) finalizeSnapshot {
	t.Helper()
	var s finalizeSnapshot
	require.NoError(t, database.Model(&db.Game{}).Where("slug = ?", slug).Pluck("name", &s.gameName).Error)
	require.NoError(t, database.Select("user_id", "game_id", "elo", "matches_played").
		Where("user_id IN ?", uuidStrings(ids)).Order("user_id").Find(&s.rankings).Error)
	require.NoError(t, database.Model(&db.MatchParticipant{}).
		Where("user_id IN ?", uuidStrings(ids)).Count(&s.participants).Error)
	return s
}

func uuidStrings(ids []uuid.UUID) []string {
	out := make([]string, len(ids))
	for i, id := range ids {
		out[i] = id.String()
	}
	return out
}

func TestFinalizeFailureAtAnyStepWritesNothing(t *testing.T) {
	t.Parallel()
	database := testutil.SetupTestDB(t)
	installStatementHooks(t, database)
	matches := repository.NewMatchRepository(database)

	tests := []struct {
		fragment string
		want     string
	}{
		{`FROM "games" WHERE slug`, "find game"},
		{`INSERT INTO "games"`, "create game"},
		{`pg_advisory_xact_lock`, "lock seat key"},
		{`FROM "users" WHERE id IN`, "query seat accounts"},
		{`UPDATE "rankings" SET "deleted_at"`, "revive rankings"},
		{`INSERT INTO "rankings"`, "seed rankings"},
		{`FOR UPDATE`, "fetch rankings"},
		{`matches.ranked`, "query recent pairings"},
		{`FROM "match_participants" WHERE match_id IN`, "query pairing participants"},
		{`UPDATE "rankings" SET "elo"`, "update ranking"},
		{`INSERT INTO "matches"`, "create match"},
	}
	for i, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			slug := fmt.Sprintf("fault_%d", i)
			ids := make([]uuid.UUID, 0, 2)
			for seat := range 2 {
				u := &db.User{Username: fmt.Sprintf("f%d_%d", i, seat)}
				require.NoError(t, database.Create(u).Error)
				ids = append(ids, u.ID)
			}
			require.NoError(t, finalizeErr(matches.FinalizeRankedMatch(ctx, db.GameRef{Slug: slug, Name: "Before"}, testutil.FinishOrder(ids...))))
			before := snapshotFinalize(t, database, slug, ids)

			err := finalizeErr(matches.FinalizeRankedMatch(failAt(ctx, tt.fragment), db.GameRef{Slug: slug, Name: "After"}, testutil.FinishOrder(ids...)))
			require.ErrorIs(t, err, errInjected)
			require.ErrorContains(t, err, "finalize ranked match: "+tt.want)
			assert.Equal(t, before, snapshotFinalize(t, database, slug, ids), "a failed finalize left a write behind")
		})
	}
}

func abortAt(ctx context.Context, fragment, code string, aborts int32, ran *atomic.Int32) context.Context {
	return withHook(ctx, fragment, func(tx *gorm.DB) {
		if ran.Add(1) <= aborts {
			_ = tx.AddError(&pgconn.PgError{Code: code})
		}
	})
}

func seatPair(t *testing.T, database *gorm.DB, prefix string) []uuid.UUID {
	t.Helper()
	ids := make([]uuid.UUID, 0, 2)
	for seat := range 2 {
		u := &db.User{Username: fmt.Sprintf("%s_%d", prefix, seat)}
		require.NoError(t, database.Create(u).Error)
		ids = append(ids, u.ID)
	}
	return ids
}

func TestFinalizeIsNotRepeatedOnceCommitWasSent(t *testing.T) {
	t.Parallel()
	database := testutil.SetupTestDB(t)
	installStatementHooks(t, database)
	loseTheConnectionAtCommit(t, database)
	ids := seatPair(t, database, "commit")
	var ran atomic.Int32
	limited, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	ctx := withHook(limited, `INSERT INTO "matches"`, func(*gorm.DB) { ran.Add(1) })

	err := repository.NewMatchRepository(database).
		RecordCasualMatch(ctx, db.GameRef{Slug: "commit", Name: "Commit"}, testutil.FinishOrder(ids...))

	pgErr, ok := errors.AsType[*pgconn.PgError](err)
	require.True(t, ok, "got %v", err)
	assert.Equal(t, "57P01", pgErr.Code)
	assert.Equal(t, int32(1), ran.Load(), "a match whose commit may have succeeded was written again")
}

func loseTheConnectionAtCommit(t *testing.T, database *gorm.DB) {
	t.Helper()
	require.NoError(t, database.Exec(`CREATE FUNCTION lose_commit() RETURNS trigger LANGUAGE plpgsql AS
		$$ BEGIN RAISE EXCEPTION 'terminating connection' USING ERRCODE = '57P01'; END $$`).Error)
	require.NoError(t, database.Exec(`CREATE CONSTRAINT TRIGGER lose_commit AFTER INSERT ON matches
		DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION lose_commit()`).Error)
}

func TestFinalizeRetriesATransactionPostgresAborted(t *testing.T) {
	t.Parallel()
	database := testutil.SetupTestDB(t)
	installStatementHooks(t, database)
	matches := repository.NewMatchRepository(database)

	for i, code := range []string{"40P01", "40001", "57P01"} {
		t.Run(code, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			clean := seatPair(t, database, fmt.Sprintf("clean%d", i))
			ref := db.GameRef{Slug: fmt.Sprintf("retry_clean_%d", i), Name: "Retry"}
			require.NoError(t, finalizeErr(matches.FinalizeRankedMatch(ctx, ref, testutil.FinishOrder(clean...))))
			want := snapshotFinalize(t, database, ref.Slug, clean)

			ids := seatPair(t, database, fmt.Sprintf("retry%d", i))
			ref.Slug = fmt.Sprintf("retry_%d", i)
			var ran atomic.Int32
			written, err := matches.FinalizeRankedMatch(abortAt(ctx, `INSERT INTO "matches"`, code, 1, &ran), ref, testutil.FinishOrder(ids...))
			require.NoError(t, err)
			require.Equal(t, int32(2), ran.Load(), "the aborted finalize was not run again")

			got := snapshotFinalize(t, database, ref.Slug, ids)
			assert.Equal(t, want.participants, got.participants, "one history row per seat")
			require.Len(t, got.rankings, len(want.rankings))
			for seat := range got.rankings {
				assert.Equal(t, want.rankings[seat].Elo, got.rankings[seat].Elo, "seat %d", seat)
				assert.Equal(t, uint64(1), got.rankings[seat].MatchesPlayed, "seat %d", seat)
				assert.Equal(t, got.rankings[seat].Elo, written[got.rankings[seat].UserID], "seat %d: what the retry reported", seat)
			}
			assert.Len(t, written, len(ids))
		})
	}

	t.Run("a casual match", func(t *testing.T) {
		t.Parallel()
		ids := seatPair(t, database, "retrycasual")
		var ran atomic.Int32
		ctx := abortAt(t.Context(), `INSERT INTO "matches"`, "40P01", 1, &ran)
		require.NoError(t, matches.RecordCasualMatch(ctx, db.GameRef{Slug: "retry_casual", Name: "Retry"}, testutil.FinishOrder(ids...)))
		assert.Equal(t, int64(2), snapshotFinalize(t, database, "retry_casual", ids).participants)
	})

	t.Run("gives up after three aborts in a row", func(t *testing.T) {
		t.Parallel()
		ids := seatPair(t, database, "retrylost")
		var ran atomic.Int32
		ctx := abortAt(t.Context(), `INSERT INTO "matches"`, "40P01", 1000, &ran)
		err := finalizeErr(matches.FinalizeRankedMatch(ctx, db.GameRef{Slug: "retry_lost", Name: "Retry"}, testutil.FinishOrder(ids...)))
		var pgErr *pgconn.PgError
		require.ErrorAs(t, err, &pgErr)
		assert.Equal(t, int32(3), ran.Load())
	})

	t.Run("does not retry any other failure", func(t *testing.T) {
		t.Parallel()
		ids := seatPair(t, database, "retryother")
		var ran atomic.Int32
		ctx := withHook(t.Context(), `INSERT INTO "matches"`, func(tx *gorm.DB) {
			ran.Add(1)
			_ = tx.AddError(errInjected)
		})
		err := finalizeErr(matches.FinalizeRankedMatch(ctx, db.GameRef{Slug: "retry_other", Name: "Retry"}, testutil.FinishOrder(ids...)))
		require.ErrorIs(t, err, errInjected)
		assert.Equal(t, int32(1), ran.Load())
	})
}

func TestRecordCasualMatchReportsAFailedGameLookup(t *testing.T) {
	t.Parallel()
	database := testutil.SetupTestDB(t)
	installStatementHooks(t, database)
	u := &db.User{Username: "casual"}
	require.NoError(t, database.Create(u).Error)

	err := repository.NewMatchRepository(database).
		RecordCasualMatch(failAt(t.Context(), `FROM "games"`), gameRef("Poker"), testutil.FinishOrder(u.ID))
	require.ErrorIs(t, err, errInjected)
	assert.ErrorContains(t, err, "record casual match: find game")
}

func TestDeleteAccountFailureAtAnyStepErasesNothing(t *testing.T) {
	t.Parallel()
	database := testutil.SetupTestDB(t)
	installStatementHooks(t, database)
	users := repository.NewUserRepository(database)

	tests := []struct {
		fragment string
		want     string
	}{
		{`pg_advisory_xact_lock`, "lock seat key"},
		{`DELETE FROM "public_keys"`, "delete public keys"},
		{`DELETE FROM "rankings"`, "delete rankings"},
		{`UPDATE "users" SET`, "anonymise user"},
	}
	for i, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			name := fmt.Sprintf("erase_%d", i)
			user, _, err := users.RegisterUserWithSSHKey(ctx, name, "fp_"+name)
			require.NoError(t, err)

			err = users.DeleteAccount(failAt(ctx, tt.fragment), user.ID)
			require.ErrorIs(t, err, errInjected)
			require.ErrorContains(t, err, "delete account transaction: "+tt.want)

			still, key, err := users.LoadUserByFingerprint(ctx, "fp_"+name)
			require.NoError(t, err)
			require.NotNil(t, key, "the failed erasure removed the key")
			assert.Equal(t, name, still.Username, "the failed erasure anonymised the account")
		})
	}
}

func TestRegisterFailureAtAnyStepCreatesNothing(t *testing.T) {
	t.Parallel()
	database := testutil.SetupTestDB(t)
	installStatementHooks(t, database)
	users := repository.NewUserRepository(database)

	tests := []struct {
		fragment string
		want     string
	}{
		{`lower(username)`, "check username"},
		{`FROM "public_keys" WHERE fingerprint`, "check fingerprint"},
		{`INSERT INTO "users"`, "create user"},
		{`INSERT INTO "public_keys"`, "create public key"},
	}
	for i, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			t.Parallel()
			name := fmt.Sprintf("reg_%d", i)
			_, _, err := users.RegisterUserWithSSHKey(failAt(t.Context(), tt.fragment), name, "fp_"+name)
			require.ErrorIs(t, err, errInjected)
			require.ErrorContains(t, err, "register user transaction: "+tt.want)
			assertNoUser(t, database, name)
		})
	}
}

func TestRegisterLosingTheRaceAfterItsCheck(t *testing.T) {
	t.Parallel()
	database := testutil.SetupTestDB(t)
	installStatementHooks(t, database)
	users := repository.NewUserRepository(database)
	ctx := t.Context()

	t.Run("to the same name", func(t *testing.T) {
		t.Parallel()
		racing := withHook(ctx, `lower(username)`, func(*gorm.DB) {
			_, _, err := users.RegisterUserWithSSHKey(ctx, "Race_Name", "fp_race_winner")
			require.NoError(t, err)
		})
		_, _, err := users.RegisterUserWithSSHKey(racing, "race_name", "fp_race_loser")
		require.ErrorIs(t, err, db.ErrUsernameTaken)
	})

	t.Run("to the same key", func(t *testing.T) {
		t.Parallel()
		racing := withHook(ctx, `FROM "public_keys" WHERE fingerprint`, func(*gorm.DB) {
			_, _, err := users.RegisterUserWithSSHKey(ctx, "key_winner", "fp_race_key")
			require.NoError(t, err)
		})
		_, _, err := users.RegisterUserWithSSHKey(racing, "key_loser", "fp_race_key")
		require.ErrorIs(t, err, db.ErrKeyAlreadyRegistered)
		assertNoUser(t, database, "key_loser")
	})
}

func assertNoUser(t *testing.T, database *gorm.DB, name string) {
	t.Helper()
	var n int64
	require.NoError(t, database.Unscoped().Model(&db.User{}).Where("username = ?", name).Count(&n).Error)
	assert.Zero(t, n, "a failed registration left the account %q behind", name)
}

func TestUpdateUserActivityReportsAFailedKeyStamp(t *testing.T) {
	t.Parallel()
	database := testutil.SetupTestDB(t)
	installStatementHooks(t, database)
	users := repository.NewUserRepository(database)
	user, key, err := users.RegisterUserWithSSHKey(t.Context(), "stamp", "fp_stamp")
	require.NoError(t, err)

	err = users.UpdateUserActivity(failAt(t.Context(), `UPDATE "public_keys"`), user.ID, key.ID)
	require.ErrorIs(t, err, errInjected)
	assert.ErrorContains(t, err, "update key last used")
}
