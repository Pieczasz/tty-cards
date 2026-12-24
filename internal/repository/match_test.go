//go:build integration

package repository_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/elo"
	"github.com/Pieczasz/tty-cards/internal/rating"
	"github.com/Pieczasz/tty-cards/internal/repository"
	"github.com/Pieczasz/tty-cards/internal/testutil"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

const (
	antiFarmGame = "Poker"
	antiFarmSlug = "poker"
)

func gameRef(name string) db.GameRef {
	return db.GameRef{Slug: strings.ToLower(strings.ReplaceAll(name, " ", "_")), Name: name}
}

func finalizeErr(_ map[uuid.UUID]db.StoredRating, err error) error { return err }

func createUser(t *testing.T, gormDB *gorm.DB, name string) *db.User {
	t.Helper()
	u := &db.User{Username: name}
	require.NoError(t, gormDB.Create(u).Error)
	return u
}

func TestMatchRepositoryRecordCasualMatch(t *testing.T) {
	t.Parallel()
	gormDB := testutil.SetupTestDB(t)

	u1 := createUser(t, gormDB, "player1")
	u2 := createUser(t, gormDB, "player2")

	repo := repository.NewMatchRepository(gormDB, repository.NewUserRepository(gormDB))
	ctx := t.Context()

	require.NoError(t, repo.RecordCasualMatch(ctx, gameRef("Crazy Eights"), testutil.FinishOrder(u1.ID, u2.ID)))

	var match db.Match
	require.NoError(t, gormDB.Preload("Participants").First(&match).Error)
	assert.False(t, match.Ranked, "a casual match is recorded without changing Elo")
	assert.Len(t, match.Participants, 2)

	var game db.Game
	require.NoError(t, gormDB.Where("name = ?", "Crazy Eights").First(&game).Error)
	assert.Equal(t, game.ID, match.GameID, "the game row is created on first sight")

	var rankings int64
	require.NoError(t, gormDB.Model(&db.Ranking{}).Count(&rankings).Error)
	assert.Zero(t, rankings)
}

func TestMatchRepositoryRecordCasualMatchKeepsSharedPlaces(t *testing.T) {
	t.Parallel()
	gormDB := testutil.SetupTestDB(t)
	users := make([]uuid.UUID, 3)
	for i := range users {
		u := createUser(t, gormDB, fmt.Sprintf("tied%d", i))
		users[i] = u.ID
	}
	ctx := t.Context()

	require.NoError(t, repository.NewMatchRepository(gormDB, repository.NewUserRepository(gormDB)).
		RecordCasualMatch(ctx, gameRef("Poker"), []db.Seat{
			{UserID: users[0], Place: 1}, {UserID: users[1], Place: 1}, {UserID: users[2], Place: 3},
		}))

	profiles := repository.NewUserRepository(gormDB)
	for i, want := range []int{1, 1, 3} {
		history, err := profiles.UserMatchHistory(ctx, users[i], 10)
		require.NoError(t, err)
		require.Len(t, history, 1)
		assert.Equal(t, want, history[0].Placement, "seat %d", i)
	}
}

func TestMatchRepositoryReusesTheGameRow(t *testing.T) {
	t.Parallel()
	gormDB := testutil.SetupTestDB(t)

	u := createUser(t, gormDB, "solo")

	repo := repository.NewMatchRepository(gormDB, repository.NewUserRepository(gormDB))
	ctx := t.Context()

	require.NoError(t, repo.RecordCasualMatch(ctx, gameRef("Poker"), testutil.FinishOrder(u.ID)))
	require.NoError(t, repo.RecordCasualMatch(ctx, gameRef("Poker"), testutil.FinishOrder(u.ID)))

	var games []db.Game
	require.NoError(t, gormDB.Where("name = ?", "Poker").Find(&games).Error)
	require.Len(t, games, 1, "the second match must reuse the first game row")

	var matches int64
	require.NoError(t, gormDB.Model(&db.Match{}).Where("game_id = ?", games[0].ID).Count(&matches).Error)
	assert.Equal(t, int64(2), matches)
}

func stored(r db.Ranking) db.StoredRating {
	return db.StoredRating{Elo: r.Elo, MatchesPlayed: r.MatchesPlayed}
}

