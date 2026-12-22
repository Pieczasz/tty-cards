// Command loadtest opens concurrent SSH sessions, some playing Crazy Eights, and reports latency percentiles.
package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"net"
	"os"
	"os/signal"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/crypto/ssh"
)

type config struct {
	addr, journey, prefix string
	sessions, tableSize   int
	hold, ramp            time.Duration
	playFraction          float64
	pace                  pace
	menuSize              termSize
}

type termSize struct{ cols, rows int }

func (t *termSize) String() string { return fmt.Sprintf("%dx%d", t.cols, t.rows) }

func (t *termSize) Set(v string) error {
	if _, err := fmt.Sscanf(v, "%dx%d", &t.cols, &t.rows); err != nil || t.cols < 20 || t.rows < 10 {
		return fmt.Errorf("want COLSxROWS of at least 20x10, got %q", v)
	}
	return nil
}

const (
	maxPrefixLength          = 11
	thinkCeiling             = 25 * time.Second
	serverDefaultAuthsPerSec = 5.0
)

func parseFlags() (config, error) {
	c := config{menuSize: playerTermSize}
	flag.StringVar(&c.addr, "addr", "127.0.0.1:6969", "server address")
	flag.IntVar(&c.sessions, "sessions", 200, "concurrent sessions to open")
	flag.DurationVar(&c.hold, "hold", 60*time.Second, "how long to hold sessions open after ramp")
	flag.DurationVar(&c.ramp, "ramp", 10*time.Second, "spread connects over this window")
	flag.StringVar(&c.journey, "journey", "menu", "what non-playing sessions do: menu (park in the join-lobby browser) or idle")
	flag.StringVar(&c.prefix, "prefix", "load", "username prefix, <=11 chars of [A-Za-z0-9_]")
	flag.Float64Var(&c.playFraction, "play-fraction", 0, "share of sessions that play Crazy Eights, rounded down to whole tables")
	flag.IntVar(&c.tableSize, "table-size", 4, "seats per table, 2-6")
	flag.DurationVar(&c.pace.thinkMin, "think-min", time.Second, "shortest pause before a move")
	flag.DurationVar(&c.pace.thinkMax, "think-max", 4*time.Second, "longest pause before a move")
	flag.DurationVar(&c.pace.menu, "key-delay", 500*time.Millisecond, "mean pause between menu keys")
	flag.Var(&c.menuSize, "menu-size", "PTY size of non-playing sessions, COLSxROWS")
	flag.Parse()
	return c, c.validate()
}

func (c config) validate() error {
	switch {
	case c.journey != "menu" && c.journey != "idle":
		return fmt.Errorf("unknown journey %q", c.journey)
	case len(c.prefix) > maxPrefixLength:
		return errors.New("prefix must be 11 characters or fewer")
	case c.playFraction < 0 || c.playFraction > 1:
		return errors.New("play-fraction must be between 0 and 1")
	case c.tableSize < 2 || c.tableSize > 6:
		return errors.New("table-size must be between 2 and 6, the Crazy Eights seat range")
	case c.pace.thinkMin > c.pace.thinkMax:
		return errors.New("think-min must not exceed think-max")
	case c.pace.thinkMax >= thinkCeiling:
		return errors.New("think-max must stay under the server's 30s turn clock")
	}
	return nil
}

func main() {
	cfg, err := parseFlags()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	warnIfRampOutpacesAuthLimit(cfg)

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)

	r := &results{addr: cfg.addr, journey: cfg.journey, prefix: cfg.prefix, menuSize: cfg.menuSize}
	release := make(chan struct{})
	var clients sync.WaitGroup
	started := time.Now()
	if r.rampUp(cfg, &clients, release, stop) {
		hold(cfg.hold, time.Since(started), stop)
	}
	close(release)
	clients.Wait()
	r.report(cfg.sessions, time.Since(started))
}

