//go:build integration

package repository_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/repository"
	"github.com/Pieczasz/tty-cards/internal/testutil"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestFinalizeRankedMatchSkipsAnErasedSeat(t *testing.T) {
	t.Parallel()
	gormDB := testutil.SetupTestDB(t)
	ctx := t.Context()
	gameID, ids := antiFarmTable(t, gormDB,
		seat{elo: 1500, played: 10}, seat{elo: 1500, played: 10}, seat{elo: 1500, played: 10})
	erased, second, third := ids[0], ids[1], ids[2]

	users := repository.NewUserRepository(gormDB)
	require.NoError(t, users.DeleteAccount(ctx, erased))

	written, err := repository.NewMatchRepository(gormDB, repository.NewUserRepository(gormDB)).
		FinalizeRankedMatch(ctx, gameRef(antiFarmGame), testutil.FinishOrder(ids...))
	require.NoError(t, err)
	assert.NotContains(t, written, erased, "a rating was reported for a seat nothing was written for")

	assertNeverRanked(t, gormDB, erased, "the finalize re-created the erased account's ranking")

	best, err := users.BestPlayers(ctx, "", 10)
	require.NoError(t, err)
	for _, r := range best {
		assert.NotEqual(t, erased, r.UserID, "the erased account is back on the leaderboard")
	}

	assert.Greater(t, rankingOf(t, gormDB, second, gameID).Elo, rankingOf(t, gormDB, third, gameID).Elo)
	assert.Equal(t, map[uuid.UUID]db.StoredRating{
		second: stored(rankingOf(t, gormDB, second, gameID)), third: stored(rankingOf(t, gormDB, third, gameID)),
	}, written, "the finalize reported what it stored")
	deltas := lastMatchDeltas(t, gormDB)
	assert.Len(t, deltas, 3)
	assert.Zero(t, deltas[erased])
}

func TestFinalizeQueuedBehindAnErasureLeavesTheAccountUnrated(t *testing.T) {
	t.Parallel()
	gormDB := testutil.SetupTestDB(t)
	ctx := t.Context()
	_, ids := antiFarmTable(t, gormDB, seat{elo: 1500, played: 10}, seat{elo: 1500, played: 10})
	erased := ids[0]
	releaseAccount := holdUserRow(t, gormDB, erased)

	errs := make(chan error, 2)
	go func() { errs <- repository.NewUserRepository(gormDB).DeleteAccount(ctx, erased) }()
	awaitBlockedTransactions(t, gormDB, 1)
	go func() {
		errs <- finalizeErr(repository.NewMatchRepository(gormDB, repository.NewUserRepository(gormDB)).
			FinalizeRankedMatch(ctx, gameRef(antiFarmGame), testutil.FinishOrder(ids...)))
	}()
	awaitBlockedTransactions(t, gormDB, 2)
	releaseAccount()
	for range 2 {
		require.NoError(t, <-errs)
	}

	assertNeverRanked(t, gormDB, erased, "a finalize that waited for the erasure rated the erased account again")
}

func assertNeverRanked(t *testing.T, gormDB *gorm.DB, id uuid.UUID, why string) {
	t.Helper()
	var rows int64
	require.NoError(t, gormDB.Unscoped().Model(&db.Ranking{}).Where("user_id = ?", id.String()).Count(&rows).Error)
	assert.Zero(t, rows, why)
}

func holdUserRow(t *testing.T, gormDB *gorm.DB, id uuid.UUID) (release func()) {
	t.Helper()
	holder := gormDB.Begin()
	require.NoError(t, holder.Error)
	t.Cleanup(func() { holder.Rollback() })
	require.NoError(t, holder.Exec("SELECT id FROM users WHERE id = ? FOR UPDATE", id.String()).Error)
	return func() { require.NoError(t, holder.Rollback().Error) }
}