func TestMatchRepositoryFinalizeRankedMatch(t *testing.T) {
	t.Parallel()
	gormDB := testutil.SetupTestDB(t)

	u1 := createUser(t, gormDB, "final1")
	u2 := createUser(t, gormDB, "final2")

	repo := repository.NewMatchRepository(gormDB, repository.NewUserRepository(gormDB))
	ctx := t.Context()

	written, err := repo.FinalizeRankedMatch(ctx, gameRef("Crazy Eights"), testutil.FinishOrder(u1.ID, u2.ID))
	require.NoError(t, err)

	var game db.Game
	require.NoError(t, gormDB.Where("name = ?", "Crazy Eights").First(&game).Error)

	var matchCount int64
	require.NoError(t, gormDB.Model(&db.Match{}).Where("game_id = ?", game.ID).Count(&matchCount).Error)
	assert.Equal(t, int64(1), matchCount)

	var r1, r2 db.Ranking
	require.NoError(t, gormDB.Where("user_id = ? AND game_id = ?", u1.ID.String(), game.ID).First(&r1).Error)
	require.NoError(t, gormDB.Where("user_id = ? AND game_id = ?", u2.ID.String(), game.ID).First(&r2).Error)
	assert.Greater(t, r1.Elo, uint32(elo.DefaultRating))
	assert.Equal(t, map[uuid.UUID]db.StoredRating{u1.ID: stored(r1), u2.ID: stored(r2)}, written,
		"the finalize reported what it stored")
}

func TestMatchRepositoryRejectsUnknownUsers(t *testing.T) {
	t.Parallel()
	gormDB := testutil.SetupTestDB(t)
	repo := repository.NewMatchRepository(gormDB, repository.NewUserRepository(gormDB))
	ctx := t.Context()

	require.NoError(t, repo.RecordCasualMatch(ctx, gameRef("Poker"), nil), "no players is a no-op")
	require.Error(t, repo.RecordCasualMatch(ctx, gameRef("Poker"), testutil.FinishOrder(uuid.New(), uuid.New())),
		"the participants foreign key must reject users that do not exist")
}

func TestMatchRepositoryRejectsDuplicateUserIDs(t *testing.T) {
	t.Parallel()
	gormDB := testutil.SetupTestDB(t)

	u := createUser(t, gormDB, "twice")

	repo := repository.NewMatchRepository(gormDB, repository.NewUserRepository(gormDB))
	ctx := t.Context()

	require.ErrorContains(t, finalizeErr(repo.FinalizeRankedMatch(ctx, gameRef("Poker"), testutil.FinishOrder(u.ID, u.ID))),
		"duplicate user id")
	require.ErrorContains(t, repo.RecordCasualMatch(ctx, gameRef("Poker"), testutil.FinishOrder(u.ID, u.ID)),
		"duplicate user id")

	var matches int64
	require.NoError(t, gormDB.Model(&db.Match{}).Count(&matches).Error)
	assert.Zero(t, matches, "the duplicate is rejected before anything is written")
}

func TestMatchRepositoryConcurrentFinalizeFirstEverMatch(t *testing.T) {
	t.Parallel()
	gormDB := testutil.SetupTestDB(t)

	u1 := createUser(t, gormDB, "fresh1")
	u2 := createUser(t, gormDB, "fresh2")

	repo := repository.NewMatchRepository(gormDB, repository.NewUserRepository(gormDB))

	const workers = 4
	errs := make(chan error, workers)
	start := make(chan struct{})
	for range workers {
		go func() {
			<-start
			errs <- finalizeErr(repo.FinalizeRankedMatch(t.Context(), gameRef("Poker"), testutil.FinishOrder(u1.ID, u2.ID)))
		}()
	}
	close(start)
	for range workers {
		require.NoError(t, <-errs, "a first-ever ranking must not lose the match to a write conflict")
	}

	var matches int64
	require.NoError(t, gormDB.Model(&db.Match{}).Count(&matches).Error)
	assert.Equal(t, int64(workers), matches, "every finalize has to leave history behind")

	var rankings int64
	require.NoError(t, gormDB.Model(&db.Ranking{}).Count(&rankings).Error)
	assert.Equal(t, int64(2), rankings, "one ranking row per player, not one per match")
}