func warnIfRampOutpacesAuthLimit(cfg config) {
	rate := float64(cfg.sessions) / max(cfg.ramp.Seconds(), 1e-9)
	if rate <= serverDefaultAuthsPerSec {
		return
	}
	slowestSafeRamp := time.Duration(float64(cfg.sessions)/serverDefaultAuthsPerSec) * time.Second
	fmt.Fprintf(os.Stderr, "note: the ramp opens %.1f sessions/s from one network; a server on the default "+
		"RATE_LIMIT_CONNECTIONS=5 per RATE_LIMIT_WINDOW=1s refuses the excess at auth. Raise it on the server "+
		"under test, or use -ramp %s or longer.\n", rate, slowestSafeRamp)
}

func (r *results) rampUp(cfg config, clients *sync.WaitGroup, release <-chan struct{}, stop <-chan os.Signal) (completed bool) {
	gap := time.Duration(0)
	if cfg.sessions > 1 {
		gap = cfg.ramp / time.Duration(cfg.sessions-1)
	}
	for i, role := range planRoles(cfg.sessions, cfg.playFraction, cfg.tableSize, cfg.pace) {
		select {
		case <-stop:
			fmt.Fprintln(os.Stderr, "interrupted during ramp")
			return false
		case <-time.After(gap):
		}
		clients.Go(func() {
			r.client(i, role, release)
		})
	}
	return true
}

func hold(duration, rampTook time.Duration, stop <-chan os.Signal) {
	fmt.Fprintf(os.Stderr, "ramp complete in %v; holding %v\n", rampTook.Round(time.Millisecond), duration)
	select {
	case <-stop:
		fmt.Fprintln(os.Stderr, "interrupted during hold")
	case <-time.After(duration):
	}
}

type role struct {
	table *table
	host  bool
	seats int
	pace  pace
}

func (r role) plays() bool { return r.table != nil }

func planRoles(sessions int, fraction float64, seats int, p pace) []role {
	playersInWholeTables := int(float64(sessions)*fraction) / seats * seats
	roles := make([]role, sessions)
	var t *table
	seated := 0
	for i := range roles {
		if !isPlayerSlot(i, playersInWholeTables, sessions) {
			continue
		}
		opensTable := seated%seats == 0
		if opensTable {
			t = newTable()
		}
		roles[i] = role{table: t, host: opensTable, seats: seats, pace: p}
		seated++
	}
	return roles
}

func isPlayerSlot(i, players, sessions int) bool {
	return (i+1)*players/sessions != i*players/sessions
}

type results struct {
	addr    string
	journey string
	prefix  string

	mu        sync.Mutex
	connectMs []float64
	frameMs   []float64
	moveMs    []float64
	frameRate map[string][]float64
	bytes     int64
	ok        int
	moves     int
	unapplied int
	games     int
	errs      map[string]int

	menuSize termSize

	live atomic.Int64
	peak atomic.Int64
}

func (r *results) record(journey string, connect time.Duration, res drainResult, held time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.connectMs = append(r.connectMs, ms(connect))
	if res.firstFrame > 0 {
		r.frameMs = append(r.frameMs, ms(res.firstFrame))
	}
	if held > 0 {
		if r.frameRate == nil {
			r.frameRate = map[string][]float64{}
		}
		r.frameRate[journey] = append(r.frameRate[journey], float64(res.reads)/held.Seconds())
	}
	r.bytes += res.bytes
	r.ok++
}

func ms(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

func (r *results) fail(err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.errs == nil {
		r.errs = map[string]int{}
	}
	r.errs[err.Error()]++
}

func (r *results) moved(rtt time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.moves++
	r.moveMs = append(r.moveMs, ms(rtt))
}

func (r *results) notApplied() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.unapplied++
}

func (r *results) gameOver() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.games++
}

type session struct {
	*ssh.Session
	conn    *ssh.Client
	connect time.Duration
}

