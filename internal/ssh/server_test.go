//go:build integration

package ssh

import (
	"net"
	"testing"
	"time"

	"github.com/Pieczasz/tty-cards/internal/config"
	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/game"
	"github.com/Pieczasz/tty-cards/internal/lobby"
	"github.com/Pieczasz/tty-cards/internal/repository"
	"github.com/Pieczasz/tty-cards/internal/testutil"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	gossh "golang.org/x/crypto/ssh"
)

func listenLocal(t *testing.T) net.Listener {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = l.Close() })
	return l
}

func generateSigner(t *testing.T) gossh.Signer {
	t.Helper()
	signer, err := gossh.NewSignerFromKey(testPrivateKey(t))
	require.NoError(t, err)
	return signer
}

type testEnv struct {
	userRepo db.UserRepository
	addr     string
}

const loginsPerWindow = 5

func setupTestEnvironment(t *testing.T) testEnv {
	t.Helper()
	gormDB := testutil.SetupTestDB(t)
	userRepo := repository.NewUserRepository(gormDB)
	matchRepo := repository.NewMatchRepository(gormDB, userRepo)

	listener := listenLocal(t)
	addr := listener.Addr().String()

	deps := Deps{
		Config: &config.Config{
			ServerPort:              listener.Addr().(*net.TCPAddr).Port,
			SSHKeyPath:              t.TempDir() + "/id_ed25519",
			RateLimitCount:          loginsPerWindow,
			RateLimitWindow:         time.Hour,
			RegistrationLimit:       5,
			RegistrationWindow:      time.Hour,
			RegistrationLimitWide:   5,
			RegistrationGlobalLimit: 5,
		},
		Auth:         userRepo,
		Profiles:     userRepo,
		Leaderboard:  userRepo,
		LobbyManager: lobby.NewManager(t.Context(), matchRepo, game.NewRegistry()),
		Tracker:      NewSessionTracker(0),
	}

	server, err := NewServer(deps)
	require.NoError(t, err)
	t.Cleanup(func() { _ = server.Close() })

	go func() {
		_ = server.Serve(listener)
	}()

	require.Eventually(t, func() bool {
		conn, err := net.DialTimeout("tcp", addr, 50*time.Millisecond)
		if err != nil {
			return false
		}
		_ = conn.Close()
		return true
	}, 2*time.Second, 20*time.Millisecond, "ssh server did not become ready")

	return testEnv{userRepo: userRepo, addr: addr}
}

func (env testEnv) dial(user string, signer gossh.Signer) (*gossh.Client, error) {
	return gossh.Dial("tcp", env.addr, &gossh.ClientConfig{
		User:            user,
		Auth:            []gossh.AuthMethod{gossh.PublicKeys(signer)},
		HostKeyCallback: gossh.InsecureIgnoreHostKey(),
	})
}

func (env testEnv) signIn(t *testing.T, user string, signer gossh.Signer) *gossh.Client {
	t.Helper()
	client, err := env.dial(user, signer)
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Close() })
	openShell(t, client)
	return client
}

func (env testEnv) accountSeenAfter(t *testing.T, signer gossh.Signer, last time.Time) *db.User {
	t.Helper()
	var user *db.User
	require.Eventually(t, func() bool {
		user, _, _ = env.userRepo.LoadUserByFingerprint(t.Context(), gossh.FingerprintSHA256(signer.PublicKey()))
		return user != nil && user.LastSeenAt.After(last)
	}, 2*time.Second, 50*time.Millisecond, "the sign-in never reached the account")
	return user
}

func TestServer_AKeySignsInToTheAccountItRegistered(t *testing.T) {
	t.Parallel()
	env := setupTestEnvironment(t)
	signer := generateSigner(t)

	first := env.signIn(t, "testuser_new", signer)
	registered := env.accountSeenAfter(t, signer, time.Time{})
	assert.Equal(t, "testuser_new", registered.Username)
	require.NoError(t, first.Close())

	env.signIn(t, "another_name", signer)
	returned := env.accountSeenAfter(t, signer, registered.LastSeenAt)
	assert.Equal(t, registered.ID, returned.ID)
	assert.Equal(t, "testuser_new", returned.Username, "the key names the account, not the ssh user")
}

func TestServer_RateLimit(t *testing.T) {
	t.Parallel()
	env := setupTestEnvironment(t)
	signer := generateSigner(t)

	for range loginsPerWindow {
		require.NoError(t, env.signIn(t, "testuser_limit", signer).Close())
	}

	_, err := env.dial("testuser_limit", signer)
	require.ErrorContains(t, err, "unable to authenticate")
}