func TestMatchRepositoryConcurrentFinalizeMatchesSequential(t *testing.T) {
	t.Parallel()
	const rounds = 2

	elos := func(t *testing.T, concurrent bool) (uint32, uint32) {
		t.Helper()
		gormDB := testutil.SetupTestDB(t)

		u1 := createUser(t, gormDB, "seq1")
		u2 := createUser(t, gormDB, "seq2")

		repo := repository.NewMatchRepository(gormDB, repository.NewUserRepository(gormDB))
		ctx := t.Context()

		require.NoError(t, finalizeErr(repo.FinalizeRankedMatch(ctx, gameRef("Poker"), testutil.FinishOrder(u1.ID, u2.ID))))

		run := func() error {
			return finalizeErr(repo.FinalizeRankedMatch(ctx, gameRef("Poker"), testutil.FinishOrder(u1.ID, u2.ID)))
		}
		if concurrent {
			errs := make(chan error, rounds)
			start := make(chan struct{})
			for range rounds {
				go func() {
					<-start
					errs <- run()
				}()
			}
			close(start)
			for range rounds {
				require.NoError(t, <-errs)
			}
		} else {
			for range rounds {
				require.NoError(t, run())
			}
		}

		var got []db.Ranking
		require.NoError(t, gormDB.Where("user_id IN ?", []string{u1.ID.String(), u2.ID.String()}).
			Order("user_id").Find(&got).Error)
		require.Len(t, got, 2)
		return got[0].Elo, got[1].Elo
	}

	wantWinner, wantLoser := elos(t, false)
	gotWinner, gotLoser := elos(t, true)

	assert.Equal(t, wantWinner, gotWinner, "a lost update would leave the winner short")
	assert.Equal(t, wantLoser, gotLoser)
}

func TestRankedMatchReadsBackAsRankedInHistory(t *testing.T) {
	t.Parallel()
	gormDB := testutil.SetupTestDB(t)

	u1 := createUser(t, gormDB, "winner")
	u2 := createUser(t, gormDB, "loser")

	matches := repository.NewMatchRepository(gormDB, repository.NewUserRepository(gormDB))
	users := repository.NewUserRepository(gormDB)
	ctx := t.Context()

	require.NoError(t, finalizeErr(matches.FinalizeRankedMatch(ctx, gameRef("Poker"), testutil.FinishOrder(u1.ID, u2.ID))))

	var stored db.Match
	require.NoError(t, gormDB.First(&stored).Error)
	assert.True(t, stored.Ranked, "the row itself has to say ranked")

	history, err := users.UserMatchHistory(ctx, u1.ID, 10)
	require.NoError(t, err)
	require.Len(t, history, 1)
	assert.True(t, history[0].Match.Ranked,
		"the profile reads Match.Ranked from here, so it has to survive the preload")
	assert.Equal(t, "Poker", history[0].Match.Game.Name)
	assert.NotZero(t, history[0].EloDelta, "a ranked match moved the rating")
}

type seat struct {
	elo    uint32
	played uint64
}

func antiFarmTable(t *testing.T, gormDB *gorm.DB, seats ...seat) (uint, []uuid.UUID) {
	t.Helper()

	game := db.Game{Slug: antiFarmSlug, Name: antiFarmGame}
	require.NoError(t, gormDB.Create(&game).Error)

	userIDs := make([]uuid.UUID, 0, len(seats))
	for i, s := range seats {
		u := db.User{Username: fmt.Sprintf("seat%d", i), CreatedAt: time.Now().Add(-2 * rating.ProvisionalAge)}
		require.NoError(t, gormDB.Create(&u).Error)
		require.NoError(t, gormDB.Create(&db.Ranking{
			UserID: u.ID, GameID: game.ID, Elo: s.elo, MatchesPlayed: s.played,
		}).Error)
		userIDs = append(userIDs, u.ID)
	}
	return game.ID, userIDs
}

func rankingOf(t *testing.T, gormDB *gorm.DB, userID uuid.UUID, gameID uint) db.Ranking {
	t.Helper()
	var r db.Ranking
	require.NoError(t, gormDB.Where("user_id = ? AND game_id = ?", userID.String(), gameID).First(&r).Error)
	return r
}

func lastMatchDeltas(t *testing.T, gormDB *gorm.DB) map[uuid.UUID]int {
	t.Helper()
	var match db.Match
	require.NoError(t, gormDB.Preload("Participants").Order("id DESC").First(&match).Error)

	deltas := make(map[uuid.UUID]int, len(match.Participants))
	for _, p := range match.Participants {
		deltas[p.UserID] = p.EloDelta
	}
	return deltas
}

func eloOfEach(t *testing.T, gormDB *gorm.DB, gameID uint, userIDs []uuid.UUID) []uint32 {
	t.Helper()
	elos := make([]uint32, len(userIDs))
	for i, id := range userIDs {
		elos[i] = rankingOf(t, gormDB, id, gameID).Elo
	}
	return elos
}

