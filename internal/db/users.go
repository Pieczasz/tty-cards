package db

import (
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"slices"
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
	ID            uuid.UUID `gorm:"type:uuid;primaryKey"`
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
	UserID      uuid.UUID
	User        User `gorm:"foreignKey:UserID"`
}

func (PublicSSHKey) TableName() string { return "public_keys" }

// The repository caches exactly this many rows, so a longer read is a database query every time.
const MaxLeaderboardRows = 200

type Ranking struct {
	UserID uuid.UUID `gorm:"primaryKey"`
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
	if strings.HasPrefix(strings.ToLower(username), AnonymisedPrefix) || looksReserved(username) {
		return errors.New("username is reserved")
	}
	return nil
}

var usernamePattern = regexp.MustCompile(`^[A-Za-z0-9_]+$`)

var reservedUsernames = []string{
	"admin", "admins", "administrator", "root", "mod", "mods", "moderator", "moderators", "system",
	"support", "staff", "ttycards", "server", "official",
}

var (
	lookAlikes     = strings.NewReplacer("_", "", "0", "o", "1", "l", "i", "l", "3", "e", "4", "a", "5", "s", "7", "t")
	lookAlikePairs = strings.NewReplacer("rn", "m", "nn", "m", "cl", "d")
)

func sameToTheEye(name string) string {
	return lookAlikePairs.Replace(lookAlikes.Replace(strings.ToLower(name)))
}

func looksReserved(username string) bool {
	seen := sameToTheEye(username)
	return slices.ContainsFunc(reservedUsernames, func(reserved string) bool { return sameToTheEye(reserved) == seen })
}
