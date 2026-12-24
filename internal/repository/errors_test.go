//go:build integration

package repository_test

import (
	"testing"

	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/repository"
	"github.com/Pieczasz/tty-cards/internal/testutil"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRepositoriesReportDatabaseFailures(t *testing.T) {
	t.Parallel()
	database := testutil.SetupTestDB(t)
	ctx := t.Context()

	users := repository.NewUserRepository(database)
	matches := repository.NewMatchRepository(database, repository.NewUserRepository(database))

	user, key, err := users.RegisterUserWithSSHKey(ctx, "closed_pool", "closed_fp")
	require.NoError(t, err)

	sqlDB, err := database.DB()
	require.NoError(t, err)
	require.NoError(t, sqlDB.Close())

	ref := db.GameRef{Slug: "closed", Name: "Closed"}
	tests := []struct {
		name string
		call func() error
		want string
	}{
		{
			name: "loading a user",
			call: func() error { _, _, err := users.LoadUserByFingerprint(ctx, "closed_fp"); return err },
			want: "load user by fingerprint",
		},
		{
			name: "registering a user",
			call: func() error { _, _, err := users.RegisterUserWithSSHKey(ctx, "another", "another_fp"); return err },
			want: "register user transaction",
		},
		{
			name: "the leaderboard",
			call: func() error { _, err := users.BestPlayers(ctx, "", 10); return err },
			want: "get best players",
		},
		{
			name: "a profile",
			call: func() error { _, err := users.UserProfile(ctx, user.ID); return err },
			want: "get user profile",
		},
		{
			name: "match history",
			call: func() error { _, err := users.UserMatchHistory(ctx, user.ID, 10); return err },
			want: "get user match history",
		},
		{
			name: "stamping activity",
			call: func() error { return users.UpdateUserActivity(ctx, user.ID, key.ID) },
			want: "update user activity",
		},
		{
			name: "erasing an account",
			call: func() error { return users.DeleteAccount(ctx, user.ID) },
			want: "delete account transaction",
		},
		{
			name: "recording a casual match",
			call: func() error { return matches.RecordCasualMatch(ctx, ref, testutil.FinishOrder(user.ID)) },
			want: "record casual match",
		},
		{
			name: "finalizing a ranked match",
			call: func() error {
				return finalizeErr(matches.FinalizeRankedMatch(ctx, ref, testutil.FinishOrder(user.ID)))
			},
			want: "finalize ranked match",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := tt.call()
			require.Error(t, err, "the failure was swallowed")
			assert.ErrorContains(t, err, tt.want, "the error lost the context of what failed")
		})
	}
}
