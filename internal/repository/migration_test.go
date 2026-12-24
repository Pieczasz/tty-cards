//go:build integration

package repository_test

import (
	"testing"
	"time"

	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/repository"
	"github.com/Pieczasz/tty-cards/internal/testutil"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestMigration3_WaitsForAMatchBeingSaved(t *testing.T) {
	t.Parallel()
	const migration = "000003_keep_history_and_drop_unused_indexes"
	database := testutil.SetupTestDB(t)
	player := registerRanked(t, database, repository.NewUserRepository(database), "saved")
	require.NoError(t, applyMigration(database, migration+".down.sql"))

	save := database.Begin()
	require.NoError(t, save.Error)
	defer save.Rollback()
	var match string
	require.NoError(t, save.Raw(`INSERT INTO matches (game_id) SELECT id FROM games RETURNING id`).Scan(&match).Error)

	migrated := make(chan error, 1)
	go func() { migrated <- applyMigration(database, migration+".up.sql") }()
	require.Eventually(t, func() bool { return someoneWaitsForALock(database) }, 5*time.Second, 10*time.Millisecond)

	require.NoError(t, save.Exec(
		`INSERT INTO match_participants (match_id, user_id, placement, elo_delta) VALUES (?, ?, 1, 0)`, match, player.String()).Error)
	require.NoError(t, save.Commit().Error)
	assert.NoError(t, <-migrated)
}

func applyMigration(database *gorm.DB, file string) error {
	sql, err := db.Migrations.ReadFile("migrations/" + file)
	if err != nil {
		return err
	}
	return database.Exec(string(sql)).Error
}

func someoneWaitsForALock(database *gorm.DB) bool {
	var waiting int64
	err := database.Raw(`SELECT count(*) FROM pg_stat_activity
		WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting).Error
	return err == nil && waiting > 0
}
