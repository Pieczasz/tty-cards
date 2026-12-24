//go:build integration

package repository

import (
	"testing"

	"github.com/Pieczasz/tty-cards/internal/testutil"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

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
