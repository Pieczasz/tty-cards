//go:build integration

package repository

import (
	"strings"
	"testing"
	"time"

	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/testutil"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func indexedPlan(t *testing.T, gormDB *gorm.DB, build func(tx *gorm.DB) *gorm.DB) string {
	t.Helper()
	query := gormDB.ToSQL(build)
	var plan []string
	require.NoError(t, gormDB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SET LOCAL enable_seqscan = off; SET LOCAL enable_bitmapscan = off; SET LOCAL enable_sort = off").Error; err != nil {
			return err
		}
		return tx.Raw("EXPLAIN " + query).Scan(&plan).Error
	}))
	return strings.Join(plan, "\n")
}

func TestRecentRankedMatchesCanUseTheWindowIndex(t *testing.T) {
	t.Parallel()
	gormDB := testutil.SetupTestDB(t)

	plan := indexedPlan(t, gormDB, func(tx *gorm.DB) *gorm.DB {
		var ids []uint
		return recentRankedMatches(tx, []uuid.UUID{testutil.UID(1), testutil.UID(2)}, time.Now()).
			Pluck("matches.id", &ids)
	})
	assert.Contains(t, plan, "idx_matches_ranked_created", "plan:\n%s", plan)
}

func TestOneGamesLeaderboardReadsOnlyThatGame(t *testing.T) {
	t.Parallel()
	gormDB := testutil.SetupTestDB(t)

	plan := indexedPlan(t, gormDB, func(tx *gorm.DB) *gorm.DB {
		return topRankings(tx, "poker", db.MaxLeaderboardRows).Find(&[]db.Ranking{})
	})
	assert.Contains(t, plan, "Presorted Key: rankings.elo", "plan:\n%s", plan)
	assert.Contains(t, plan, "idx_rankings_game_elo", "plan:\n%s", plan)
}

func TestSeatLocksDoNotShareMigratesKeySpace(t *testing.T) {
	t.Parallel()
	gormDB := testutil.SetupTestDB(t)

	var spaces []int
	require.NoError(t, gormDB.Transaction(func(tx *gorm.DB) error {
		if err := lockSeat(tx, testutil.UID(1)); err != nil {
			return err
		}
		return tx.Raw(`SELECT objsubid FROM pg_locks
			WHERE locktype = 'advisory' AND pid = pg_backend_pid()`).Scan(&spaces).Error
	}))
	assert.Equal(t, []int{2}, spaces)
}