func TestFinalizeRankedMatchProvisionalOpponentPaysNothing(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		seats []seat
		want  []uint32
	}{
		{
			"heads up, established beats fresh: only the fresh account moves",
			[]seat{{1500, 10}, {1500, 0}},
			[]uint32{1500, 1484},
		},
		{
			"heads up, fresh beats established: the loss still costs",
			[]seat{{1500, 0}, {1500, 10}},
			[]uint32{1516, 1484},
		},
		{
			"a fresh account between two established ones: the winner is paid by the established seat alone",
			[]seat{{1500, 10}, {1500, 0}, {1500, 12}},
			[]uint32{1508, 1500, 1484},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			gormDB := testutil.SetupTestDB(t)
			gameID, userIDs := antiFarmTable(t, gormDB, tt.seats...)

			repo := repository.NewMatchRepository(gormDB, repository.NewUserRepository(gormDB))
			require.NoError(t, finalizeErr(repo.FinalizeRankedMatch(t.Context(), gameRef("Poker"), testutil.FinishOrder(userIDs...))))

			assert.Equal(t, tt.want, eloOfEach(t, gormDB, gameID, userIDs))
			deltas := lastMatchDeltas(t, gormDB)
			for i, s := range tt.seats {
				assert.Equal(t, s.played+1, rankingOf(t, gormDB, userIDs[i], gameID).MatchesPlayed, "seat %d", i)
				assert.Equal(t, int(tt.want[i])-int(s.elo), deltas[userIDs[i]], "seat %d history", i)
			}
		})
	}
}

func TestFinalizeRankedMatchAYoungAccountIsProvisionalWhateverItsRecord(t *testing.T) {
	t.Parallel()
	gormDB := testutil.SetupTestDB(t)
	gameID, userIDs := antiFarmTable(t, gormDB, seat{1500, 10}, seat{1500, 10})
	almostGraduated := time.Now().Add(-rating.ProvisionalAge + time.Hour)
	require.NoError(t, gormDB.Model(&db.User{}).Where("id = ?", userIDs[1].String()).
		Update("created_at", almostGraduated).Error)

	repo := repository.NewMatchRepository(gormDB, repository.NewUserRepository(gormDB))
	require.NoError(t, finalizeErr(repo.FinalizeRankedMatch(t.Context(), gameRef("Poker"), testutil.FinishOrder(userIDs...))))

	assert.Equal(t, []uint32{1500, 1484}, eloOfEach(t, gormDB, gameID, userIDs),
		"beating an account younger than rating.ProvisionalAge paid the winner")
}

func TestFinalizeRankedMatchLeaversPayTheSeatThatStayedAndNeverGain(t *testing.T) {
	t.Parallel()
	gormDB := testutil.SetupTestDB(t)
	gameID, userIDs := antiFarmTable(t, gormDB, seat{1500, 10}, seat{1800, 10}, seat{1500, 10})
	stayed, highLeaver, lowLeaver := userIDs[0], userIDs[1], userIDs[2]

	repo := repository.NewMatchRepository(gormDB, repository.NewUserRepository(gormDB))
	require.NoError(t, finalizeErr(repo.FinalizeRankedMatch(
		t.Context(), gameRef("Poker"), []db.Seat{
			{UserID: stayed, Place: 1}, {UserID: highLeaver, Place: 2, Left: true}, {UserID: lowLeaver, Place: 2, Left: true},
		})))

	assert.Equal(t, []uint32{1522, 1786, 1492}, eloOfEach(t, gormDB, gameID, userIDs))
	assert.Equal(t, map[uuid.UUID]int{stayed: 22, highLeaver: -14, lowLeaver: -8}, lastMatchDeltas(t, gormDB))
}

func TestFinalizeRankedMatchDampsRepeatedPairing(t *testing.T) {
	t.Parallel()
	gormDB := testutil.SetupTestDB(t)
	gameID, userIDs := antiFarmTable(t, gormDB, seat{1500, 10}, seat{1500, 10})

	repo := repository.NewMatchRepository(gormDB, repository.NewUserRepository(gormDB))
	ctx := t.Context()

	for range 3 {
		require.NoError(t, finalizeErr(repo.FinalizeRankedMatch(ctx, gameRef("Poker"), testutil.FinishOrder(userIDs...))))
	}
	before := []db.Ranking{
		rankingOf(t, gormDB, userIDs[0], gameID),
		rankingOf(t, gormDB, userIDs[1], gameID),
	}
	require.NotEqual(t, uint32(1500), before[0].Elo, "the first three still move rating")

	require.NoError(t, finalizeErr(repo.FinalizeRankedMatch(ctx, gameRef("Poker"), testutil.FinishOrder(userIDs...))))

	deltas := lastMatchDeltas(t, gormDB)
	require.Len(t, deltas, 2, "the damped match is still recorded")
	for i, userID := range userIDs {
		after := rankingOf(t, gormDB, userID, gameID)
		assert.Equal(t, before[i].Elo, after.Elo, "the fourth pairing of the day moves nothing")
		assert.Zero(t, deltas[userID], "and records a zero delta")
		assert.Equal(t, before[i].MatchesPlayed+1, after.MatchesPlayed,
			"a damped match is still a match played, or a farmer never graduates")
	}

	var matches int64
	require.NoError(t, gormDB.Model(&db.Match{}).Count(&matches).Error)
	assert.Equal(t, int64(4), matches)
}

