package ssh

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"testing"
	"time"

	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/testutil"

	"uuid"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

type MockUserRepository struct {
	mock.Mock
}

func (m *MockUserRepository) LoadUserByFingerprint(ctx context.Context, fingerprint string) (*db.User, *db.PublicSSHKey, error) {
	args := m.Called(ctx, fingerprint)
	if args.Get(0) == nil && args.Get(1) == nil {
		return nil, nil, args.Error(2)
	}
	if args.Get(0) == nil {
		return nil, args.Get(1).(*db.PublicSSHKey), args.Error(2)
	}
	if args.Get(1) == nil {
		return args.Get(0).(*db.User), nil, args.Error(2)
	}
	return args.Get(0).(*db.User), args.Get(1).(*db.PublicSSHKey), args.Error(2)
}

func (m *MockUserRepository) RegisterUserWithSSHKey(ctx context.Context, username, fingerprint string) (*db.User, *db.PublicSSHKey, error) {
	args := m.Called(ctx, username, fingerprint)
	if args.Get(0) == nil && args.Get(1) == nil {
		return nil, nil, args.Error(2)
	}
	return args.Get(0).(*db.User), args.Get(1).(*db.PublicSSHKey), args.Error(2)
}

func (m *MockUserRepository) UpdateUserActivity(ctx context.Context, userID uuid.UUID, keyID uint) error {
	return m.Called(ctx, userID, keyID).Error(0)
}

func unbudgeted() (bool, func()) { return true, func() {} }

func TestSessionFingerprint_NoPublicKey(t *testing.T) {
	t.Parallel()

	_, err := sessionFingerprint(&stubSession{})
	assert.ErrorIs(t, err, errNoPublicKey)
}

func TestLoadOrRegisterUser_LoadError(t *testing.T) {
	t.Parallel()
	repo := new(MockUserRepository)
	repo.On("LoadUserByFingerprint", mock.Anything, "fp").Return(nil, nil, errors.New("db error"))

	_, err := loadOrRegisterUser(t.Context(), repo, "user", "fp", unbudgeted)
	assert.ErrorIs(t, err, errInternal)
}

func TestLoadOrRegisterUser_RegisterError(t *testing.T) {
	t.Parallel()
	repo := new(MockUserRepository)
	repo.On("LoadUserByFingerprint", mock.Anything, "fp").Return(nil, nil, nil)
	repo.On("RegisterUserWithSSHKey", mock.Anything, "user", "fp").Return(nil, nil, errors.New("reg error"))

	_, err := loadOrRegisterUser(t.Context(), repo, "user", "fp", unbudgeted)
	assert.ErrorIs(t, err, errRegistrationFailed)
}

func TestLoadOrRegisterUser_MapsRegistrationFailures(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		cause    error
		want     error
		wantText string
	}{
		{
			name: "a taken username", cause: db.ErrUsernameTaken,
			want: errNameUnavailable, wantText: "that name is taken",
		},
		{
			name: "the caller's own key", cause: fmt.Errorf("register user transaction: %w", db.ErrKeyAlreadyRegistered),
			want: db.ErrKeyAlreadyRegistered, wantText: "public key already registered",
		},
		{
			name: "anything else", cause: errors.New("disk on fire"),
			want: errRegistrationFailed, wantText: "could not be created",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			repo := new(MockUserRepository)
			repo.On("LoadUserByFingerprint", mock.Anything, "fp").Return(nil, nil, nil)
			repo.On("RegisterUserWithSSHKey", mock.Anything, "user", "fp").Return(nil, nil, tt.cause)

			_, err := loadOrRegisterUser(t.Context(), repo, "user", "fp", unbudgeted)

			require.ErrorIs(t, err, tt.want)
			require.ErrorContains(t, err, tt.wantText)
			require.NotContains(t, err.Error(), "transaction", "the player is shown this")
			if errors.Is(tt.cause, db.ErrUsernameTaken) {
				require.NotErrorIs(t, err, db.ErrUsernameTaken, "the client can tell a taken name apart")
			}
		})
	}
}

func TestLoadOrRegisterUser_InvalidNameGetsTheReasonAndSpendsNoBudget(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		username string
		wantText string
	}{
		{name: "too long", username: "averyveryverylongname", wantText: "cannot exceed 16 characters"},
		{name: "bad characters", username: "no-dashes", wantText: "English letters, numbers, and underscores"},
		{name: "reserved prefix", username: "deleted_x", wantText: "reserved"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			repo := new(MockUserRepository)
			repo.On("LoadUserByFingerprint", mock.Anything, "fp").Return(nil, nil, nil)

			asked := 0
			_, err := loadOrRegisterUser(t.Context(), repo, tt.username, "fp",
				func() (bool, func()) { asked++; return true, func() {} })

			require.ErrorIs(t, err, db.ErrInvalidUsername)
			require.ErrorContains(t, err, tt.wantText)
			assert.Zero(t, asked, "an invalid name spent the registration budget")
			repo.AssertNotCalled(t, "RegisterUserWithSSHKey", mock.Anything, mock.Anything, mock.Anything)
		})
	}
}