func (s *session) close() {
	_ = s.Close()
	_ = s.conn.Close()
}

const (
	errAuthRefused = "dial/auth: refused at auth - the server accepts any key, so this is its per-network " +
		"limit (raise RATE_LIMIT_CONNECTIONS or lengthen -ramp)"
	errDialTimeout = "dial/auth: timed out - the listener stops accepting past 2*MAX_CONNECTIONS " +
		"sockets, or the server is overloaded"
	errRegistration = "session refused: registration budget spent (raise REGISTRATION_LIMIT, REGISTRATION_LIMIT_WIDE " +
		"and REGISTRATION_GLOBAL_LIMIT past -sessions on the server under test)"
	errNameTaken  = "session refused: username taken (use a new -prefix per run on the same database)"
	errServerFull = "session refused: server full (MAX_CONNECTIONS sessions already open)"
)

func dialError(err error) error {
	var netErr net.Error
	switch {
	case strings.Contains(err.Error(), "unable to authenticate"):
		return errors.New(errAuthRefused)
	case errors.As(err, &netErr) && netErr.Timeout():
		return errors.New(errDialTimeout)
	}
	return fmt.Errorf("dial/auth: %w", err)
}

func endedError(stderr string) error {
	switch {
	case strings.Contains(stderr, "too many new accounts"):
		return errors.New(errRegistration)
	case strings.Contains(stderr, "that name is taken"):
		return errors.New(errNameTaken)
	case strings.Contains(stderr, "server is full"):
		return errors.New(errServerFull)
	case strings.TrimSpace(stderr) == "":
		return errors.New("session ended by the server before the hold ended, no message")
	}
	line, _, _ := strings.Cut(strings.TrimSpace(stderr), "\n")
	return errors.New("session ended by the server: " + line)
}

func throwawayIdentity(user string) (*ssh.ClientConfig, error) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, fmt.Errorf("keygen: %w", err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		return nil, fmt.Errorf("signer: %w", err)
	}

	return &ssh.ClientConfig{
		User:            user,
		Auth:            []ssh.AuthMethod{ssh.PublicKeys(signer)},
		HostKeyCallback: ssh.InsecureIgnoreHostKey(), //nolint:gosec // G106: a load tool against a server we just started
		Timeout:         30 * time.Second,
	}, nil
}

// ClientConfig.Timeout bounds only the TCP connect, not the handshake.
func dial(addr string, cfg *ssh.ClientConfig) (*ssh.Client, error) {
	dialer := net.Dialer{Timeout: cfg.Timeout}
	conn, err := dialer.DialContext(context.Background(), "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}
	_ = conn.SetDeadline(time.Now().Add(cfg.Timeout))
	c, chans, reqs, err := ssh.NewClientConn(conn, addr, cfg)
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("handshake: %w", err)
	}
	_ = conn.SetDeadline(time.Time{})
	return ssh.NewClient(c, chans, reqs), nil
}

func (r *results) openSession(i int, size termSize) (*session, error) {
	cfg, err := throwawayIdentity(fmt.Sprintf("%s_%04d", r.prefix, i))
	if err != nil {
		return nil, err
	}

	dialStart := time.Now()
	conn, err := dial(r.addr, cfg)
	if err != nil {
		return nil, dialError(err)
	}
	connect := time.Since(dialStart)

	sess, err := conn.NewSession()
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("new session: %w", err)
	}
	s := &session{Session: sess, conn: conn, connect: connect}

	if err := sess.RequestPty("xterm-256color", size.rows, size.cols, ssh.TerminalModes{
		ssh.ECHO: 0, ssh.TTY_OP_ISPEED: 14400, ssh.TTY_OP_OSPEED: 14400,
	}); err != nil {
		s.close()
		return nil, fmt.Errorf("request pty: %w", err)
	}
	return s, nil
}

const termWidth, termHeight = 80, 24