func awaitBlockedTransactions(t *testing.T, gormDB *gorm.DB, want int64) {
	t.Helper()
	require.Eventually(t, func() bool {
		var blocked int64
		err := gormDB.Raw(`SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&blocked).Error
		return err == nil && blocked == want
	}, 10*time.Second, 5*time.Millisecond, "%d transactions never queued on a lock", want)
}

func TestRecordCasualMatchDoesNotWaitOnTheGameRow(t *testing.T) {
	t.Parallel()
	gormDB := testutil.SetupTestDB(t)
	ctx := t.Context()
	u := createUser(t, gormDB, "solo")
	repo := repository.NewMatchRepository(gormDB, repository.NewUserRepository(gormDB))
	require.NoError(t, repo.RecordCasualMatch(ctx, gameRef("Poker"), testutil.FinishOrder(u.ID)))

	holder := gormDB.Begin()
	require.NoError(t, holder.Error)
	t.Cleanup(func() { holder.Rollback() })
	require.NoError(t, holder.Exec(`UPDATE games SET updated_at = now() WHERE slug = 'poker'`).Error)

	quick, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	assert.NoError(t, repo.RecordCasualMatch(quick, gameRef("Poker"), testutil.FinishOrder(u.ID)),
		"a finalize queued behind another transaction's hold on the game row")
}

func TestFinalizeInterruptedMatchChargesOnlyTheLeaver(t *testing.T) {
	t.Parallel()
	gormDB := testutil.SetupTestDB(t)
	ctx := t.Context()
	gameID, ids := antiFarmTable(t, gormDB,
		seat{elo: 1600, played: 10}, seat{elo: 1500, played: 10}, seat{elo: 1500, played: 10})
	first, second, leaver := ids[0], ids[1], ids[2]

	newcomer := createUser(t, gormDB, "newcomer")
	seats := []db.Seat{
		{UserID: first, Place: 1}, {UserID: second, Place: 2}, {UserID: newcomer.ID, Place: 3}, {UserID: leaver, Place: 4, Left: true},
	}

	written, err := repository.NewMatchRepository(gormDB, repository.NewUserRepository(gormDB)).FinalizeInterruptedMatch(
		ctx, gameRef(antiFarmGame), seats)
	require.NoError(t, err)

	for id, was := range map[uuid.UUID]uint32{first: 1600, second: 1500} {
		r := rankingOf(t, gormDB, id, gameID)
		assert.Equal(t, was, r.Elo, "a seated rating moved")
		assert.Equal(t, uint64(10), r.MatchesPlayed, "a seated player was counted for an unfinished match")
	}
	assertNeverRanked(t, gormDB, newcomer.ID, "the seated newcomer was seeded onto the leaderboard")

	quit := rankingOf(t, gormDB, leaver, gameID)
	assert.Less(t, quit.Elo, uint32(1500), "the leaver quit for free")
	assert.Equal(t, uint64(11), quit.MatchesPlayed, "the leaver's rated loss is a match played")
	assert.Equal(t, map[uuid.UUID]db.StoredRating{leaver: stored(quit)}, written, "only the leaver's row was written")

	deltas := lastMatchDeltas(t, gormDB)
	assert.Zero(t, deltas[first])
	assert.Zero(t, deltas[second])
	assert.Equal(t, int(quit.Elo)-1500, deltas[leaver], "history disagrees with the rating")

	var match db.Match
	require.NoError(t, gormDB.Order("id DESC").First(&match).Error)
	assert.True(t, match.Ranked, "a match that moved a rating is ranked history")
	assertNobodyPlaced(t, gormDB, match.ID, len(seats))
}

func assertNobodyPlaced(t *testing.T, gormDB *gorm.DB, matchID uint, seats int) {
	t.Helper()
	var placements []int
	require.NoError(t, gormDB.Model(&db.MatchParticipant{}).Where("match_id = ?", matchID).Pluck("placement", &placements).Error)
	assert.Equal(t, slices.Repeat([]int{db.Unplaced}, seats), placements, "an unfinished match placed somebody")
}

func TestRecordCasualMatchKeepsAnInterruptedMatchUnplaced(t *testing.T) {
	t.Parallel()
	gormDB := testutil.SetupTestDB(t)
	_, ids := antiFarmTable(t, gormDB, seat{elo: 1500, played: 10}, seat{elo: 1500, played: 10})

	require.NoError(t, repository.NewMatchRepository(gormDB, repository.NewUserRepository(gormDB)).
		RecordCasualMatch(t.Context(), gameRef(antiFarmGame), db.WithoutPlaces(testutil.FinishOrder(ids...))))

	var match db.Match
	require.NoError(t, gormDB.Order("id DESC").First(&match).Error)
	assertNobodyPlaced(t, gormDB, match.ID, 2)
}

func TestFinalizeInterruptedMatchChargesEveryLeaverAndPaysNone(t *testing.T) {
	t.Parallel()
	gormDB := testutil.SetupTestDB(t)
	ctx := t.Context()
	gameID, ids := antiFarmTable(t, gormDB,
		seat{elo: 1500, played: 10}, seat{elo: 1900, played: 10}, seat{elo: 1100, played: 10})

	require.NoError(t, finalizeErr(repository.NewMatchRepository(gormDB, repository.NewUserRepository(gormDB)).FinalizeInterruptedMatch(
		ctx, gameRef(antiFarmGame), []db.Seat{
			{UserID: ids[0], Place: 1}, {UserID: ids[1], Place: 2, Left: true}, {UserID: ids[2], Place: 2, Left: true},
		})))

	assert.Equal(t, []uint32{1500, 1885, 1099}, eloOfEach(t, gormDB, gameID, ids),
		"the seat that stayed is not written; each leaver pays it and the two exchange nothing")
}

func TestFinalizeInterruptedMatchWithNobodyToChargeMovesNoRating(t *testing.T) {
	t.Parallel()
	gormDB := testutil.SetupTestDB(t)
	gameID, ids := antiFarmTable(t, gormDB, seat{elo: 1600, played: 10}, seat{elo: 1400, played: 10})

	require.NoError(t, finalizeErr(repository.NewMatchRepository(gormDB, repository.NewUserRepository(gormDB)).FinalizeInterruptedMatch(
		t.Context(), gameRef(antiFarmGame), testutil.FinishOrder(ids...))))

	for id, was := range map[uuid.UUID]uint32{ids[0]: 1600, ids[1]: 1400} {
		r := rankingOf(t, gormDB, id, gameID)
		assert.Equal(t, was, r.Elo, "a seated rating moved")
		assert.Equal(t, uint64(10), r.MatchesPlayed, "a seated player was counted for an unfinished match")
	}
	assert.Equal(t, map[uuid.UUID]int{ids[0]: 0, ids[1]: 0}, lastMatchDeltas(t, gormDB),
		"the history is still written, with nothing paid")

	var match db.Match
	require.NoError(t, gormDB.Order("id DESC").First(&match).Error)
	assert.False(t, match.Ranked, "a match that moved no rating is not ranked history")
}

func TestFinalizeInterruptedMatchWithNobodyToChargeDoesNotDampTheNextMatch(t *testing.T) {
	t.Parallel()
	gormDB := testutil.SetupTestDB(t)
	repo := repository.NewMatchRepository(gormDB, repository.NewUserRepository(gormDB))
	gameID, ids := antiFarmTable(t, gormDB, seat{elo: 1500, played: 10}, seat{elo: 1500, played: 10})

	for range 3 {
		require.NoError(t, finalizeErr(repo.FinalizeInterruptedMatch(
			t.Context(), gameRef(antiFarmGame), testutil.FinishOrder(ids...))))
	}
	require.NoError(t, finalizeErr(repo.FinalizeRankedMatch(t.Context(), gameRef(antiFarmGame), testutil.FinishOrder(ids...))))

	assert.Greater(t, rankingOf(t, gormDB, ids[0], gameID).Elo, uint32(1500), "the winner was damped")
}
