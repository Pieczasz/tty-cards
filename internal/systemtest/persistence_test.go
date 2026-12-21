//go:build integration

package systemtest

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/Pieczasz/tty-cards/internal/catalog"
	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/elo"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/repository"
	"github.com/Pieczasz/tty-cards/internal/testutil"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSystemRankedResultReachesLeaderboardAndProfile(t *testing.T) {
	t.Parallel()
	gormDB := testutil.SetupTestDB(t)
	userRepo := repository.NewUserRepository(gormDB)
	matchRepo := newSignallingMatchRepo(repository.NewMatchRepository(gormDB))
	manager := lobby.NewManager(t.Context(), matchRepo, catalog.NewRegistry())

	players := registerPlayers(t, userRepo, "alice", "bob", "carol")
	l := seatPlayers(t, manager, players, lobby.WithCardGame(pokerSlug), lobby.WithMaxPlayers(3), lobby.WithRanked(true))
	playOutMatch(t, startGame(t, manager, l, players))

	matchRepo.awaitFinalize(t)
	require.True(t, manager.WaitForFinalizers(30*time.Second), "ranked write must drain")
	assertSomeLeaderboardEloMoved(t, userRepo)
	for _, p := range players {
		assertRankedMatchInProfile(t, userRepo, p.UserID)
	}
}

func TestSystemCasualGameRecordsHistoryWithoutElo(t *testing.T) {
	t.Parallel()
	gormDB := testutil.SetupTestDB(t)
	userRepo := repository.NewUserRepository(gormDB)
	manager := lobby.NewManager(t.Context(), repository.NewMatchRepository(gormDB), catalog.NewRegistry())

	players := registerPlayers(t, userRepo, "dave", "erin")
	l := seatPlayers(t, manager, players, lobby.WithCardGame(pokerSlug), lobby.WithMaxPlayers(2), lobby.WithRanked(false))
	playOutMatch(t, startGame(t, manager, l, players))

	for _, p := range players {
		awaitOneHistoryRow(t, userRepo, p.UserID)
		assertCasualMatchInProfile(t, userRepo, p.UserID)
	}
}

func registerPlayers(t *testing.T, userRepo *repository.UserRepository, names ...string) []*game.Player {
	t.Helper()
	players := make([]*game.Player, 0, len(names))
	for _, name := range names {
		user, _, err := userRepo.RegisterUserWithSSHKey(t.Context(), name, "fingerprint-"+name)
		require.NoError(t, err)
		players = append(players, lobby.NewPlayer(user))
	}
	return players
}

func assertSomeLeaderboardEloMoved(t *testing.T, userRepo *repository.UserRepository) {
	t.Helper()
	best, err := userRepo.BestPlayers(t.Context(), "", 10)
	require.NoError(t, err)
	require.NotEmpty(t, best, "a finished ranked game must populate the leaderboard")
	moved := slices.ContainsFunc(best, func(r db.Ranking) bool { return r.Elo != uint32(elo.DefaultRating) })
	assert.True(t, moved, "at least one player's Elo must change after a ranked game")
}

func assertRankedMatchInProfile(t *testing.T, userRepo *repository.UserRepository, userID uuid.UUID) {
	t.Helper()
	profile, err := userRepo.UserProfile(t.Context(), userID)
	require.NoError(t, err)
	assert.NotEmpty(t, profile.Rankings, "%s should have a ranking row", profile.Username)

	history, err := userRepo.UserMatchHistory(t.Context(), userID, 10)
	require.NoError(t, err)
	require.Len(t, history, 1, "%s should have exactly one recorded match", profile.Username)
	assert.Positive(t, history[0].Placement, "placement is 1-based")
	assert.Equal(t, pokerGame, history[0].Match.Game.Name)
	assert.True(t, history[0].Match.Ranked, "history must remember this was a rated game")
}

func awaitOneHistoryRow(t *testing.T, userRepo *repository.UserRepository, userID uuid.UUID) {
	t.Helper()
	require.Eventually(t, func() bool {
		history, err := userRepo.UserMatchHistory(t.Context(), userID, 10)
		return err == nil && len(history) == 1
	}, 10*time.Second, 100*time.Millisecond, "a casual game belongs in match history")
}

func assertCasualMatchInProfile(t *testing.T, userRepo *repository.UserRepository, userID uuid.UUID) {
	t.Helper()
	history, err := userRepo.UserMatchHistory(t.Context(), userID, 10)
	require.NoError(t, err)
	assert.Positive(t, history[0].Placement, "placement is 1-based")
	assert.Equal(t, pokerGame, history[0].Match.Game.Name)
	assert.False(t, history[0].Match.Ranked, "the profile shows this row as a casual game")
	assert.Zero(t, history[0].EloDelta, "a casual result must not move Elo")

	profile, err := userRepo.UserProfile(t.Context(), userID)
	require.NoError(t, err)
	assert.Empty(t, profile.Rankings, "a casual game must not create a ranking row")
}

type signallingMatchRepo struct {
	db.MatchRepository
	finalizeSignal
}

func newSignallingMatchRepo(inner db.MatchRepository) *signallingMatchRepo {
	return &signallingMatchRepo{MatchRepository: inner, finalizeSignal: newFinalizeSignal()}
}

func (s *signallingMatchRepo) FinalizeRankedMatch(
	ctx context.Context, ref db.GameRef, orderedUserIDs []uuid.UUID, places []int, leavers []uuid.UUID,
) (map[uuid.UUID]uint32, error) {
	ratings, err := s.MatchRepository.FinalizeRankedMatch(ctx, ref, orderedUserIDs, places, leavers)
	s.fire()
	return ratings, err
}