func TestFinalizeRankedMatchDampsAPairAcrossGames(t *testing.T) {
	t.Parallel()
	gormDB := testutil.SetupTestDB(t)
	ctx := t.Context()
	repo := repository.NewMatchRepository(gormDB, repository.NewUserRepository(gormDB))

	u1 := createUser(t, gormDB, "cross1")
	u2 := createUser(t, gormDB, "cross2")
	ids := []uuid.UUID{u1.ID, u2.ID}

	for _, g := range []db.Game{
		{Slug: "poker", Name: "Poker"},
		{Slug: "hearts", Name: "Hearts"},
	} {
		require.NoError(t, gormDB.Create(&g).Error)
		for _, id := range ids {
			require.NoError(t, gormDB.Create(&db.Ranking{
				UserID: id, GameID: g.ID, Elo: 1500, MatchesPlayed: 10,
			}).Error)
		}
	}

	require.NoError(t, finalizeErr(repo.FinalizeRankedMatch(ctx, gameRef("Poker"), testutil.FinishOrder(ids...))))
	require.NoError(t, finalizeErr(repo.FinalizeRankedMatch(ctx, gameRef("Poker"), testutil.FinishOrder(ids...))))
	require.NoError(t, finalizeErr(repo.FinalizeRankedMatch(ctx, gameRef("Hearts"), testutil.FinishOrder(ids...))))

	before := rankingOfSlug(t, gormDB, u1.ID, "hearts")
	require.NoError(t, finalizeErr(repo.FinalizeRankedMatch(ctx, gameRef("Hearts"), testutil.FinishOrder(ids...))))

	deltas := lastMatchDeltas(t, gormDB)
	after := rankingOfSlug(t, gormDB, u1.ID, "hearts")
	assert.Equal(t, before.Elo, after.Elo, "the fourth pairing of the day across games still pays")
	assert.Zero(t, deltas[u1.ID])
	assert.Zero(t, deltas[u2.ID])
	assert.Equal(t, before.MatchesPlayed+1, after.MatchesPlayed)
}

func TestFinalizeRankedMatchCountsMatchesPlayed(t *testing.T) {
	t.Parallel()
	gormDB := testutil.SetupTestDB(t)

	u1 := createUser(t, gormDB, "counted1")
	u2 := createUser(t, gormDB, "counted2")

	repo := repository.NewMatchRepository(gormDB, repository.NewUserRepository(gormDB))
	ctx := t.Context()

	require.NoError(t, finalizeErr(repo.FinalizeRankedMatch(ctx, gameRef("Poker"), testutil.FinishOrder(u1.ID, u2.ID))))
	require.NoError(t, finalizeErr(repo.FinalizeRankedMatch(ctx, gameRef("Poker"), testutil.FinishOrder(u1.ID, u2.ID))))

	var game db.Game
	require.NoError(t, gormDB.Where("name = ?", "Poker").First(&game).Error)

	for _, u := range []*db.User{u1, u2} {
		r := rankingOf(t, gormDB, u.ID, game.ID)
		assert.Equal(t, uint64(2), r.MatchesPlayed, "a seeded row starts at zero and counts up")
		assert.NotEqual(t, uint32(elo.DefaultRating), r.Elo)
	}
}

func TestFinalizeRankedMatchRevivesSoftDeletedRanking(t *testing.T) {
	t.Parallel()
	gormDB := testutil.SetupTestDB(t)
	gameID, userIDs := antiFarmTable(t, gormDB, seat{1600, 3}, seat{1400, 3})

	require.NoError(t, gormDB.Where("user_id = ? AND game_id = ?", userIDs[0].String(), gameID).
		Delete(&db.Ranking{}).Error)

	repo := repository.NewMatchRepository(gormDB, repository.NewUserRepository(gormDB))
	require.NoError(t, finalizeErr(repo.FinalizeRankedMatch(t.Context(), gameRef("Poker"), testutil.FinishOrder(userIDs...))))

	r := rankingOf(t, gormDB, userIDs[0], gameID)
	assert.False(t, r.DeletedAt.Valid, "the soft-deleted row is revived")
	assert.Equal(t, uint64(4), r.MatchesPlayed)
}

