package db

import (
	"strings"
	"testing"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"
)

const anonymisedUsernameLength = len(AnonymisedPrefix) + 32

func TestValidateUsername_Valid(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		gen := rapid.StringMatching(`^[A-Za-z0-9_]{2,16}$`).Filter(func(s string) bool {
			folded := strings.ToLower(s)
			return !strings.HasPrefix(folded, AnonymisedPrefix) && !looksReserved(s)
		})
		username := gen.Draw(t, "username")

		err := ValidateUsername(username)
		assert.NoError(t, err)
	})
}

func TestValidateUsername_InvalidLength(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		gen := rapid.StringMatching(`^.{17,50}$`)
		username := gen.Draw(t, "username")

		err := ValidateUsername(username)
		assert.ErrorContains(t, err, "username cannot exceed 16 characters")
	})
}

func TestValidateUsername_TooShort(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"", "x", "_", "7"} {
		require.ErrorContains(t, ValidateUsername(name), "username must be at least 2 characters", "%q", name)
	}
	assert.NoError(t, ValidateUsername("xy"))
}

func TestValidateUsername_InvalidCharacters(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		gen := rapid.StringMatching(`^.*[^A-Za-z0-9_].*$`).Filter(func(s string) bool {
			return len(s) >= minUsernameLength && len(s) <= 16
		})
		username := gen.Draw(t, "username")

		err := ValidateUsername(username)
		assert.ErrorContains(t, err, "username can only contain English letters, numbers, and underscores")
	})
}

func FuzzValidateUsername(f *testing.F) {
	f.Add("alice")
	f.Add("")
	f.Add(strings.Repeat("a", 17))
	f.Add("a\x00b")
	f.Add("аdmin")
	f.Add("日本語")
	f.Add("has space")
	f.Add("dash-not-allowed")
	f.Add("deleted_1")
	f.Add("deleted_")
	f.Add("Deleted_x")
	f.Add("ADMIN")

	f.Fuzz(func(t *testing.T, name string) {
		if ValidateUsername(name) != nil {
			return
		}
		assert.GreaterOrEqual(t, len(name), minUsernameLength, "an accepted username must have at least two characters")
		assert.LessOrEqual(t, len(name), maxUsernameLength, "an accepted username must fit the chosen-name cap")
		assert.False(t, strings.HasPrefix(strings.ToLower(name), AnonymisedPrefix),
			"the erasure prefix is not a player-chosen name")
		assert.False(t, looksReserved(name), "a reserved name was accepted")
		for _, r := range name {
			isAllowed := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
				(r >= '0' && r <= '9') || r == '_'
			assert.True(t, isAllowed, "accepted username contains disallowed rune %q", r)
		}
	})
}

func TestValidateUsername_RejectsAnonymisedPrefix(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"deleted_", "deleted_1", "deleted_42", "Deleted_bob", "DELETED_1"} {
		assert.ErrorContains(t, ValidateUsername(name), "username is reserved", name)
	}
}

func TestValidateUsername_RejectsImpersonationNames(t *testing.T) {
	t.Parallel()
	for _, name := range []string{
		"admin", "Admin", "ADMINISTRATOR", "root", "mod", "Moderator", "system", "support",
		"staff", "tty_cards", "TTY_Cards", "ttycards", "server", "official",
		"adrnin", "Adm1n", "r00t", "m0derator", "OFFIClAL", "tty__cards", "_mod_", "5erver", "sy5tem",
		"adnnin", "aclmin", "4dmin", "syst3m", "adr_nin", "roo7", "Admins", "mods",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			err := ValidateUsername(name)
			require.Error(t, err)
			assert.Equal(t, "username is reserved", err.Error())
		})
	}
}

func TestValidateUsername_AllowsNamesThatOnlyContainAReservedWord(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"admin_fan", "rooty", "modest", "my_server", "deleted", "deletedX", "modern", "burn", "r2d2_01"} {
		assert.NoError(t, ValidateUsername(name), name)
	}
}

func TestAnonymisedUsername(t *testing.T) {
	t.Parallel()

	ids := []uuid.UUID{uuid.Nil(), uuid.MustParse("00000000-0000-4000-8000-00000000002a"), uuid.New(), uuid.New()}
	for _, id := range ids {
		name := AnonymisedUsername(id)
		assert.Len(t, name, anonymisedUsernameLength, "id %s produced %q", id, name)
		assert.Regexp(t, `^deleted_[0-9a-f]{32}$`, name, "id %s produced %q", id, name)
		require.Error(t, ValidateUsername(name), "id %s produced a registerable %q", id, name)
	}

	id := uuid.MustParse("550e8400-e29b-41d4-a716-446655440000")
	assert.Equal(t, "deleted_550e8400e29b41d4a716446655440000", AnonymisedUsername(id))

	seen := make(map[string]uuid.UUID, len(ids))
	for _, id := range ids {
		name := AnonymisedUsername(id)
		_, clash := seen[name]
		assert.False(t, clash, "ids %s and %s both anonymise to %q", seen[name], id, name)
		seen[name] = id
	}
}
