package db

import (
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"uuid"

	"gorm.io/gorm"
)

const (
	AnonymisedPrefix  = "deleted_"
	minUsernameLength = 2
	maxUsernameLength = 16
)

type User struct {
	ID            uuid.UUID `gorm:"type:uuid;primaryKey;serializer:stduuid"`
	CreatedAt     time.Time
	UpdatedAt     time.Time
	DeletedAt     gorm.DeletedAt
	LastSeenAt    time.Time
	Username      string
	PublicSSHKeys []PublicSSHKey
	Rankings      []Ranking
}

func (u *User) BeforeCreate(_ *gorm.DB) error {
	if u.ID == uuid.Nil() {
		u.ID = uuid.NewV7()
	}
	return nil
}

type PublicSSHKey struct {
	gorm.Model
	Fingerprint string
	Name        string
	LastUsedAt  time.Time
	UserID      uuid.UUID `gorm:"serializer:stduuid"`
	User        User      `gorm:"foreignKey:UserID"`
}

func (PublicSSHKey) TableName() string { return "public_keys" }

// The repository caches exactly this many rows, so a longer read is a database query every time.
const MaxLeaderboardRows = 200

type Ranking struct {
	UserID uuid.UUID `gorm:"primaryKey;serializer:stduuid"`
	GameID uint      `gorm:"primaryKey"`

	Elo           uint32
	MatchesPlayed uint64

	User User `gorm:"foreignKey:UserID"`
	Game Game `gorm:"foreignKey:GameID"`

	CreatedAt time.Time
	UpdatedAt time.Time
	DeletedAt gorm.DeletedAt
}

func AnonymisedUsername(userID uuid.UUID) string {
	return AnonymisedPrefix + hex.EncodeToString(userID[:])
}

func ValidateUsername(username string) error {
	if len(username) > maxUsernameLength {
		return fmt.Errorf("username cannot exceed %d characters", maxUsernameLength)
	}
	if len(username) < minUsernameLength {
		return fmt.Errorf("username must be at least %d characters", minUsernameLength)
	}
	if !usernamePattern.MatchString(username) {
		return errors.New("username can only contain English letters, numbers, and underscores")
	}
	folded := strings.ToLower(username)
	if strings.HasPrefix(folded, AnonymisedPrefix) || reservedUsernames[folded] {
		return errors.New("username is reserved")
	}
	return nil
}

var usernamePattern = regexp.MustCompile(`^[A-Za-z0-9_]+$`)

var reservedUsernames = map[string]bool{
	"admin": true, "administrator": true, "root": true, "mod": true, "moderator": true,
	"system": true, "support": true, "staff": true, "tty_cards": true, "ttycards": true,
	"server": true, "official": true,
}