func TestMatchRepositoryRevivesASoftDeletedGame(t *testing.T) {
	t.Parallel()
	gormDB := testutil.SetupTestDB(t)
	ctx := t.Context()
	repo := repository.NewMatchRepository(gormDB, repository.NewUserRepository(gormDB))

	u1 := createUser(t, gormDB, "revive1")
	u2 := createUser(t, gormDB, "revive2")

	buried := db.Game{Slug: "poker", Name: "Poker"}
	require.NoError(t, gormDB.Create(&buried).Error)
	require.NoError(t, gormDB.Delete(&buried).Error)

	require.NoError(t, finalizeErr(repo.FinalizeRankedMatch(ctx, gameRef("Poker"), testutil.FinishOrder(u1.ID, u2.ID))))

	var game db.Game
	require.NoError(t, gormDB.Where("slug = ?", "poker").First(&game).Error)
	assert.Equal(t, buried.ID, game.ID, "the finalize created a second row instead of reviving the first")

	var matches int64
	require.NoError(t, gormDB.Model(&db.Match{}).Where("game_id = ?", game.ID).Count(&matches).Error)
	assert.Equal(t, int64(1), matches)
}

func TestMatchRepositoryRenamingAGameKeepsItsRatings(t *testing.T) {
	t.Parallel()
	gormDB := testutil.SetupTestDB(t)
	ctx := t.Context()
	repo := repository.NewMatchRepository(gormDB, repository.NewUserRepository(gormDB))

	u1 := createUser(t, gormDB, "rename1")
	u2 := createUser(t, gormDB, "rename2")

	require.NoError(t, finalizeErr(repo.FinalizeRankedMatch(ctx, db.GameRef{Slug: "poker", Name: "Poker"},
		testutil.FinishOrder(u1.ID, u2.ID))))
	before := rankingOfSlug(t, gormDB, u1.ID, "poker")

	require.NoError(t, finalizeErr(repo.FinalizeRankedMatch(ctx, db.GameRef{Slug: "poker", Name: "Texas Holdem"},
		testutil.FinishOrder(u1.ID, u2.ID))))

	var games []db.Game
	require.NoError(t, gormDB.Find(&games).Error)
	require.Len(t, games, 1, "the rename created a second game row")
	assert.Equal(t, "Texas Holdem", games[0].Name, "the display name did not follow the rename")

	after := rankingOfSlug(t, gormDB, u1.ID, "poker")
	assert.Equal(t, before.GameID, after.GameID, "the rating moved to a different game")
	assert.Equal(t, uint64(2), after.MatchesPlayed, "the track record was orphaned by the rename")
}

func rankingOfSlug(t *testing.T, gormDB *gorm.DB, userID uuid.UUID, slug string) db.Ranking {
	t.Helper()
	var game db.Game
	require.NoError(t, gormDB.Where("slug = ?", slug).First(&game).Error)
	return rankingOf(t, gormDB, userID, game.ID)
}

func establishedSeats(n int) []seat {
	seats := make([]seat, n)
	for i := range seats {
		seats[i] = seat{elo: 1500, played: 10}
	}
	return seats
}

func TestFinalizeRankedMatchASettledPairPaddedWithAnAltExchangesNothing(t *testing.T) {
	t.Parallel()
	gormDB := testutil.SetupTestDB(t)
	ctx := t.Context()
	repo := repository.NewMatchRepository(gormDB, repository.NewUserRepository(gormDB))
	gameID, ids := antiFarmTable(t, gormDB, establishedSeats(6)...)
	a, b, padding := ids[0], ids[1], ids[2:]

	for _, extra := range padding[:3] {
		require.NoError(t, finalizeErr(repo.FinalizeRankedMatch(ctx, gameRef("Poker"), testutil.FinishOrder(a, b, extra))))
	}
	require.Equal(t, []uint32{1546, 1501}, eloOfEach(t, gormDB, gameID, []uuid.UUID{a, b}))

	require.NoError(t, finalizeErr(repo.FinalizeRankedMatch(ctx, gameRef("Poker"), testutil.FinishOrder(a, b, padding[3]))))

	assert.Equal(t, map[uuid.UUID]int{a: 7, b: 8, padding[3]: -15}, lastMatchDeltas(t, gormDB),
		"rated against each other again, a would have taken +14 and left b +1")
	assert.Equal(t, uint64(14), rankingOf(t, gormDB, a, gameID).MatchesPlayed)
}

