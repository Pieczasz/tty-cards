//go:build integration

package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/Pieczasz/tty-cards/internal/catalog"
	"github.com/Pieczasz/tty-cards/internal/db"
	"github.com/Pieczasz/tty-cards/internal/testutil"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/ssh"
	gormpostgres "gorm.io/driver/postgres"
	"gorm.io/gorm"
)

const (
	journeyPatience   = 20 * time.Second
	drainPlusTeardown = 60 * time.Second
	// The session teardown and telemetry flush windows of cmd/server, which hide a missing wait for the match write.
	teardownPlusTelemetry = 13 * time.Second
	startingElo           = 1500
)

type journeyServer struct {
	db       *gorm.DB
	ssh, api string
	process  *exec.Cmd
	exited   chan error
	log      *syncBuffer
}

// The real binary, so main's wiring of repository, lobby, ssh and API is under test too.
func startServer(t *testing.T) *journeyServer {
	t.Helper()
	gormDB := testutil.SetupTestDB(t)
	bin := filepath.Join(t.TempDir(), "server")
	out, err := exec.CommandContext(t.Context(), "go", "build", "-race", "-o", bin, "../server").CombinedOutput()
	require.NoError(t, err, string(out))

	sshPort, apiPort := testutil.FreePort(t), testutil.FreePort(t)
	s := &journeyServer{
		db: gormDB, ssh: "127.0.0.1:" + sshPort, api: "http://127.0.0.1:" + apiPort,
		process: exec.Command(bin), exited: make(chan error, 1), log: &syncBuffer{},
	}
	s.process.Dir = t.TempDir()
	raceReport := filepath.Join(t.TempDir(), "race")
	s.process.Stdout, s.process.Stderr = s.log, s.log
	s.process.Env = append(databaseEnv(t, gormDB),
		"ENV=development", "SERVER_HOST=127.0.0.1", "SERVER_PORT="+sshPort, "API_PORT="+apiPort,
		"PROXY_PROTOCOL=false", "SSH_KEY_PATH="+filepath.Join(t.TempDir(), "host_key"),
		"OTEL_EXPORTER_OTLP_ENDPOINT=http://127.0.0.1:1", "RATE_LIMIT_CONNECTIONS=50",
		"HOME="+t.TempDir(), "GORACE=log_path="+raceReport)
	require.NoError(t, s.process.Start())
	go func() {
		s.exited <- s.process.Wait()
		close(s.exited)
	}()
	t.Cleanup(func() {
		_ = s.process.Process.Kill()
		<-s.exited
		report, err := os.ReadFile(fmt.Sprintf("%s.%d", raceReport, s.process.Process.Pid))
		assert.ErrorIs(t, err, fs.ErrNotExist, "the server raced:\n%s", report)
	})

	require.Eventually(t, func() bool {
		resp, err := http.Get(s.api + "/healthz")
		if err != nil {
			return false
		}
		_ = resp.Body.Close()
		return resp.StatusCode == http.StatusOK
	}, journeyPatience, 50*time.Millisecond, "the server never became healthy: %s", s.log)
	return s
}

func databaseEnv(t *testing.T, gormDB *gorm.DB) []string {
	t.Helper()
	dialector, ok := gormDB.Dialector.(*gormpostgres.Dialector)
	require.True(t, ok)
	dsn, err := url.Parse(dialector.DSN)
	require.NoError(t, err)
	password, _ := dsn.User.Password()
	return []string{
		"DB_HOST=" + dsn.Hostname(), "DB_PORT=" + dsn.Port(), "DB_USER=" + dsn.User.Username(),
		"DB_PASSWORD=" + password, "DB_NAME=" + strings.TrimPrefix(dsn.Path, "/"), "DB_SSLMODE=disable",
	}
}

type person struct {
	name   string
	signer ssh.Signer
}

func newPerson(t *testing.T, name string) person {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	signer, err := ssh.NewSignerFromKey(key)
	require.NoError(t, err)
	return person{name, signer}
}

type terminal struct {
	t      *testing.T
	who    string
	conn   *ssh.Client
	scr    *screen
	keys   io.Writer
	stderr *syncBuffer
	ended  chan struct{}
}

