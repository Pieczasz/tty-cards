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

type MatchRepository interface {
	// places is parallel to orderedUserIDs, 1-based, nil for a strict order.
	RecordCasualMatch(ctx context.Context, ref GameRef, orderedUserIDs []uuid.UUID, places []int) error
	// places as for RecordCasualMatch; leavers not seated are ignored.
	FinalizeRankedMatch(
		ctx context.Context, ref GameRef, orderedUserIDs []uuid.UUID, places []int, leavers []uuid.UUID,
	) (storedRatingOfEachWrittenSeat map[uuid.UUID]uint32, err error)
	// Writes only the leavers' losses; with no leaver left to charge the match is recorded unranked.
	FinalizeInterruptedMatch(
		ctx context.Context, ref GameRef, orderedUserIDs []uuid.UUID, places []int, leavers []uuid.UUID,
	) (map[uuid.UUID]uint32, error)
}
