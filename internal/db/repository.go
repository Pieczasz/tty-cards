// Package db is the persistence contract: models, repository interfaces, sentinel errors and migrations.
package db

import (
	"context"

	"uuid"
)

type Authenticator interface {
	// An unknown key, or one whose account is soft-deleted, yields nil, nil, nil.
	LoadUserByFingerprint(ctx context.Context, fingerprint string) (*User, *PublicSSHKey, error)
	// A refusal the player can act on wraps ErrInvalidUsername, ErrUsernameTaken or ErrKeyAlreadyRegistered.
	RegisterUserWithSSHKey(ctx context.Context, username, fingerprint string) (*User, *PublicSSHKey, error)
	UpdateUserActivity(ctx context.Context, userID uuid.UUID, keyID uint) error
}

type Profiles interface {
	UserProfile(ctx context.Context, userID uuid.UUID) (*User, error)
	UserMatchHistory(ctx context.Context, userID uuid.UUID, limit int) ([]MatchParticipant, error)
	// Hard-deletes keys and rankings and anonymises the users row; ErrUserNotFound only for an id never registered.
	DeleteAccount(ctx context.Context, userID uuid.UUID) error
}

type Leaderboard interface {
	// An empty gameSlug means every game; results may be up to 5 minutes stale, except after a ranked write.
	BestPlayers(ctx context.Context, gameSlug string, limit int) ([]Ranking, error)
}

type UserRepository interface {
	Authenticator
	Profiles
	Leaderboard
}

// StoredRating is what a finalize wrote: of two for one player and game, the one with more matches is newer.
type StoredRating struct {
	Elo           uint32
	MatchesPlayed uint64
}

// MatchRepository takes the seats in finish order.
type MatchRepository interface {
	RecordCasualMatch(ctx context.Context, ref GameRef, seats []Seat) error
	FinalizeRankedMatch(
		ctx context.Context, ref GameRef, seats []Seat,
	) (ofEachWrittenSeat map[uuid.UUID]StoredRating, err error)
	// Writes only the leavers' losses; with no leaver left to charge the match is recorded unranked.
	FinalizeInterruptedMatch(ctx context.Context, ref GameRef, seats []Seat) (map[uuid.UUID]StoredRating, error)
}