func TestFinalizeRankedMatchASettledPairDoesNotVoidAStrangersResult(t *testing.T) {
	t.Parallel()
	gormDB := testutil.SetupTestDB(t)
	ctx := t.Context()
	repo := repository.NewMatchRepository(gormDB, repository.NewUserRepository(gormDB))
	gameID, ids := antiFarmTable(t, gormDB, seat{1800, 10}, seat{1400, 10}, seat{1500, 10})
	p, q, stranger := ids[0], ids[1], ids[2]

	for range rating.MaxSamePairingPerDay {
		require.NoError(t, finalizeErr(repo.FinalizeRankedMatch(ctx, gameRef("Poker"), testutil.FinishOrder(p, q))))
	}
	require.Equal(t, []uint32{1809, 1391}, eloOfEach(t, gormDB, gameID, []uuid.UUID{p, q}))

	require.NoError(t, finalizeErr(repo.FinalizeRankedMatch(ctx, gameRef("Poker"), testutil.FinishOrder(stranger, p, q))))

	assert.Equal(t, map[uuid.UUID]int{stranger: 19, p: -14, q: -6}, lastMatchDeltas(t, gormDB))
	assert.Equal(t, []uint32{1519, 1795, 1385}, eloOfEach(t, gormDB, gameID, []uuid.UUID{stranger, p, q}))
}

func TestFinalizeRankedMatchALossCannotBeVoidedByEndingAParkedTableFirst(t *testing.T) {
	t.Parallel()
	gormDB := testutil.SetupTestDB(t)
	ctx := t.Context()
	repo := repository.NewMatchRepository(gormDB, repository.NewUserRepository(gormDB))
	gameID, ids := antiFarmTable(t, gormDB,
		seat{1800, 10}, seat{1400, 10}, seat{1500, 10}, seat{1500, 10}, seat{1500, 10})
	p, q, x, y, stranger := ids[0], ids[1], ids[2], ids[3], ids[4]
	eloOf := func(id uuid.UUID) uint32 { return rankingOf(t, gormDB, id, gameID).Elo }

	for range rating.MaxSamePairingPerDay {
		require.NoError(t, finalizeErr(repo.FinalizeRankedMatch(ctx, gameRef("Poker"), testutil.FinishOrder(x, y))))
	}
	for range rating.MaxSamePairingPerDay - 1 {
		require.NoError(t, finalizeErr(repo.FinalizeRankedMatch(ctx, gameRef("Poker"), testutil.FinishOrder(p, q))))
	}
	beforeParkedTable := eloOf(p)

	require.NoError(t, finalizeErr(repo.FinalizeRankedMatch(
		ctx, gameRef("Poker"), []db.Seat{
			{UserID: x, Place: 1}, {UserID: y, Place: 2}, {UserID: p, Place: 3, Left: true}, {UserID: q, Place: 3, Left: true},
		})))
	afterParkedTable := eloOf(p)
	require.NoError(t, finalizeErr(repo.FinalizeRankedMatch(ctx, gameRef("Poker"), testutil.FinishOrder(stranger, p, q))))

	assert.Less(t, afterParkedTable, beforeParkedTable, "leaving the parked table was free")
	assert.Less(t, eloOf(p), afterParkedTable, "the loss to the stranger was voided")
	assert.Greater(t, eloOf(stranger), uint32(1500), "the stranger's win was voided")
}

