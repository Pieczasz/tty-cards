package repository

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/Pieczasz/tty-cards/internal/db"

	"github.com/stretchr/testify/assert"
)

func TestBestPlayersCache_IsBoundedAndExpires(t *testing.T) {
	t.Parallel()

	t.Run("an empty answer takes no room", func(t *testing.T) {
		t.Parallel()
		q := NewUserRepository(nil)
		q.storeBestPlayers("no-such-game", 0, nil)
		assert.Empty(t, q.bestPlayersCache, "every unknown slug would stay in memory")
	})

	t.Run("an answer is read again after five minutes", func(t *testing.T) {
		t.Parallel()
		synctest.Test(t, func(t *testing.T) {
			q := NewUserRepository(nil)
			q.storeBestPlayers("game", 0, []db.Ranking{{Elo: 1600}})
			time.Sleep(5*time.Minute - time.Second)
			_, _, fresh := q.cachedBestPlayers("game", 1)
			assert.True(t, fresh)
			time.Sleep(time.Second)
			_, _, fresh = q.cachedBestPlayers("game", 1)
			assert.False(t, fresh)
		})
	})
}
