package ssh

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/Pieczasz/tty-cards/internal/config"
	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/observability"
	"github.com/Pieczasz/tty-cards/internal/ratelimit"

	"charm.land/ssh"
	gossh "golang.org/x/crypto/ssh"
)

// Shown to an unauthenticated client: none may say more than that client already knows.
var (
	errNoPublicKey          = errors.New("SSH key authentication is required")
	errInternal             = errors.New("something went wrong on our side; please try again in a moment")
	errRegistrationFailed   = errors.New("your account could not be created; please try again in a moment")
	errTooManyRegistrations = errors.New("too many new accounts from your network; please try again later")
	errNameUnavailable      = errors.New("that name is taken; put another one in front of the @")
	errLoginTimedOut        = errors.New("the server is busy right now; please try again in a moment")
)

const loginTimeout = 5 * time.Second

func signIn(ctx context.Context, userRepo db.Authenticator, s ssh.Session, budget registrationBudget) (*db.User, error) {
	fingerprint, err := sessionFingerprint(s)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, loginTimeout)
	defer cancel()
	user, err := loadOrRegisterUser(ctx, userRepo, s.User(), fingerprint,
		func() (bool, func()) { return allowRegistration(ctx, budget, s) })
	if err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return nil, errLoginTimedOut
	}
	return user, err
}

func signInOutcome(err error) string {
	if errors.Is(err, errLoginTimedOut) {
		return "rejected_login_timeout"
	}
	return "auth_failed"
}

func sessionFingerprint(s ssh.Session) (string, error) {
	key := s.PublicKey()
	if key == nil {
		return "", errNoPublicKey
	}
	return gossh.FingerprintSHA256(key), nil
}

func loadOrRegisterUser(
	ctx context.Context, userRepo db.Authenticator, sshUsername, fingerprint string,
	allowRegister func() (bool, func()),
) (*db.User, error) {
	user, key, err := userRepo.LoadUserByFingerprint(ctx, fingerprint)
	if err != nil {
		slog.Log(ctx, loginFailureLevel(ctx, err), "database error while authenticating user", "error", err)
		return nil, errInternal
	}
	if user == nil {
		return registerUser(ctx, userRepo, sshUsername, fingerprint, allowRegister)
	}
	recordActivity(ctx, userRepo, user, key)
	return user, nil
}

func recordActivity(ctx context.Context, userRepo db.Authenticator, user *db.User, key *db.PublicSSHKey) {
	var keyID uint
	if key != nil {
		keyID = key.ID
	}
	if err := userRepo.UpdateUserActivity(ctx, user.ID, keyID); err != nil {
		slog.WarnContext(ctx, "failed to update user activity", "error", err)
	}
}

func registerUser(
	ctx context.Context, userRepo db.Authenticator, sshUsername, fingerprint string,
	allowRegister func() (bool, func()),
) (*db.User, error) {
	if err := db.ValidateUsername(sshUsername); err != nil {
		return nil, fmt.Errorf("%w: %w; put another one in front of the @", db.ErrInvalidUsername, err)
	}
	allowed, refund := allowRegister()
	if !allowed {
		slog.WarnContext(ctx, "refused new account registration: network over its budget")
		return nil, errTooManyRegistrations
	}
	user, _, err := userRepo.RegisterUserWithSSHKey(ctx, sshUsername, fingerprint)
	if err != nil {
		refund()
		slog.Log(ctx, loginFailureLevel(ctx, err), "failed to register new user", "error", err)
		return nil, mapRegisterError(err)
	}
	return user, nil
}

func loginFailureLevel(ctx context.Context, err error) slog.Level {
	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		return slog.LevelDebug
	case errors.Is(err, db.ErrUsernameTaken), errors.Is(err, db.ErrKeyAlreadyRegistered):
		return slog.LevelInfo
	}
	return slog.LevelError
}

func mapRegisterError(err error) error {
	switch {
	case errors.Is(err, db.ErrUsernameTaken):
		return errNameUnavailable
	case errors.Is(err, db.ErrKeyAlreadyRegistered):
		return db.ErrKeyAlreadyRegistered
	default:
		return errRegistrationFailed
	}
}

type registrationBudget struct {
	net, wide, global *ratelimit.SlidingWindow
}

func newRegistrationBudget(cfg *config.Config) registrationBudget {
	return registrationBudget{
		net:    ratelimit.New(cfg.RegistrationLimit, cfg.RegistrationWindow),
		wide:   ratelimit.New(cfg.RegistrationLimitWide, cfg.RegistrationWindow),
		global: ratelimit.New(cfg.RegistrationGlobalLimit, cfg.RegistrationWindow),
	}
}

func allowRegistration(ctx context.Context, budget registrationBudget, s ssh.Session) (bool, func()) {
	host, keyable := clientHost(s.RemoteAddr())
	if !keyable {
		return false, nil
	}
	spends := []budgetSpend{
		{budget.net, ratelimit.NetKey(host), "ssh_register"},
		{budget.wide, ratelimit.WideKey(host), "ssh_register_wide"},
		{budget.global, "", "ssh_register_global"},
	}
	if refusedBy, allowed := spendAll(spends); !allowed {
		observability.RateLimitReject(ctx, refusedBy)
		return false, nil
	}
	return true, func() { refundAll(spends) }
}