func (s *journeyServer) connect(t *testing.T, p person) *terminal {
	t.Helper()
	conn, err := dial(s.ssh, &ssh.ClientConfig{
		User: p.name, Auth: []ssh.AuthMethod{ssh.PublicKeys(p.signer)},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(), Timeout: journeyPatience,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	sess := &session{conn: conn}
	require.NoError(t, sess.startShell(playerTermSize))

	term := &terminal{
		t: t, who: p.name, conn: conn, scr: newScreen(termWidth, termHeight), keys: sess.stdin, stderr: sess.stderr,
		ended: make(chan struct{}),
	}
	go func() {
		_, _ = io.Copy(term.scr, sess.stdout)
		_ = sess.shell.Wait()
		close(term.ended)
	}()
	return term
}

func (term *terminal) text() string {
	lines, _, _ := term.scr.snapshot()
	return strings.Join(lines, "\n")
}

func (term *terminal) await(what string, seen func(lines []string) bool) {
	term.t.Helper()
	deadline := time.After(journeyPatience)
	for {
		lines, _, changed := term.scr.snapshot()
		if seen(lines) {
			return
		}
		select {
		case <-changed:
		case <-deadline:
			term.t.Fatalf("%s never saw %s; stderr %q, screen:\n%s", term.who, what, term.stderr, term.text())
		}
	}
}

func (term *terminal) awaitView(v view) {
	term.t.Helper()
	term.await(fmt.Sprintf("view %d", v), func(lines []string) bool { return classify(lines) == v })
}

func (term *terminal) awaitText(text string) {
	term.t.Helper()
	term.await(fmt.Sprintf("%q", text), func(lines []string) bool { return strings.Contains(strings.Join(lines, "\n"), text) })
}

func (term *terminal) press(keys string) {
	term.t.Helper()
	_, err := io.WriteString(term.keys, keys)
	require.NoError(term.t, err)
}

func (term *terminal) awaitEnd() {
	term.t.Helper()
	select {
	case <-term.ended:
	case <-time.After(drainPlusTeardown):
		term.t.Fatalf("%s's session never ended; screen:\n%s", term.who, term.text())
	}
}

var rankedForCasual = strings.NewReplacer("Casual", "Ranked", "Ranked", "Casual")

func (term *terminal) createRankedCrazyEights(seats int) {
	term.t.Helper()
	term.awaitView(viewHome)
	term.press(keyNewGame)
	term.awaitView(viewCreate)
	deadline := time.Now().Add(journeyPatience)
	for {
		lines, _, _ := term.scr.snapshot()
		if classify(lines) != viewCreate {
			break
		}
		require.Less(term.t, time.Now(), deadline, "the create form never submitted:\n%s", term.text())
		for i := range lines {
			lines[i] = rankedForCasual.Replace(lines[i])
		}
		term.press(createKey(lines, seats))
		time.Sleep(150 * time.Millisecond)
	}
	term.awaitView(viewLobby)
	require.Contains(term.t, term.text(), "Ranked")
}

type play struct {
	*recorder
	stop chan struct{}
	once sync.Once
	bots sync.WaitGroup
}

func (p *play) recordGame() { p.recorder.recordGame(); p.halt() }
func (p *play) halt()       { p.once.Do(func() { close(p.stop) }) }

func startPlaying(tbl *table, host, guest *terminal) *play {
	p := &play{recorder: &recorder{}, stop: make(chan struct{})}
	for _, term := range []*terminal{host, guest} {
		b := &bot{
			host: term == host, seats: 2, table: tbl, scr: term.scr, keys: term.keys, stats: p, stop: p.stop,
			pace: pace{thinkMin: 10 * time.Millisecond, thinkMax: 40 * time.Millisecond, menu: 40 * time.Millisecond},
		}
		p.bots.Go(b.run)
	}
	return p
}

func (p *play) awaitMoves(t *testing.T, n int) {
	t.Helper()
	require.Eventually(t, func() bool { return p.snapshot().moves >= n }, journeyPatience, 5*time.Millisecond, "the match never got going")
	p.halt()
	p.bots.Wait()
	snap := p.snapshot()
	require.Empty(t, snap.errs)
	require.Zero(t, snap.games, "the match ended before the interruption under test")
}

func (term *terminal) hand() []card {
	lines, _, _ := term.scr.snapshot()
	return parseCrazy(lines).hand
}

func (term *terminal) settledHand() []card {
	term.t.Helper()
	held, since := term.hand(), time.Now()
	require.Eventually(term.t, func() bool {
		if now := term.hand(); !sameCards(now, held) {
			held, since = now, time.Now()
		}
		return len(held) > 0 && time.Since(since) > 500*time.Millisecond
	}, journeyPatience, 20*time.Millisecond, "%s's hand never settled", term.who)
	return held
}

func (term *terminal) awaitHand(want []card) {
	term.t.Helper()
	term.await(fmt.Sprintf("the hand %v", want), func(lines []string) bool {
		return sameCards(parseCrazy(lines).hand, want)
	})
}

func sameCards(a, b []card) bool {
	return maps.Equal(countCards(a), countCards(b))
}

func countCards(hand []card) map[card]int {
	counts := make(map[card]int, len(hand))
	for _, c := range hand {
		counts[c]++
	}
	return counts
}

func (term *terminal) leaveFinishedTable() {
	term.t.Helper()
	term.await("the way out of the match", func(lines []string) bool {
		switch classify(lines) {
		case viewFinale:
			term.press(keySkip)
		case viewFinaleOver, viewGameOver:
			time.Sleep(unreadScreenPause)
			term.press(keyEnter)
		case viewLobby:
			term.press(keyEsc)
		case viewLobbyLeave:
			term.press("y")
		case viewHome:
			return true
		default:
		}
		time.Sleep(200 * time.Millisecond)
		return false
	})
}

type apiEntry struct {
	Username string `json:"username"`
	Elo      uint32 `json:"elo"`
}

func (s *journeyServer) leaderboard(t *testing.T) []apiEntry {
	t.Helper()
	resp, err := http.Get(s.api + "/v1/leaderboard")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()
	var entries []apiEntry
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&entries))
	return entries
}

