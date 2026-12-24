//go:build integration

package db_test

import (
	"reflect"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/testutil"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestSchemaNullabilityMatchesStructs(t *testing.T) {
	t.Parallel()
	database := testutil.SetupTestDB(t)

	models := []any{&db.User{}, &db.PublicSSHKey{}, &db.Game{}, &db.Ranking{}, &db.Match{}, &db.MatchParticipant{}}
	checked := 0
	for _, model := range models {
		table, columns := scalarColumns(t, database, model)
		for _, column := range columns {
			checked++
			var isNullable string
			err := database.Raw(`SELECT is_nullable FROM information_schema.columns
				WHERE table_name = ? AND column_name = ?`, table, column).
				Scan(&isNullable).Error
			require.NoError(t, err)
			require.NotEmpty(t, isNullable, "%s.%s does not exist", table, column)
			assert.Equal(t, "NO", isNullable, "%s.%s must be NOT NULL", table, column)
		}
	}
	assert.Greater(t, checked, 10, "the derivation found almost nothing, so it is asserting almost nothing")
}

func scalarColumns(t *testing.T, database *gorm.DB, model any) (string, []string) {
	t.Helper()
	stmt := &gorm.Statement{DB: database}
	require.NoError(t, stmt.Parse(model))

	columns := make([]string, 0, len(stmt.Schema.Fields))
	for _, field := range stmt.Schema.Fields {
		if field.DataType == "" || field.DBName == "" {
			continue
		}
		switch field.FieldType.Kind() {
		case reflect.String, reflect.Bool,
			reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
			reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			columns = append(columns, field.DBName)
		default:
		}
	}
	return stmt.Schema.Table, columns
}

func TestSchemaHasHotPathIndexes(t *testing.T) {
	t.Parallel()
	database := testutil.SetupTestDB(t)

	for _, name := range []string{
		"idx_rankings_game_elo",
		"idx_match_participants_user_match",
		"idx_games_slug",
		"idx_users_username_lower",
		"idx_matches_ranked_created",
	} {
		var count int64
		require.NoError(t, database.Raw(
			`SELECT count(*) FROM pg_indexes WHERE indexname = ?`, name).Scan(&count).Error)
		assert.Equal(t, int64(1), count, "index %s is missing", name)
	}
}

func TestSchemaHasNoRedundantIndexes(t *testing.T) {
	t.Parallel()
	database := testutil.SetupTestDB(t)

	for _, name := range []string{
		"users_username_key",
		"idx_match_participants_user_id",
		"idx_users_deleted_at",
		"idx_public_keys_deleted_at",
		"idx_games_deleted_at",
		"idx_rankings_deleted_at",
		"idx_matches_deleted_at",
		"idx_rankings_game_id",
		"idx_matches_game_id",
	} {
		var count int64
		require.NoError(t, database.Raw(
			`SELECT count(*) FROM pg_indexes WHERE indexname = ?`, name).Scan(&count).Error)
		assert.Zero(t, count, "index %s is redundant", name)
	}
}

func TestDeletingAUserOrAGameCannotTakeHistoryWithIt(t *testing.T) {
	t.Parallel()
	database := testutil.SetupTestDB(t)
	game := db.Game{Slug: "poker", Name: "Poker"}
	require.NoError(t, database.Create(&game).Error)
	unplayed := db.Game{Slug: "uno", Name: "UNO"}
	require.NoError(t, database.Create(&unplayed).Error)
	veteran, newcomer := db.User{Username: "veteran"}, db.User{Username: "newcomer"}
	for _, user := range []*db.User{&veteran, &newcomer} {
		require.NoError(t, database.Create(user).Error)
		require.NoError(t, database.Create(&db.PublicSSHKey{Fingerprint: user.Username, UserID: user.ID}).Error)
	}
	require.NoError(t, database.Create(&db.Ranking{UserID: newcomer.ID, GameID: unplayed.ID, Elo: 1500}).Error)
	match := db.Match{GameID: game.ID}
	require.NoError(t, database.Create(&match).Error)
	require.NoError(t, database.Create(&db.MatchParticipant{MatchID: match.ID, UserID: veteran.ID, Placement: 1}).Error)

	for name, tc := range map[string]struct{ statement, constraint string }{
		"a user with a match":   {`DELETE FROM users WHERE username = 'veteran'`, "match_participants_user_id_fkey"},
		"a game with a match":   {`DELETE FROM games WHERE slug = 'poker'`, "matches_game_id_fkey"},
		"a game with a ranking": {`DELETE FROM games WHERE slug = 'uno'`, "rankings_game_id_fkey"},
	} {
		require.ErrorContains(t, database.Exec(tc.statement).Error, tc.constraint, name)
	}

	require.NoError(t, database.Exec(`DELETE FROM users WHERE username = 'newcomer'`).Error)
	var keys, rankings int64
	require.NoError(t, database.Model(&db.PublicSSHKey{}).Count(&keys).Error)
	require.NoError(t, database.Model(&db.Ranking{}).Count(&rankings).Error)
	assert.Equal(t, int64(1), keys, "a deleted user's keys go with them")
	assert.Zero(t, rankings, "a deleted user's ratings go with them")
}
