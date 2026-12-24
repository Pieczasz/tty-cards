//go:build integration

package repository_test

import (
	"bytes"
	"log/slog"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/repository"
	"github.com/Pieczasz/tty-cards/internal/testutil"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
)

func TestConnect_Success(t *testing.T) {
	t.Parallel()

	database, err := repository.Connect(testutil.PostgresDSN(t), repository.Pool{MaxOpenConns: 5})
	require.NoError(t, err)
	require.NotNil(t, database)

	sqlDB, err := database.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })

	require.NoError(t, sqlDB.PingContext(t.Context()))
	assert.Equal(t, 5, sqlDB.Stats().MaxOpenConnections,
		"MaxOpenConns has to reach the pool, not just the settings struct")
}

//nolint:paralleltest // captures the slog default
func TestConnect_LogsStatementsWithoutTheirValues(t *testing.T) {
	previous := slog.Default()
	t.Cleanup(func() { slog.SetDefault(previous) })
	var logs bytes.Buffer
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))

	database, err := repository.Connect(testutil.PostgresDSN(t), repository.Pool{MaxOpenConns: 1, Verbose: true})
	require.NoError(t, err)
	sqlDB, err := database.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })

	require.NoError(t, database.WithContext(t.Context()).Exec("SELECT ?::text", "a_fingerprint").Error)
	assert.Contains(t, logs.String(), "SELECT $1")
	assert.NotContains(t, logs.String(), "a_fingerprint")
}

func TestConnect_ANewColumnDoesNotFailTheStatementsAlreadyPrepared(t *testing.T) {
	t.Parallel()
	owner := testutil.SetupTestDB(t)
	dialector, ok := owner.Dialector.(*postgres.Dialector)
	require.True(t, ok)
	database, err := repository.Connect(dialector.DSN, repository.Pool{MaxOpenConns: 1})
	require.NoError(t, err)
	sqlDB, err := database.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = sqlDB.Close() })
	users := repository.NewUserRepository(database)
	matches := repository.NewMatchRepository(database, users)
	winner, _, err := users.RegisterUserWithSSHKey(t.Context(), "winner", "fp_winner")
	require.NoError(t, err)
	loser := createUser(t, database, "loser")
	finalize := func() error {
		return finalizeErr(matches.FinalizeRankedMatch(t.Context(), gameRef("Poker"), testutil.FinishOrder(winner.ID, loser.ID)))
	}
	load := func() error {
		_, _, err := users.LoadUserByFingerprint(t.Context(), "fp_winner")
		return err
	}
	for range 2 {
		require.NoError(t, finalize())
		require.NoError(t, load())
	}

	for _, table := range []string{"games", "users", "public_keys", "rankings", "matches", "match_participants"} {
		require.NoError(t, owner.Exec("ALTER TABLE "+table+" ADD COLUMN added_live int").Error)
	}

	require.NoError(t, finalize(), "a finished match was lost to a migration")
	require.NoError(t, load())
}
