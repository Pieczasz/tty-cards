//go:build integration

package repository_test

import (
	"context"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/repository"
	"github.com/Pieczasz/tty-cards/internal/testutil"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func holdRankingsQueries(t *testing.T, database *gorm.DB) (entered <-chan struct{}, release func(), reads *atomic.Int32) {
	t.Helper()
	in := make(chan struct{}, 64)
	gate := make(chan struct{})
	var count atomic.Int32
	require.NoError(t, database.Callback().Query().After("gorm:query").Register("test:hold_rankings", func(tx *gorm.DB) {
		if tx.Statement.Table != "rankings" {
			return
		}
		count.Add(1)
		in <- struct{}{}
		<-gate
	}))
	release = sync.OnceFunc(func() { close(gate) })
	t.Cleanup(release)
	return in, release, &count
}

func awaitFlightWaiters(t *testing.T, testName string, want int) {
	t.Helper()
	require.Eventually(t, func() bool { return flightWaiters(testName) >= want }, 30*time.Second, time.Millisecond,
		"the callers never queued behind the first read")
}

func flightWaiters(testName string) int {
	waiting := 0
	for stack := range strings.SplitSeq(allGoroutineStacks(), "\n\n") {
		if strings.Contains(stack, testName) &&
			strings.Contains(stack, "singleflight.(*Group).Do(") &&
			strings.Contains(stack, "sync.(*WaitGroup).Wait(") {
			waiting++
		}
	}
	return waiting
}

func allGoroutineStacks() string {
	buf := make([]byte, 1<<20)
	for {
		n := runtime.Stack(buf, true)
		if n < len(buf) {
			return string(buf[:n])
		}
		buf = make([]byte, 2*len(buf))
	}
}

func seedLeaderboard(t *testing.T, database *gorm.DB, names ...string) []*db.User {
	t.Helper()
	game := &db.Game{Slug: "board", Name: "Board"}
	require.NoError(t, database.Create(game).Error)
	users := make([]*db.User, 0, len(names))
	for _, name := range names {
		u := createUser(t, database, name)
		require.NoError(t, database.Create(&db.Ranking{UserID: u.ID, GameID: game.ID, Elo: 1600, MatchesPlayed: 9}).Error)
		users = append(users, u)
	}
	return users
}

func TestUserRepository_BestPlayersDoesNotRecacheAnErasedRow(t *testing.T) {
	t.Parallel()
	database := testutil.SetupTestDB(t)
	repo := repository.NewUserRepository(database)
	ctx := t.Context()
	users := seedLeaderboard(t, database, "erased", "kept")
	entered, release, _ := holdRankingsQueries(t, database)

	slow := make(chan error, 1)
	go func() {
		_, err := repo.BestPlayers(ctx, "", 10)
		slow <- err
	}()
	<-entered

	require.NoError(t, repo.DeleteAccount(ctx, users[0].ID))
	release()
	require.NoError(t, <-slow)

	best, err := repo.BestPlayers(ctx, "", 10)
	require.NoError(t, err)
	for _, r := range best {
		assert.NotEqual(t, users[0].ID, r.UserID, "the erased account was re-cached by a read that started before the erasure")
	}
}

func TestUserRepository_BestPlayersIsReadAgainAfterAnErasureWhoseCommitMayHaveSucceeded(t *testing.T) {
	t.Parallel()
	database := testutil.SetupTestDB(t)
	repo := repository.NewUserRepository(database)
	users := seedLeaderboard(t, database, "erased", "kept")
	_, release, reads := holdRankingsQueries(t, database)
	release()
	_, err := repo.BestPlayers(t.Context(), "", 10)
	require.NoError(t, err)
	loseTheConnectionAtCommit(t, database, "UPDATE ON users")

	require.ErrorContains(t, repo.DeleteAccount(t.Context(), users[0].ID), "57P01")

	_, err = repo.BestPlayers(t.Context(), "", 10)
	require.NoError(t, err)
	assert.Equal(t, int32(2), reads.Load(), "a name that may be erased is still served from the cache")
}

func TestUserRepository_BestPlayersSharesOneQueryPerMiss(t *testing.T) {
	t.Parallel()
	database := testutil.SetupTestDB(t)
	repo := repository.NewUserRepository(database)
	ctx := t.Context()
	seedLeaderboard(t, database, "one", "two")
	entered, release, reads := holdRankingsQueries(t, database)

	const callers = 8
	var wg sync.WaitGroup
	errs := make(chan error, callers)
	for range callers {
		wg.Go(func() {
			best, err := repo.BestPlayers(ctx, "", 10)
			if err == nil && len(best) != 2 {
				err = assert.AnError
			}
			errs <- err
		})
	}
	<-entered
	awaitFlightWaiters(t, "TestUserRepository_BestPlayersSharesOneQueryPerMiss", callers-1)
	release()
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}
	assert.Equal(t, int32(1), reads.Load(), "concurrent misses each ran their own query")
}