var playerTermSize = termSize{termWidth, termHeight}

func (r *results) termSizeFor(role role) termSize {
	if role.plays() {
		return playerTermSize
	}
	return r.menuSize
}

func (r *results) client(i int, role role, release <-chan struct{}) {
	sess, err := r.openSession(i, r.termSizeFor(role))
	if err != nil {
		r.fail(err)
		return
	}
	defer sess.close()
	sessionStart := time.Now()

	stdout, stdin, stderr, err := startShell(sess)
	if err != nil {
		r.fail(err)
		return
	}
	r.countLive()
	defer r.live.Add(-1)

	stop := make(chan struct{})
	var actors sync.WaitGroup
	defer actors.Wait()
	defer close(stop)
	journey, sink := r.startActor(&actors, role, stdin, stop)

	drained := make(chan drainResult, 1)
	go drain(stdout, sessionStart, sink, drained)

	res, err := holdUntilReleased(sess, stderr, drained, release)
	if err != nil {
		r.fail(err)
		return
	}
	r.record(journey, sess.connect, res, time.Since(sessionStart))
}

func (r *results) countLive() {
	live := r.live.Add(1)
	for {
		peak := r.peak.Load()
		if live <= peak || r.peak.CompareAndSwap(peak, live) {
			return
		}
	}
}

func holdUntilReleased(
	sess *session, stderr *syncBuffer, drained <-chan drainResult, release <-chan struct{},
) (drainResult, error) {
	select {
	case <-drained:
		// stdout's EOF can precede the ssh package copying stderr: read too soon, a refusal reads as a silent hang-up.
		waitExit(sess)
		return drainResult{}, endedError(stderr.String())
	case <-release:
	}
	_ = sess.Close()
	res := <-drained
	if res.err != nil && !errors.Is(res.err, io.EOF) {
		return res, fmt.Errorf("read: %w", res.err)
	}
	return res, nil
}

func startShell(sess *session) (io.Reader, io.WriteCloser, *syncBuffer, error) {
	stdout, err := sess.StdoutPipe()
	if err != nil {
		return nil, nil, nil, fmt.Errorf("stdout pipe: %w", err)
	}
	stdin, err := sess.StdinPipe()
	if err != nil {
		return nil, nil, nil, fmt.Errorf("stdin pipe: %w", err)
	}
	stderr := &syncBuffer{}
	sess.Stderr = stderr
	if err := sess.Shell(); err != nil {
		return nil, nil, nil, fmt.Errorf("shell: %w", err)
	}
	return stdout, stdin, stderr, nil
}

func (r *results) startActor(wg *sync.WaitGroup, role role, stdin io.WriteCloser, stop <-chan struct{}) (string, io.Writer) {
	switch {
	case role.plays():
		scr := newScreen(termWidth, termHeight)
		b := &bot{host: role.host, seats: role.seats, table: role.table, scr: scr, keys: stdin, pace: role.pace, stats: r, stop: stop}
		wg.Go(b.run)
		return "play", scr
	case r.journey == "menu":
		wg.Go(func() { parkInJoinBrowser(stdin, stop) })
	}
	return r.journey, io.Discard
}

const (
	exitWait        = 2 * time.Second
	stderrKeptBytes = 4096
)

func waitExit(sess *session) {
	done := make(chan struct{})
	go func() {
		_ = sess.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(exitWait):
	}
}