func TestLoadOrRegisterUser_RegistrationGate(t *testing.T) {
	t.Parallel()

	t.Run("a refused gate registers nobody", func(t *testing.T) {
		t.Parallel()
		repo := new(MockUserRepository)
		repo.On("LoadUserByFingerprint", mock.Anything, "fp").Return(nil, nil, nil)

		_, err := loadOrRegisterUser(t.Context(), repo, "user", "fp",
			func() (bool, func()) { return false, nil })

		require.ErrorIs(t, err, errTooManyRegistrations)
		repo.AssertNotCalled(t, "RegisterUserWithSSHKey", mock.Anything, mock.Anything, mock.Anything)
	})

	t.Run("a returning player never spends the budget", func(t *testing.T) {
		t.Parallel()
		existing := &db.User{ID: testutil.UID(1), Username: "known"}
		repo := new(MockUserRepository)
		repo.On("LoadUserByFingerprint", mock.Anything, "fp").Return(existing, nil, nil)
		repo.On("UpdateUserActivity", mock.Anything, mock.Anything, mock.Anything).Return(nil)

		asked := 0
		user, err := loadOrRegisterUser(t.Context(), repo, "known", "fp",
			func() (bool, func()) { asked++; return false, nil })

		require.NoError(t, err, "an existing account is not a registration")
		assert.Equal(t, existing, user)
		assert.Zero(t, asked, "the gate is not even consulted")
	})

	t.Run("an allowed gate registers", func(t *testing.T) {
		t.Parallel()
		fresh := &db.User{ID: testutil.UID(2), Username: "new"}
		repo := new(MockUserRepository)
		repo.On("LoadUserByFingerprint", mock.Anything, "fp").Return(nil, nil, nil)
		repo.On("RegisterUserWithSSHKey", mock.Anything, "new", "fp").Return(fresh, &db.PublicSSHKey{}, nil)

		user, err := loadOrRegisterUser(t.Context(), repo, "new", "fp",
			func() (bool, func()) { return true, func() {} })

		require.NoError(t, err)
		assert.Equal(t, fresh, user)
	})
}

func TestLoadOrRegisterUser_ActivityUpdateFailureDoesNotBlockLogin(t *testing.T) {
	t.Parallel()
	existing := &db.User{ID: testutil.UID(3), Username: "known"}
	repo := new(MockUserRepository)
	repo.On("LoadUserByFingerprint", mock.Anything, "fp").Return(existing, &db.PublicSSHKey{}, nil)
	repo.On("UpdateUserActivity", mock.Anything, existing.ID, mock.Anything).Return(errors.New("deadlock detected"))

	user, err := loadOrRegisterUser(t.Context(), repo, "known", "fp", unbudgeted)

	require.NoError(t, err)
	assert.Equal(t, existing, user)
	repo.AssertExpectations(t)
}

func TestLoadOrRegisterUser_RefundsWhenRegisterCreatesNobody(t *testing.T) {
	t.Parallel()
	repo := new(MockUserRepository)
	repo.On("LoadUserByFingerprint", mock.Anything, "fp").Return(nil, nil, nil)
	repo.On("RegisterUserWithSSHKey", mock.Anything, "user", "fp").Return(nil, nil, errors.New("db down"))
	budget := testBudget(1, 1, 1)
	session := &stubSession{addr: stubAddr{"10.1.1.1:1"}}

	_, err := loadOrRegisterUser(t.Context(), repo, "user", "fp", func() (bool, func()) {
		return allowRegistration(t.Context(), budget, session)
	})
	require.Error(t, err)

	ok, _ := allowRegistration(t.Context(), budget, session)
	assert.True(t, ok, "a failed register spent the only registration this network had")
}

//nolint:paralleltest // swaps the slog default
func TestLoadOrRegisterUser_OnlyAClientThatLeftIsNotAnError(t *testing.T) {
	left, leave := context.WithCancel(t.Context())
	leave()
	late, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()

	for _, tt := range []struct {
		name string
		ctx  context.Context
		want slog.Level
	}{
		{name: "the client left", ctx: left, want: slog.LevelDebug},
		{name: "the database was too slow", ctx: late, want: slog.LevelError},
	} {
		t.Run(tt.name, func(t *testing.T) {
			logs := captureLogs(t)
			repo := new(MockUserRepository)
			repo.On("LoadUserByFingerprint", mock.Anything, "fp").Return(nil, nil, tt.ctx.Err())

			_, err := loadOrRegisterUser(tt.ctx, repo, "user", "fp", unbudgeted)

			require.ErrorIs(t, err, errInternal)
			assert.Equal(t, map[slog.Level]int{tt.want: 1}, logs.levels("database error while authenticating user"))
		})
	}
}