func TestUserRepository_BestPlayersSurvivesTheFirstCallerLeaving(t *testing.T) {
	t.Parallel()
	database := testutil.SetupTestDB(t)
	repo := repository.NewUserRepository(database)
	seedLeaderboard(t, database, "one", "two")
	entered, gate := make(chan struct{}, 1), make(chan struct{})
	require.NoError(t, database.Callback().Query().Before("gorm:query").Register("test:hold_before", func(tx *gorm.DB) {
		if tx.Statement.Table == "rankings" {
			entered <- struct{}{}
			<-gate
		}
	}))

	first, leave := context.WithCancel(t.Context())
	go func() { _, _ = repo.BestPlayers(first, "", 10) }()
	<-entered
	waiter := make(chan error, 1)
	go func() {
		_, err := repo.BestPlayers(t.Context(), "", 10)
		waiter <- err
	}()
	awaitFlightWaiters(t, "TestUserRepository_BestPlayersSurvivesTheFirstCallerLeaving", 1)

	leave()
	close(gate)

	assert.NoError(t, <-waiter, "one player closing the leaderboard failed it for everybody waiting on the same read")
}

func TestUserRepository_BestPlayersShowsARankedResultAtOnce(t *testing.T) {
	t.Parallel()
	for _, interrupted := range []bool{false, true} {
		t.Run(map[bool]string{false: "finished", true: "interrupted"}[interrupted], func(t *testing.T) {
			t.Parallel()
			database := testutil.SetupTestDB(t)
			board := repository.NewUserRepository(database)
			matches := repository.NewMatchRepository(database, board)
			ctx := t.Context()
			users := seedLeaderboard(t, database, "winner", "loser")
			_, err := board.BestPlayers(ctx, "board", 10)
			require.NoError(t, err)

			finalize := matches.FinalizeRankedMatch
			if interrupted {
				finalize = matches.FinalizeInterruptedMatch
			}
			written, err := finalize(ctx, db.GameRef{Slug: "board", Name: "Board"}, []db.Seat{
				{UserID: users[0].ID, Place: 1}, {UserID: users[1].ID, Place: 2, Left: true},
			})
			require.NoError(t, err)

			best, err := board.BestPlayers(ctx, "board", 10)
			require.NoError(t, err)
			require.NotEmpty(t, best)
			for _, r := range best {
				if want, ok := written[r.UserID]; ok {
					assert.Equal(t, want, stored(r), "the leaderboard still serves the rating from before the match")
				}
			}
		})
	}
}

func TestUserRepository_BestPlayersServesTheLongestPageFromTheCache(t *testing.T) {
	t.Parallel()
	database := testutil.SetupTestDB(t)
	repo := repository.NewUserRepository(database)
	seedLeaderboard(t, database, "one", "two")
	_, release, reads := holdRankingsQueries(t, database)
	release()

	for range 2 {
		_, err := repo.BestPlayers(t.Context(), "", db.MaxLeaderboardRows)
		require.NoError(t, err)
	}

	assert.Equal(t, int32(1), reads.Load(), "the longest page a caller may ask for is read from the database every time")
}
