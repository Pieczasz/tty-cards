package repository

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/rating"
	"github.com/Pieczasz/tty-cards/internal/testutil"

	"uuid"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"pgregory.net/rapid"
)

func TestCheckDistinctPlayers(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		ids     []uuid.UUID
		wantErr string
	}{
		{name: "empty", ids: nil},
		{name: "distinct", ids: []uuid.UUID{testutil.UID(3), testutil.UID(1), testutil.UID(2)}},
		{name: "adjacent duplicate", ids: []uuid.UUID{testutil.UID(1), testutil.UID(1)}, wantErr: "duplicate user id " + testutil.UID(1).String()},
		{name: "distant duplicate", ids: []uuid.UUID{testutil.UID(4), testutil.UID(7), testutil.UID(9), testutil.UID(4)}, wantErr: "duplicate user id " + testutil.UID(4).String()},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := checkDistinctPlayers(testutil.FinishOrder(tt.ids...))
			if tt.wantErr == "" {
				assert.NoError(t, err)
				return
			}
			assert.ErrorContains(t, err, tt.wantErr)
		})
	}
}

func TestUnerasedSeats_AnErasedSeatDoesNotShiftTheOthers(t *testing.T) {
	t.Parallel()
	created := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	seats := []db.Seat{
		{UserID: testutil.UID(1), Place: 1},
		{UserID: testutil.UID(2), Place: 2, Left: true},
		{UserID: testutil.UID(3), Place: 2},
		{UserID: testutil.UID(4), Place: 4, Left: true},
	}

	got := unerasedSeats(seats, map[uuid.UUID]db.User{
		testutil.UID(1): {Username: "alice", CreatedAt: created},
		testutil.UID(2): {Username: db.AnonymisedPrefix + "1"},
		testutil.UID(3): {Username: "carol"},
	})

	assert.Equal(t, []rating.Seat{
		{UserID: testutil.UID(1), Place: 1, AccountCreated: created},
		{UserID: testutil.UID(3), Place: 2},
		{UserID: testutil.UID(4), Place: 4, Left: true},
	}, got, "a seat with no account row still plays")
}

func TestFinalize_ErrorsNameTheirOwnPath(t *testing.T) {
	t.Parallel()
	repo := NewMatchRepository(nil, nil)
	dup := []uuid.UUID{testutil.UID(1), testutil.UID(1)}

	tests := []struct {
		name string
		call func() error
		want string
	}{
		{
			name: "ranked",
			call: func() error {
				return finalizeErr(repo.FinalizeRankedMatch(t.Context(), db.GameRef{Slug: "x"}, testutil.FinishOrder(dup...)))
			},
			want: "finalize ranked match: duplicate user id",
		},
		{
			name: "interrupted",
			call: func() error {
				return finalizeErr(repo.FinalizeInterruptedMatch(t.Context(), db.GameRef{Slug: "x"}, testutil.FinishOrder(dup...)))
			},
			want: "finalize interrupted match: duplicate user id",
		},
		{
			name: "casual",
			call: func() error {
				return repo.RecordCasualMatch(t.Context(), db.GameRef{Slug: "x"}, testutil.FinishOrder(dup...))
			},
			want: "record casual match: duplicate user id",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := tt.call()
			require.Error(t, err)
			assert.True(t, strings.HasPrefix(err.Error(), tt.want), "got %q", err)
		})
	}
}

func TestLikePrefixEscapesWildcards(t *testing.T) {
	t.Parallel()
	assert.Equal(t, `deleted\_%`, likePrefix(db.AnonymisedPrefix))
	assert.Equal(t, `a\%b\\c%`, likePrefix(`a%b\c`))
}

func TestSeatAdvisoryKeyIsDistinctPerSeat(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		a := uuid.New()
		b := uuid.New()
		if a == b {
			return
		}
		assert.NotEqual(t, seatAdvisoryKey(a), seatAdvisoryKey(b),
			"two seats collapsed onto one advisory lock")
	})
}

func TestSeatLockKeysAreSortedAndDeduplicated(t *testing.T) {
	t.Parallel()
	var collidesWithUID1 uuid.UUID
	collidesWithUID1[7] = 1
	require.Equal(t, seatAdvisoryKey(testutil.UID(1)), seatAdvisoryKey(collidesWithUID1), "the fixture must collide")

	keys := seatLockKeys([]uuid.UUID{testutil.UID(9), collidesWithUID1, testutil.UID(1)})

	assert.Len(t, keys, 2, "a colliding pair must be locked once")
	assert.True(t, slices.IsSorted(keys), "locks must be taken in key order: %v", keys)
}

func TestIsUniqueViolation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		err  error
		want bool
	}{
		{name: "nil", err: nil},
		{name: "plain error", err: errors.New("boom")},
		{name: "another pg error", err: &pgconn.PgError{Code: "23503"}},
		{name: "unique violation", err: &pgconn.PgError{Code: pgUniqueViolationCode}, want: true},
		{
			name: "wrapped unique violation",
			err:  errors.Join(errors.New("create user"), &pgconn.PgError{Code: pgUniqueViolationCode}),
			want: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, isUniqueViolation(tt.err))
		})
	}
}

func finalizeErr(_ map[uuid.UUID]db.StoredRating, err error) error { return err }

func TestIsLostConnection(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		err  error
		lost bool
	}{
		"shutting down":        {&pgconn.PgError{Code: "57P01"}, true},
		"starting up":          {&pgconn.PgError{Code: "57P03"}, true},
		"connection exception": {&pgconn.PgError{Code: "08006"}, true},
		"too many clients":     {&pgconn.PgError{Code: "53300"}, true},
		"no answer":            {fmt.Errorf("begin: %w", io.ErrUnexpectedEOF), true},
		"disk full":            {&pgconn.PgError{Code: "53100"}, false},
		"a broken constraint":  {&pgconn.PgError{Code: "23505"}, false},
		"success":              {nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.lost, isLostConnection(tc.err))
		})
	}
}
