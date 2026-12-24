//go:build integration

package repository

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/rating"
	"github.com/Pieczasz/tty-cards/internal/testutil"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type pastMatch struct {
	age     time.Duration
	casual  bool
	deleted bool
	deltas  map[uuid.UUID]int
}

func (m pastMatch) counts() bool {
	return !m.casual && !m.deleted && m.age < pairingWindow
}

func seedPlayers(t *testing.T, gormDB *gorm.DB, n int) (uint, []uuid.UUID) {
	t.Helper()
	game := db.Game{Slug: "poker", Name: "Poker"}
	require.NoError(t, gormDB.Create(&game).Error)
	ids := make([]uuid.UUID, n)
	for i := range ids {
		user := db.User{Username: fmt.Sprintf("player%d", i)}
		require.NoError(t, gormDB.Create(&user).Error)
		ids[i] = user.ID
	}
	return game.ID, ids
}

func seedPastMatch(t *testing.T, gormDB *gorm.DB, gameID uint, past pastMatch) {
	t.Helper()
	played := time.Now().Add(-past.age)
	match := db.Match{GameID: gameID, Ranked: !past.casual, CreatedAt: played}
	if past.deleted {
		match.DeletedAt = gorm.DeletedAt{Time: played, Valid: true}
	}
	require.NoError(t, gormDB.Create(&match).Error)
	for id, delta := range past.deltas {
		require.NoError(t, gormDB.Create(&db.MatchParticipant{
			MatchID: match.ID, UserID: id, Placement: 1, EloDelta: delta,
		}).Error)
	}
}

func pairCountsOf(history []pastMatch, seated []uuid.UUID) map[rating.Pair]int {
	var tables [][]rating.PastSeat
	for _, past := range history {
		if !past.counts() {
			continue
		}
		var table []rating.PastSeat
		for _, id := range seated {
			if delta, played := past.deltas[id]; played {
				table = append(table, rating.PastSeat{UserID: id, Moved: delta != 0})
			}
		}
		tables = append(tables, table)
	}
	return rating.PairCounts(tables)
}

func TestRatedPairingsLast24hCountsOnlyTheDaysRankedMatches(t *testing.T) {
	t.Parallel()
	const seated, other, stranger = 0, 1, 2
	for name, tc := range map[string]struct {
		past    pastMatch
		players []int
		want    int
	}{
		"ranked today":          {pastMatch{age: time.Hour}, []int{seated, other}, 1},
		"just inside the day":   {pastMatch{age: pairingWindow - time.Minute}, []int{seated, other}, 1},
		"just outside the day":  {pastMatch{age: pairingWindow + time.Minute}, []int{seated, other}, 0},
		"casual":                {pastMatch{age: time.Hour, casual: true}, []int{seated, other}, 0},
		"soft deleted":          {pastMatch{age: time.Hour, deleted: true}, []int{seated, other}, 0},
		"with a stranger":       {pastMatch{age: time.Hour}, []int{seated, other, stranger}, 1},
		"only one of the seats": {pastMatch{age: time.Hour}, []int{seated, stranger}, 0},
		"neither of the seats":  {pastMatch{age: time.Hour}, []int{stranger}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			gormDB := testutil.SetupTestDB(t)
			gameID, ids := seedPlayers(t, gormDB, 3)
			tc.past.deltas = map[uuid.UUID]int{}
			for _, player := range tc.players {
				tc.past.deltas[ids[player]] = 7
			}
			seedPastMatch(t, gormDB, gameID, tc.past)

			got, err := ratedPairingsLast24h(gormDB, ids[:2])
			require.NoError(t, err)
			total := 0
			for _, count := range got {
				total += count
			}
			assert.Equal(t, tc.want, total, "%v", got)
		})
	}
}

func TestRatedPairingsLast24hAgreesWithTheRuleOnRandomHistories(t *testing.T) {
	t.Parallel()
	gormDB := testutil.SetupTestDB(t)
	gameID, ids := seedPlayers(t, gormDB, 8)
	seed := rand.Uint64()
	t.Logf("seed %d", seed)
	random := rand.New(rand.NewPCG(seed, 0))

	history := make([]pastMatch, 150)
	for i := range history {
		history[i] = pastMatch{
			age:     time.Duration(random.IntN(47))*time.Hour + 30*time.Minute,
			casual:  random.IntN(4) == 0,
			deleted: random.IntN(6) == 0,
			deltas:  map[uuid.UUID]int{},
		}
		for _, player := range random.Perm(len(ids))[:2+random.IntN(4)] {
			history[i].deltas[ids[player]] = random.IntN(3) - 1
		}
		seedPastMatch(t, gormDB, gameID, history[i])
	}

	for range 40 {
		random.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })
		seated := ids[:2+random.IntN(5)]
		got, err := ratedPairingsLast24h(gormDB, seated)
		require.NoError(t, err)
		require.Equal(t, pairCountsOf(history, seated), got)
	}
}

func TestRatedPairingsLast24hDoesNotReadAVeteransHistory(t *testing.T) {
	t.Parallel()
	const lifetime, today = 4000, 20
	gormDB := testutil.SetupTestDB(t)
	gameID, ids := seedPlayers(t, gormDB, 2)
	require.NoError(t, gormDB.Exec(`INSERT INTO matches (game_id, ranked, created_at)
		SELECT ?, true, now() - CASE WHEN n <= ? THEN interval '2 days' ELSE interval '1 hour' END
		FROM generate_series(1, ?) n`, gameID, lifetime, lifetime+today).Error)
	require.NoError(t, gormDB.Exec(`INSERT INTO match_participants (match_id, user_id, placement, elo_delta)
		SELECT matches.id, users.id, 1, 5 FROM matches, users`).Error)
	require.NoError(t, gormDB.Exec("ANALYZE").Error)

	for _, plan := range []string{"force_custom_plan", "force_generic_plan"} {
		t.Run(plan, func(t *testing.T) {
			t.Parallel()
			var read int
			require.NoError(t, gormDB.Transaction(func(tx *gorm.DB) error {
				require.NoError(t, tx.Exec("SET LOCAL plan_cache_mode = "+plan).Error)
				pairings, err := ratedPairingsLast24h(tx, ids)
				require.NoError(t, err)
				require.Len(t, pairings, 1)
				return tx.Raw(`SELECT seq_tup_read + idx_tup_fetch FROM pg_stat_xact_user_tables
					WHERE relname = 'match_participants'`).Scan(&read).Error
			}))
			assert.Less(t, read, lifetime, "seat rows read, of which today has %d", today*len(ids))
		})
	}
}