type syncBuffer struct {
	mu  sync.Mutex
	buf strings.Builder
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.buf.Len() < stderrKeptBytes {
		b.buf.Write(p)
	}
	return len(p), nil
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type drainResult struct {
	bytes      int64
	reads      int
	firstFrame time.Duration
	err        error
}

func drain(out io.Reader, since time.Time, sink io.Writer, done chan<- drainResult) {
	buf := make([]byte, 32*1024)
	var res drainResult
	for {
		n, err := out.Read(buf)
		if n > 0 {
			if res.firstFrame == 0 {
				res.firstFrame = time.Since(since)
			}
			res.bytes += int64(n)
			res.reads++
			_, _ = sink.Write(buf[:n])
		}
		if err != nil {
			res.err = err
			done <- res
			return
		}
	}
}

const idleReaperDodgeInterval = 60 * time.Second

func parkInJoinBrowser(in io.WriteCloser, stop <-chan struct{}) {
	defer func() { _ = in.Close() }()
	if !typeAfter(in, stop, 2*time.Second, keyJoinBrowser) || !typeAfter(in, stop, 1500*time.Millisecond, keyDown) {
		return
	}
	for keys := []string{keyUp, keyDown}; ; keys[0], keys[1] = keys[1], keys[0] {
		if !typeAfter(in, stop, idleReaperDodgeInterval, keys[0]) {
			return
		}
	}
}

func typeAfter(in io.Writer, stop <-chan struct{}, wait time.Duration, key string) (typed bool) {
	select {
	case <-stop:
		return false
	case <-time.After(wait):
	}
	_, err := io.WriteString(in, key)
	return err == nil
}

func pct(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	i := int(p / 100 * float64(len(sorted)-1))
	return sorted[i]
}

func (r *results) report(requested int, elapsed time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.printTotals(requested, elapsed)
	r.printPercentiles()
	r.printErrors()
	fmt.Println()
}

func (r *results) printTotals(requested int, elapsed time.Duration) {
	failed := 0
	for _, n := range r.errs {
		failed += n
	}

	fmt.Printf("\n=== loadtest %s journey=%s sessions=%d ===\n", r.addr, r.journey, requested)
	fmt.Printf("wall clock        %v\n", elapsed.Round(time.Millisecond))
	fmt.Printf("succeeded         %d\n", r.ok)
	fmt.Printf("failed            %d\n", failed)
	fmt.Printf("  rate-limited    %d\n", r.errs[errAuthRefused])
	fmt.Printf("  registration    %d\n", r.errs[errRegistration]+r.errs[errNameTaken])
	fmt.Printf("peak concurrent   %d\n", r.peak.Load())
	fmt.Printf("bytes received    %d (%.1f KiB/session)\n", r.bytes, float64(r.bytes)/1024/float64(max(r.ok, 1)))
	fmt.Printf("moves made        %d (%d not applied within %v)\n", r.moves, r.unapplied, settleTimeout)
	fmt.Printf("games completed   %d\n", r.games)
}

type measurement struct {
	name   string
	values []float64
	unit   string
}

func (r *results) measurements() []measurement {
	rows := make([]measurement, 0, 3+len(r.frameRate))
	rows = append(rows,
		measurement{"connect+auth", r.connectMs, "ms"},
		measurement{"time-to-first-frame", r.frameMs, "ms"},
		measurement{"move round-trip", r.moveMs, "ms"},
	)
	for _, journey := range slices.Sorted(maps.Keys(r.frameRate)) {
		rows = append(rows, measurement{"frames/s " + journey, r.frameRate[journey], "/s"})
	}
	return rows
}

func (r *results) printPercentiles() {
	fmt.Printf("\n%-20s %8s %10s %10s %10s\n", "metric", "n", "p50", "p95", "max")
	for _, m := range r.measurements() {
		slices.Sort(m.values)
		fmt.Printf("%-20s %8d %8.1f%-2s %8.1f%-2s %8.1f%-2s\n",
			m.name, len(m.values), pct(m.values, 50), m.unit, pct(m.values, 95), m.unit, pct(m.values, 100), m.unit)
	}
}

func (r *results) printErrors() {
	if len(r.errs) == 0 {
		return
	}
	fmt.Printf("\nerrors:\n")
	for _, msg := range slices.Sorted(maps.Keys(r.errs)) {
		fmt.Printf("  %6d  %s\n", r.errs[msg], msg)
	}
}