func TestFinalizeRankedMatchAPairIsPaidAgainOnceItsRatedMatchesLeaveTheWindow(t *testing.T) {
	t.Parallel()
	gormDB := testutil.SetupTestDB(t)
	ctx := t.Context()
	repo := repository.NewMatchRepository(gormDB, repository.NewUserRepository(gormDB))
	gameID, ids := antiFarmTable(t, gormDB, seat{1500, 10}, seat{1500, 10})

	const rated, damped = rating.MaxSamePairingPerDay, 3
	for range rated + damped {
		require.NoError(t, finalizeErr(repo.FinalizeRankedMatch(ctx, gameRef("Poker"), testutil.FinishOrder(ids...))))
	}
	require.Equal(t, []uint32{1544, 1456}, eloOfEach(t, gormDB, gameID, ids), "only the first three moved rating")

	var matches []db.Match
	require.NoError(t, gormDB.Order("id").Find(&matches).Error)
	require.Len(t, matches, rated+damped)
	for i, match := range matches {
		playedAt := time.Now().Add(-25 * time.Hour)
		if i >= rated {
			playedAt = time.Now().Add(-23 * time.Hour)
		}
		require.NoError(t, gormDB.Model(&db.Match{}).Where("id = ?", match.ID).Update("created_at", playedAt).Error)
	}

	require.NoError(t, finalizeErr(repo.FinalizeRankedMatch(ctx, gameRef("Poker"), testutil.FinishOrder(ids...))))

	assert.Equal(t, map[uuid.UUID]int{ids[0]: 12, ids[1]: -12}, lastMatchDeltas(t, gormDB),
		"the damped matches inside the window kept the pair capped")
	assert.Equal(t, []uint32{1556, 1444}, eloOfEach(t, gormDB, gameID, ids))
}

func TestFinalizeRankedMatchAPairStaysCappedForAWholeDay(t *testing.T) {
	t.Parallel()
	gormDB := testutil.SetupTestDB(t)
	ctx := t.Context()
	repo := repository.NewMatchRepository(gormDB, repository.NewUserRepository(gormDB))
	_, ids := antiFarmTable(t, gormDB, seat{1500, 10}, seat{1500, 10})
	for range rating.MaxSamePairingPerDay {
		require.NoError(t, finalizeErr(repo.FinalizeRankedMatch(ctx, gameRef("Poker"), testutil.FinishOrder(ids...))))
	}
	require.NoError(t, gormDB.Model(&db.Match{}).Where("ranked").Update("created_at", time.Now().Add(-23*time.Hour)).Error)

	require.NoError(t, finalizeErr(repo.FinalizeRankedMatch(ctx, gameRef("Poker"), testutil.FinishOrder(ids...))))

	assert.Equal(t, map[uuid.UUID]int{ids[0]: 0, ids[1]: 0}, lastMatchDeltas(t, gormDB),
		"the pair was paid a fourth time inside one day")
}

func TestFinalizeRankedMatchConcurrentOverlappingTablesShareOnePairBudget(t *testing.T) {
	t.Parallel()

	ratingsOfTheSharedPair := func(t *testing.T, concurrent bool) []uint32 {
		t.Helper()
		gormDB := testutil.SetupTestDB(t)
		repo := repository.NewMatchRepository(gormDB, repository.NewUserRepository(gormDB))
		gameID, ids := antiFarmTable(t, gormDB, establishedSeats(4)...)
		a, b, c, d := ids[0], ids[1], ids[2], ids[3]
		for range rating.MaxSamePairingPerDay - 1 {
			require.NoError(t, finalizeErr(repo.FinalizeRankedMatch(t.Context(), gameRef("Poker"), testutil.FinishOrder(a, b))))
		}

		errs := make(chan error, 2)
		for _, third := range []uuid.UUID{c, d} {
			finalize := func() {
				errs <- finalizeErr(repo.FinalizeRankedMatch(t.Context(), gameRef("Poker"), testutil.FinishOrder(a, b, third)))
			}
			if concurrent {
				go finalize()
			} else {
				finalize()
			}
		}
		for range 2 {
			require.NoError(t, <-errs)
		}
		return eloOfEach(t, gormDB, gameID, []uuid.UUID{a, b})
	}

	oneAfterTheOther := ratingsOfTheSharedPair(t, false)
	require.Equal(t, []uint32{1552, 1480}, oneAfterTheOther, "the pair's last paid meeting and one capped one")

	assert.Equal(t, oneAfterTheOther, ratingsOfTheSharedPair(t, true), "both tables rated the pair's one remaining meeting")
}

func TestMatchRepositoryEmptyStandingsAreANoOp(t *testing.T) {
	t.Parallel()
	gormDB := testutil.SetupTestDB(t)
	ctx := t.Context()
	repo := repository.NewMatchRepository(gormDB, repository.NewUserRepository(gormDB))

	require.NoError(t, finalizeErr(repo.FinalizeRankedMatch(ctx, gameRef("Poker"), nil)))
	require.NoError(t, repo.RecordCasualMatch(ctx, gameRef("Poker"), nil))

	var matches, games int64
	require.NoError(t, gormDB.Model(&db.Match{}).Count(&matches).Error)
	require.NoError(t, gormDB.Model(&db.Game{}).Count(&games).Error)
	assert.Zero(t, matches, "an empty table wrote a match row")
	assert.Zero(t, games, "an empty table created a game row")
}
