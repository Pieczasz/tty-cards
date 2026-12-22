//go:build integration

package repository_test

import (
	"os"
	"strings"
	"testing"

	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/repository"
	"github.com/Pieczasz/tty-cards/internal/testutil"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestRestoreScriptErasesWhatDeleteAccountErases(t *testing.T) {
	t.Parallel()
	database := testutil.SetupTestDB(t)
	repo := repository.NewUserRepository(database)
	erased := map[string]uuid.UUID{
		"by_app":    registerRanked(t, database, repo, "by_app"),
		"by_script": registerRanked(t, database, repo, "by_script"),
	}
	registerRanked(t, database, repo, "bystander")

	require.NoError(t, repo.DeleteAccount(t.Context(), erased["by_app"]))
	assert.Equal(t, []string{erased["by_app"].String()}, scriptErasedAccounts(t, database),
		"erased-accounts.sql lists the accounts the application erased and no other")

	eraseWithScript(t, database, erased["by_script"])

	assert.Equal(t,
		storedAccount(t, database, erased["by_app"]),
		storedAccount(t, database, erased["by_script"]),
		"erase-accounts.sql leaves something eraseUser does not, or the other way round")
	assert.Len(t, scriptErasedAccounts(t, database), 2)
	var bystander string
	require.NoError(t, database.Raw(`SELECT username FROM users WHERE username = 'bystander'`).Scan(&bystander).Error)
	assert.Equal(t, "bystander", bystander)
}

func registerRanked(t *testing.T, database *gorm.DB, repo *repository.UserRepository, name string) uuid.UUID {
	t.Helper()
	user, _, err := repo.RegisterUserWithSSHKey(t.Context(), name, "fp_"+name)
	require.NoError(t, err)
	require.NoError(t, database.Exec(`INSERT INTO games (slug, name) VALUES ('uno', 'UNO') ON CONFLICT DO NOTHING`).Error)
	require.NoError(t, database.Exec(
		`INSERT INTO rankings (user_id, game_id) SELECT ?, id FROM games`, user.ID.String()).Error)
	return user.ID
}

func eraseWithScript(t *testing.T, database *gorm.DB, id uuid.UUID) {
	t.Helper()
	require.NoError(t, database.Transaction(func(tx *gorm.DB) error {
		require.NoError(t, tx.Exec(`CREATE TEMP TABLE erased (id uuid) ON COMMIT DROP`).Error)
		require.NoError(t, tx.Exec(`INSERT INTO erased VALUES (?)`, id.String()).Error)
		for statement := range strings.SplitSeq(scriptSQL(t, "erase-accounts.sql"), ";\n") {
			require.NoError(t, tx.Exec(statement).Error)
		}
		return nil
	}))
}

func scriptErasedAccounts(t *testing.T, database *gorm.DB) []string {
	t.Helper()
	var ids []string
	require.NoError(t, database.Raw(scriptSQL(t, "erased-accounts.sql")).Scan(&ids).Error)
	return ids
}

func scriptSQL(t *testing.T, name string) string {
	t.Helper()
	sql, err := os.ReadFile("../../scripts/" + name)
	require.NoError(t, err)
	return string(sql)
}

// storedAccount is every column of the account's rows, with what must differ between two accounts removed.
func storedAccount(t *testing.T, database *gorm.DB, id uuid.UUID) string {
	t.Helper()
	var rows string
	require.NoError(t, database.Raw(`
		SELECT jsonb_build_object(
			'user', (SELECT to_jsonb(u) - 'created_at' - 'updated_at' || jsonb_build_object('touched', updated_at > created_at)
			         FROM users u WHERE id = @id),
			'keys', (SELECT count(*) FROM public_keys WHERE user_id = @id),
			'rankings', (SELECT count(*) FROM rankings WHERE user_id = @id))::text`,
		map[string]any{"id": id.String()}).Scan(&rows).Error)
	require.NotEmpty(t, rows)
	rows = strings.ReplaceAll(rows, db.AnonymisedUsername(id), "ANONYMISED")
	return strings.ReplaceAll(rows, id.String(), "ID")
}