func (s *journeyServer) seedRated(t *testing.T, name string, elo uint32) {
	t.Helper()
	crazyEights, ok := catalog.NewRegistry(catalog.Games).Module("crazy_eights")
	require.True(t, ok)
	row := &db.Game{Slug: crazyEights.Slug, Name: crazyEights.Name}
	require.NoError(t, s.db.Create(row).Error)
	user := &db.User{Username: name}
	require.NoError(t, s.db.Create(user).Error)
	require.NoError(t, s.db.Create(&db.Ranking{UserID: user.ID, GameID: row.ID, Elo: elo, MatchesPlayed: 9}).Error)
}

func (s *journeyServer) holdMatchWrites(t *testing.T) (release func()) {
	t.Helper()
	tx := s.db.Begin()
	require.NoError(t, tx.Error)
	require.NoError(t, tx.Exec("LOCK TABLE matches IN SHARE MODE").Error)
	return func() { require.NoError(t, tx.Rollback().Error) }
}

func (s *journeyServer) matches(t *testing.T) []db.Match {
	t.Helper()
	var matches []db.Match
	require.NoError(t, s.db.Preload("Participants.User").Find(&matches).Error)
	return matches
}

func seatAt(p1, p2 db.MatchParticipant, place int) db.MatchParticipant {
	if p1.Placement == place {
		return p1
	}
	return p2
}

func TestJourney_RankedMatchFromRegistrationToErasure(t *testing.T) {
	t.Parallel()
	server := startServer(t)
	people := map[string]person{"alice": newPerson(t, "alice"), "bob": newPerson(t, "bob")}
	host, guest := server.connect(t, people["alice"]), server.connect(t, people["bob"])
	server.seedRated(t, "carol", 1600)
	carol := apiEntry{"carol", 1600}
	require.Equal(t, []apiEntry{carol}, server.leaderboard(t), "the board is cached before the match")
	tbl := newTable()
	host.createRankedCrazyEights(2)
	startPlaying(tbl, host, guest).awaitMoves(t, 3)

	host.awaitView(viewGame)
	guest = guest.dropsAndReturns(server, people["bob"])
	startPlaying(tbl, host, guest).awaitEnd(t, host)

	winner, loser := server.onlyRankedResult(t)
	assert.Equal(t, 16, winner.EloDelta)
	board := []apiEntry{carol, {winner.User.Username, startingElo + 16}, {loser.User.Username, startingElo - 16}}
	assert.Equal(t, board, server.leaderboard(t), "the public leaderboard shows the result at once")
	host.seesBothRatings()
	guest.seesBothRatings()

	map[string]*terminal{"alice": host, "bob": guest}[loser.User.Username].erasesTheirAccount(loser.User.Username)
	assert.Equal(t, board[:2], server.leaderboard(t), "an erased account leaves the leaderboard at once")
	server.assertAnonymised(t, loser)
	server.assertRegistersAgain(t, people[loser.User.Username], loser)
}

func (term *terminal) dropsAndReturns(server *journeyServer, who person) *terminal {
	term.t.Helper()
	held := term.settledHand()
	require.NoError(term.t, term.conn.Close())
	term.awaitEnd()

	returned := server.connect(term.t, who)
	returned.awaitView(viewGame)
	returned.awaitHand(held)

	elsewhere := server.connect(term.t, who)
	elsewhere.awaitView(viewGame)
	returned.awaitEnd()
	assert.Contains(term.t, returned.stderr.String(), "Signed in from another terminal")
	elsewhere.awaitHand(held)
	return elsewhere
}

func (p *play) awaitEnd(t *testing.T, onScreen *terminal) {
	t.Helper()
	select {
	case <-p.stop:
	case <-time.After(3 * time.Minute):
		t.Fatalf("the match never ended:\n%s", onScreen.text())
	}
	p.bots.Wait()
	require.Empty(t, p.snapshot().errs)
}

func (s *journeyServer) onlyRankedResult(t *testing.T) (winner, loser db.MatchParticipant) {
	t.Helper()
	require.Eventually(t, func() bool { return len(s.matches(t)) == 1 }, journeyPatience, 50*time.Millisecond)
	match := s.matches(t)[0]
	assert.True(t, match.Ranked)
	require.Len(t, match.Participants, 2)
	first, second := match.Participants[0], match.Participants[1]
	assert.Zero(t, first.EloDelta+second.EloDelta, "two new players trade points evenly")
	if first.Placement == second.Placement {
		t.Skip("the match was a draw: there is no rating change to follow")
	}
	return seatAt(first, second, 1), seatAt(first, second, 2)
}

func (term *terminal) seesBothRatings() {
	term.t.Helper()
	term.leaveFinishedTable()
	term.press("t")
	term.await("both ratings on the leaderboard", func(lines []string) bool {
		text := strings.Join(lines, "\n")
		return strings.Contains(text, "1516") && strings.Contains(text, "1484")
	})
}

func (term *terminal) erasesTheirAccount(username string) {
	term.t.Helper()
	term.press("p")
	term.awaitText("Profile for: " + username)
	term.awaitText("-16")
	term.press("x")
	term.awaitText("Type DELETE")
	term.press("DELETE" + keyEnter)
	term.awaitText("Your account has been deleted")
	term.awaitEnd()
}

func (s *journeyServer) assertAnonymised(t *testing.T, erased db.MatchParticipant) {
	t.Helper()
	matches := s.matches(t)
	require.Len(t, matches, 1, "the opponent keeps the match in their history")
	assert.True(t, slices.ContainsFunc(matches[0].Participants, func(p db.MatchParticipant) bool {
		return p.UserID == erased.UserID && strings.HasPrefix(p.User.Username, db.AnonymisedPrefix)
	}), "the erased seat stays, anonymised")
}

func (s *journeyServer) assertRegistersAgain(t *testing.T, who person, erased db.MatchParticipant) {
	t.Helper()
	s.connect(t, who).awaitView(viewHome)
	var user db.User
	require.NoError(t, s.db.Where("username = ?", who.name).First(&user).Error, "the freed name and key register again")
	assert.NotEqual(t, erased.UserID, user.ID, "as a new account")
}

func TestJourney_ADeployEndsARankedMatchUnratedAndSaysWhy(t *testing.T) {
	t.Parallel()
	server := startServer(t)
	host, guest := server.connect(t, newPerson(t, "alice")), server.connect(t, newPerson(t, "bob"))
	host.createRankedCrazyEights(2)
	startPlaying(newTable(), host, guest).awaitMoves(t, 3)
	lateHost, lateGuest := server.connect(t, newPerson(t, "carol")), server.connect(t, newPerson(t, "dave"))
	lateHost.createRankedCrazyEights(2)
	lateGuest.awaitView(viewHome)
	releaseWrites := server.holdMatchWrites(t)

	require.NoError(t, server.process.Process.Signal(syscall.SIGTERM))
	require.Eventually(t, func() bool {
		conn, err := net.Dial("tcp", server.ssh)
		if err == nil {
			_ = conn.Close()
		}
		return err != nil
	}, journeyPatience, 20*time.Millisecond, "the drain never closed the listener")
	late := startPlaying(newTable(), lateHost, lateGuest)

	for _, term := range []*terminal{host, guest} {
		term.awaitEnd()
		assert.Contains(t, term.stderr.String(), "The server is restarting", "%s is told why", term.who)
	}
	late.halt()
	late.bots.Wait()
	assert.Zero(t, late.snapshot().moves, "a new match started while the server was draining")
	select {
	case err := <-server.exited:
		t.Fatalf("the server exited (%v) with the match still unwritten", err)
	case <-time.After(teardownPlusTelemetry):
	}
	releaseWrites()
	select {
	case err := <-server.exited:
		require.NoError(t, err, "a deploy is a clean exit: %s", server.log)
	case <-time.After(drainPlusTeardown):
		t.Fatal("the server outlived its drain")
	}

	matches := server.matches(t)
	require.Len(t, matches, 1, "the interrupted match is still in both histories")
	assert.False(t, matches[0].Ranked, "nobody is rated for a deploy")
	assert.Len(t, matches[0].Participants, 2)
	for _, p := range matches[0].Participants {
		assert.Zero(t, p.EloDelta)
	}
	var rankings int64
	require.NoError(t, server.db.Model(&db.Ranking{}).Count(&rankings).Error)
	assert.Zero(t, rankings)
}
